package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
	_ "time/tzdata" // imagem mínima sem zoneinfo

	"newlife-erp/internal/assistente"
	"newlife-erp/internal/comercial"
	"newlife-erp/internal/config"
	"newlife-erp/internal/db"
	"newlife-erp/internal/erp"
	"newlife-erp/internal/estoque"
	"newlife-erp/internal/llm"
	"newlife-erp/internal/monitor"
	"newlife-erp/internal/plataforma"
	"newlife-erp/internal/pon"
	"newlife-erp/internal/rastreador"
	"newlife-erp/internal/rastreador/stc"
	"newlife-erp/internal/wiki"
	"newlife-erp/internal/workspace"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("encerrando", "erro", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}

	var provider erp.Provider = erp.Noop{}
	if cfg.MKEnabled {
		provider = &erp.MK{
			BaseURL: cfg.MKBaseURL, ServiceCode: cfg.MKServiceCode, UserAccessToken: cfg.MKUserAccessToken,
			WebserviceCounterPassword: cfg.MKWebserviceCounterPassword, TokenTTL: cfg.MKTokenTTL,
			HTTP: &http.Client{Timeout: cfg.MKHTTPTimeout},
		}
	}

	p := plataforma.New(pool, cfg)
	if err := p.EnsureAdmin(ctx); err != nil {
		return err
	}
	comercial.Register(p, provider)
	workspace.Register(p)
	mon := monitor.Register(p, cfg.MonitorKey)
	pon.Register(p)
	mapFile := cfg.TrackerMap
	if mapFile == "" {
		mapFile = filepath.Join(cfg.DataDir, "rastreador", "rs.pmtiles")
	}
	var coletor *rastreador.Coletor
	if cfg.TrackerCollect {
		loc, _ := time.LoadLocation("America/Sao_Paulo")
		fonte := stc.Novo(stc.Config{BaseURL: cfg.STCBaseURL, Username: cfg.STCUser, Password: cfg.STCPassword, ClientSlug: cfg.STCClient,
			Location: loc, Antes: rastreador.PausaNoBanco(pool)})
		coletor = rastreador.NovoColetor(fonte, rastreador.NovoArmazem(pool), rastreador.Config{
			IntervaloLive: 30 * time.Second, IntervaloCarga: 5 * time.Minute, DiasIniciais: cfg.TrackerInitialDays, HoraRevarredura: 3, Local: loc})
		go coletor.Rodar(ctx)
		go rastreador.NovoDetector(pool).Rodar(ctx, 30*time.Second, func() time.Time { live, _ := coletor.Saude(); return live })
	}
	rastreador.Register(p, mapFile, coletor, cfg.TrackerCollect)
	ai := &llm.Client{AccountID: cfg.CFAccountID, Token: cfg.CFToken}
	wiki.Register(p, ai, wiki.Config{Model: cfg.CFAIModel, NeuronsInPerM: cfg.NeuronsInPerM, NeuronsOutPerM: cfg.NeuronsOutPerM, NeuronsPerDay: cfg.NeuronsPerDay})
	erpDocs := assistente.Novo(pool, assistente.Config{Importar: cfg.ERPImport, ConfluenceURL: cfg.ConfluenceURL, ConfluenceEspaco: cfg.ConfluenceSpace,
		ConfluenceEmail: cfg.ConfluenceEmail, ConfluenceToken: cfg.ConfluenceToken, ConfluenceCloudID: cfg.ConfluenceCloud,
		ERPAIModel: cfg.ERPAIModel, ERPMaxImagens: cfg.ERPMaxImages}, ai)
	assistente.Register(p, erpDocs)
	go erpDocs.Rodar(ctx)
	stock := estoque.Register(p, cfg.DataDir, estoque.Tesseract{Bin: "tesseract", Language: cfg.OCRLanguage, Timeout: 45 * time.Second})

	go plataforma.CleanupSessions(ctx, p, time.Hour)
	go comercial.ReleaseExpiredReservations(ctx, pool, 5*time.Minute)
	go stock.RunOCR(ctx)
	go mon.Run(ctx)
	go erp.Worker{DB: pool, Provider: provider, Interval: time.Minute}.Run(ctx)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           p.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      2 * time.Minute,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()
	slog.Info("api no ar", "porta", cfg.Port, "mk_habilitado", cfg.MKEnabled)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
