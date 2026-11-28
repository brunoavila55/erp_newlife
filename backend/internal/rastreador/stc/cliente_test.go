package stc

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeSTC imita a API da STC: login emite tokens numerados e as outras
// rotas só aceitam o token mais recente.
type fakeSTC struct {
	t        *testing.T
	mu       sync.Mutex
	logins   atomic.Int32
	valid    string
	ttl      time.Duration
	expired  func(r *http.Request) bool // força a recusa do token atual
	reject   string                     // "401" ou "msg": como recusar
	failures atomic.Int32               // quantos 500 devolver antes de responder
	limited  atomic.Int32               // quantos 429 devolver antes de responder
	bodies   []map[string]any
	routes   map[string]string // path → arquivo em testdata
}

func newFake(t *testing.T) (*fakeSTC, *Cliente) {
	f := &fakeSTC{t: t, ttl: 24 * time.Hour, reject: "401", routes: map[string]string{
		"/grid/loadGridTracker": "testdata/grid_synthetic.json",
		"/report/get":           "testdata/report_synthetic.json",
	}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c := Novo(Config{
		BaseURL: srv.URL, Username: "u", Password: "p", ClientSlug: "dfensul",
		RatePerSecond: 1000, BaseBackoff: time.Millisecond, RateLimitBackoff: time.Millisecond,
	})
	return f, c
}

func jwt(exp time.Time, n int32) string {
	enc := base64.RawURLEncoding
	payload := fmt.Sprintf(`{"sub":175,"exp":%d,"jti":"t%d"}`, exp.Unix(), n)
	return enc.EncodeToString([]byte(`{"typ":"JWT","alg":"HS256"}`)) + "." + enc.EncodeToString([]byte(payload)) + ".sig"
}

func (f *fakeSTC) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var body map[string]any
	if err := json.Unmarshal(b, &body); err != nil {
		f.t.Errorf("body inválido em %s: %v", r.URL.Path, err)
	}
	if body["key"] != "dfensul" {
		w.Write([]byte(`{"success":false,"error":1,"msg":"missing integration key"}`))
		return
	}
	if r.URL.Path == "/api/user/login" {
		n := f.logins.Add(1)
		tok := jwt(time.Now().Add(f.ttl), n)
		f.mu.Lock()
		f.valid = tok
		f.mu.Unlock()
		fmt.Fprintf(w, `{"success":true,"error":"","msg":"","token":%q,"data":{"id":175,"accessToken":%q,"variables":{"hourmeter":"h","timeZone":-3}}}`, tok, tok)
		return
	}
	if f.limited.Load() > 0 {
		f.limited.Add(-1)
		w.Header().Set("X-RateLimit-Limit", "60")
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	if f.failures.Load() > 0 {
		f.failures.Add(-1)
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	f.mu.Lock()
	ok := r.Header.Get("Authorization") == "Bearer "+f.valid && (f.expired == nil || !f.expired(r))
	f.bodies = append(f.bodies, body)
	f.mu.Unlock()
	if !ok {
		if f.reject == "msg" {
			w.Write([]byte(`{"success":false,"error":0,"msg":"token expired"}`))
		} else {
			w.WriteHeader(http.StatusUnauthorized)
		}
		return
	}
	if vars, _ := body["variables"].(map[string]any); vars["hourmeter"] == nil {
		w.Write([]byte(`{"success":false,"error":0,"msg":"error.unknown","data":[],"exception":"Undefined index: hourmeter"}`))
		return
	}
	file, found := f.routes[r.URL.Path]
	if !found {
		http.NotFound(w, r)
		return
	}
	data, err := os.ReadFile(file)
	if err != nil {
		f.t.Fatal(err)
	}
	w.Write(data)
}

func (f *fakeSTC) lastBody() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bodies[len(f.bodies)-1]
}

func ptr[T any](v T) *T { return &v }

func TestReportPositionsParse(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()

	vehicles, _, err := c.Grid(ctx)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("America/Sao_Paulo")
	from := time.Date(2026, 10, 6, 0, 0, 0, 0, loc)
	got, err := c.Relatorio(ctx, vehicles[0], from, from.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}

	// O ponto com lat/lon 0 é descartado.
	if len(got) != 3 {
		t.Fatalf("esperava 3 posições, veio %d", len(got))
	}
	want := Posicao{
		NSU:           1000003,
		VeiculoID:     901,
		Em:            time.Date(2026, 10, 6, 11, 24, 16, 0, time.UTC), // 08:24:16 -03
		Lat:           -30.340111,
		Lon:           -54.320222,
		VelocidadeKmh: ptr[int16](15),
		Direcao:       ptr[int16](184),
		Ignicao:       ptr(true),
		HodometroKm:   ptr(56935.10),
		Tensao:        ptr(14.20),
		Bateria:       ptr("4.10(96%)"),
		Horimetro:     ptr("7311:30"),
		GPSValido:     ptr(true),
		Fonte:         ptr("Com GPS"),
		Endereco:      ptr("AV. EXEMPLO, 200 - CENTRO, CIDADE - RS, 97000-000"),
		Motorista:     ptr("Fulano de Tal"),
		Origem:        OrigemRelatorio,
	}
	p := got[1]
	p.Bruto = nil
	if diff := comparePositions(want, p); diff != "" {
		t.Errorf("posição divergente:\n%s", diff)
	}
	if !json.Valid(got[1].Bruto) || !strings.Contains(string(got[1].Bruto), `"nsu":1000003`) {
		t.Errorf("raw não preserva o payload original: %s", got[1].Bruto)
	}

	// "None" e "" viram motorista nulo; gpsFix "0" vira false; endereço vazio vira nil.
	semGPS := got[2]
	if semGPS.Motorista != nil || semGPS.GPSValido == nil || *semGPS.GPSValido || semGPS.Endereco != nil {
		t.Errorf("ponto sem GPS mal convertido: %+v", semGPS)
	}
	if got[0].Motorista != nil {
		t.Errorf("driverName vazio deveria ser nil")
	}

	// O body leva o objeto completo do grid, com id = vehicleId, e o range em hora local.
	body := f.lastBody()
	dev := body["devices"].([]any)[0].(map[string]any)
	if dev["id"] != float64(901) || dev["deviceId"] != "800000001" || dev["label"] != "VEICULO A" {
		t.Errorf("device incompleto: id=%v deviceId=%v label=%v", dev["id"], dev["deviceId"], dev["label"])
	}
	rng := body["period"].(map[string]any)["range"].(map[string]any)
	if rng["startDate"] != "2026-10-06 00:00:00" || rng["endDate"] != "2026-10-06 23:59:59" {
		t.Errorf("range errado: %v", rng)
	}
	if body["userId"] != float64(175) {
		t.Errorf("userId deveria vir do login, veio %v", body["userId"])
	}
}

func TestLoadGridTracker(t *testing.T) {
	_, c := newFake(t)
	vehicles, positions, err := c.Grid(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(vehicles) != 2 || vehicles[0].ID != 901 || vehicles[0].Placa != "AAA0A00" || vehicles[0].Dispositivo != "800000001" {
		t.Fatalf("veículos errados: %+v", vehicles)
	}
	// Veículo 902 não tem posição válida.
	if len(positions) != 1 {
		t.Fatalf("esperava 1 posição, veio %d", len(positions))
	}
	p := positions[0]
	if p.NSU != 1000010 || *p.VelocidadeKmh != 42 || !*p.Ignicao || p.Origem != OrigemGrid ||
		!p.Em.Equal(time.Date(2026, 10, 6, 12, 41, 43, 0, time.UTC)) {
		t.Errorf("posição do grid errada: %+v", p)
	}
	if !strings.Contains(string(vehicles[1].Bruto), `"deviceId":"800000002"`) {
		t.Errorf("stc_raw deveria guardar o objeto completo")
	}
}

func TestReloginOn401(t *testing.T) {
	for _, mode := range []string{"401", "msg"} {
		t.Run(mode, func(t *testing.T) {
			f, c := newFake(t)
			f.reject = mode
			ctx := context.Background()
			if _, _, err := c.Grid(ctx); err != nil {
				t.Fatal(err)
			}
			// O servidor passa a recusar o token atual (expirou do lado da STC).
			var once sync.Once
			f.expired = func(*http.Request) bool {
				rejected := false
				once.Do(func() { rejected = true })
				return rejected
			}
			if _, _, err := c.Grid(ctx); err != nil {
				t.Fatalf("re-login deveria ser transparente: %v", err)
			}
			if n := f.logins.Load(); n != 2 {
				t.Errorf("esperava 2 logins, foram %d", n)
			}
		})
	}
}

func TestAntesBloqueiaRequisicoes(t *testing.T) {
	f, c := newFake(t)
	errPausa := errors.New("pausada")
	var pausada atomic.Bool
	c.cfg.Antes = func(context.Context) error {
		if pausada.Load() {
			return errPausa
		}
		return nil
	}
	ctx := context.Background()

	// Pausada desde o início: nem o login sai
	pausada.Store(true)
	if _, _, err := c.Grid(ctx); !errors.Is(err, errPausa) {
		t.Fatalf("esperava o erro da pausa, veio %v", err)
	}
	if n := f.logins.Load(); n != 0 || len(f.bodies) != 0 {
		t.Fatalf("nenhuma requisição deveria sair: %d logins, %d corpos", n, len(f.bodies))
	}

	pausada.Store(false)
	if _, _, err := c.Grid(ctx); err != nil {
		t.Fatal(err)
	}
	enviadas := len(f.bodies)

	// Pausada com sessão: nada sai, nem um novo login
	pausada.Store(true)
	if _, _, err := c.Grid(ctx); !errors.Is(err, errPausa) {
		t.Fatalf("esperava o erro da pausa, veio %v", err)
	}
	if n := f.logins.Load(); n != 1 || len(f.bodies) != enviadas {
		t.Errorf("requisição saiu durante a pausa: %d logins, %d corpos (antes %d)", n, len(f.bodies), enviadas)
	}
}

func TestReloginBeforeExpiry(t *testing.T) {
	f, c := newFake(t)
	f.ttl = 5 * time.Minute // dentro da margem de renovação
	ctx := context.Background()
	for range 3 {
		if _, _, err := c.Grid(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.logins.Load(); n != 3 {
		t.Errorf("token perto do exp deveria renovar a cada chamada: %d logins", n)
	}
}

func TestConcurrentReloginOnce(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := c.Grid(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := f.logins.Load(); n != 1 {
		t.Errorf("logins em paralelo: %d", n)
	}
}

func TestRetryTransient(t *testing.T) {
	f, c := newFake(t)
	f.failures.Store(2)
	if _, _, err := c.Grid(context.Background()); err != nil {
		t.Fatalf("deveria repetir após 502: %v", err)
	}
	f.failures.Store(10)
	if _, _, err := c.Grid(context.Background()); err == nil {
		t.Fatal("deveria desistir depois de MaxAttempts")
	}
}

func TestRateLimited(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	f.limited.Store(3)
	if _, _, err := c.Grid(ctx); err != nil {
		t.Fatalf("deveria esperar e conseguir depois de 429: %v", err)
	}
	f.limited.Store(100)
	_, _, err := c.Grid(ctx)
	if !errors.Is(err, ErrLimiteRequisicoes) {
		t.Fatalf("esperava ErrLimiteRequisicoes, veio %v", err)
	}
	if !strings.Contains(err.Error(), "X-Ratelimit-Limit=60") {
		t.Errorf("o erro deveria trazer os cabeçalhos de rate limit: %v", err)
	}
	// 1 + RateLimitWaits tentativas, e não MaxAttempts
	if left := f.limited.Load(); left != 100-5 {
		t.Errorf("tentativas com 429: %d", 100-left)
	}
}

func TestRetryAfter(t *testing.T) {
	if got := rateLimited(http.Header{"Retry-After": {"7"}}).retryAfter; got != 7*time.Second {
		t.Errorf("Retry-After: %v", got)
	}
}

func TestBadCredentials(t *testing.T) {
	_, c := newFake(t)
	c.cfg.ClientSlug = "errado"
	_, _, err := c.Grid(context.Background())
	if err == nil || !strings.Contains(err.Error(), "missing integration key") {
		t.Fatalf("esperava erro de login, veio %v", err)
	}
}

// Fixtures reais (anonimizadas com cmd/anonymize) de 2026-10-06.
func TestRealFixtures(t *testing.T) {
	f, c := newFake(t)
	f.routes["/grid/loadGridTracker"] = "testdata/grid.json"
	f.routes["/report/get"] = "testdata/report.json"
	ctx := context.Background()

	vehicles, positions, err := c.Grid(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(vehicles) != 6 || len(positions) != 6 {
		t.Fatalf("grid real: %d veículos, %d posições", len(vehicles), len(positions))
	}
	var v524 Veiculo
	for _, v := range vehicles {
		if v.ID == 524 {
			v524 = v
		}
	}
	if v524.ID == 0 || v524.Placa == "" || v524.Dispositivo == "" {
		t.Fatalf("veículo 524 incompleto: %+v", v524)
	}

	loc, _ := time.LoadLocation("America/Sao_Paulo")
	day := time.Date(2026, 10, 6, 0, 0, 0, 0, loc)
	got, err := c.Relatorio(ctx, v524, day, day.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 73 {
		t.Fatalf("esperava 73 posições, veio %d", len(got))
	}
	for _, p := range got {
		if p.VeiculoID != 524 || p.Em.Location() != time.UTC || p.Em.Before(day) || !p.Em.Before(day.AddDate(0, 0, 1)) {
			t.Fatalf("posição fora do esperado: %+v", p)
		}
	}
	var p Posicao
	for _, x := range got {
		if x.NSU == 104120141 {
			p = x
		}
	}
	p.Bruto = nil
	want := Posicao{
		NSU: 104120141, VeiculoID: 524,
		Em:  time.Date(2026, 10, 6, 10, 40, 41, 0, time.UTC), // 07:40:41 -03
		Lat: -29.605744, Lon: -54.834899,
		VelocidadeKmh: ptr[int16](0), Direcao: ptr[int16](5), Ignicao: ptr(true),
		HodometroKm: ptr(56934.30), Tensao: ptr(13.93), Bateria: ptr("4.10(96%)"),
		Horimetro: ptr("7311:32"), GPSValido: ptr(true), Fonte: ptr("Com GPS"),
		Endereco: ptr("Rua Exemplo 20"), Origem: OrigemRelatorio,
	}
	if diff := comparePositions(want, p); diff != "" {
		t.Errorf("posição real divergente:\n%s", diff)
	}

	// Veículo sem posições no dia: data.data vazio, sem erro.
	f.routes["/report/get"] = "testdata/report_empty.json"
	if got, err := c.Relatorio(ctx, v524, day, day.AddDate(0, 0, 1)); err != nil || len(got) != 0 {
		t.Errorf("relatório vazio: %d posições, err=%v", len(got), err)
	}
}

func comparePositions(a, b Posicao) string {
	ja, _ := json.MarshalIndent(a, "", " ")
	jb, _ := json.MarshalIndent(b, "", " ")
	if string(ja) == string(jb) {
		return ""
	}
	return "quer: " + string(ja) + "\nveio: " + string(jb)
}
