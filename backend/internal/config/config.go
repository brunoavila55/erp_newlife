package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port          string
	DatabaseURL   string
	AdminName     string
	AdminLogin    string
	AdminPassword string
	CookieSecure  bool
	DataDir       string
	OCRLanguage   string
	MonitorKey    string

	// Rastreador (STC). A coleta só roda com TRACKER_COLLECT=true e deve ficar
	// ligada em um único ambiente (a cota da STC é uma só).
	TrackerCollect     bool
	TrackerInitialDays int
	TrackerMap         string
	STCBaseURL         string
	STCUser            string
	STCPassword        string
	STCClient          string

	// Workers AI (Cloudflare): tira-dúvidas e Assistente ERP.
	CFAccountID     string
	CFToken         string
	CFAIModel       string
	NeuronsInPerM   float64
	NeuronsOutPerM  float64
	NeuronsPerDay   float64
	ERPImport       bool
	ERPAIModel      string
	ERPMaxImages    int
	ConfluenceURL   string
	ConfluenceSpace string
	ConfluenceEmail string
	ConfluenceToken string
	ConfluenceCloud string

	MKEnabled                   bool
	MKBaseURL                   *url.URL
	MKServiceCode               string
	MKUserAccessToken           string
	MKWebserviceCounterPassword string
	MKHTTPTimeout               time.Duration
	MKTokenTTL                  time.Duration
}

func Load() (Config, error) {
	cfg := Config{
		Port:                        env("HTTP_PORT", "8080"),
		DatabaseURL:                 strings.TrimSpace(os.Getenv("DATABASE_URL")),
		AdminName:                   env("ADMIN_NAME", "Administrador"),
		AdminLogin:                  strings.ToLower(strings.TrimSpace(os.Getenv("ADMIN_LOGIN"))),
		DataDir:                     env("DATA_DIR", "/data"),
		OCRLanguage:                 env("OCR_LANGUAGE", "eng"),
		MonitorKey:                  strings.TrimSpace(os.Getenv("MONITOR_KEY")),
		TrackerMap:                  strings.TrimSpace(os.Getenv("TRACKER_MAP")),
		STCBaseURL:                  env("STC_BASE_URL", "https://ap3.stc.srv.br/integration/prod/sys/"),
		STCUser:                     strings.TrimSpace(os.Getenv("STC_USER")),
		STCPassword:                 os.Getenv("STC_PASSWORD"),
		STCClient:                   env("STC_CLIENT", "dfensul"),
		CFAccountID:                 strings.TrimSpace(os.Getenv("CF_ACCOUNT_ID")),
		CFToken:                     strings.TrimSpace(os.Getenv("CF_API_TOKEN")),
		CFAIModel:                   env("CF_AI_MODEL", "@cf/qwen/qwen3-30b-a3b-fp8"),
		NeuronsInPerM:               envFloat("CF_AI_NEURONS_ENTRADA_M", 4625),
		NeuronsOutPerM:              envFloat("CF_AI_NEURONS_SAIDA_M", 30475),
		NeuronsPerDay:               envFloat("ASSISTENTE_NEURONS_DIA", 9500),
		ERPAIModel:                  env("ERP_AI_MODEL", "@cf/meta/llama-4-scout-17b-16e-instruct"),
		ERPMaxImages:                4,
		ConfluenceURL:               strings.TrimSpace(os.Getenv("CONFLUENCE_URL")),
		ConfluenceSpace:             env("CONFLUENCE_ESPACO", "MK30"),
		ConfluenceEmail:             strings.TrimSpace(os.Getenv("CONFLUENCE_EMAIL")),
		ConfluenceToken:             strings.TrimSpace(os.Getenv("CONFLUENCE_API_TOKEN")),
		ConfluenceCloud:             strings.TrimSpace(os.Getenv("CONFLUENCE_CLOUD_ID")),
		AdminPassword:               os.Getenv("ADMIN_PASSWORD"),
		MKServiceCode:               strings.TrimSpace(os.Getenv("MK_SERVICE_CODE")),
		MKUserAccessToken:           strings.TrimSpace(os.Getenv("MK_USER_ACCESS_TOKEN")),
		MKWebserviceCounterPassword: strings.TrimSpace(os.Getenv("MK_WEBSERVICE_COUNTER_PASSWORD")),
	}
	var errs []error

	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL é obrigatório"))
	}
	if cfg.AdminPassword != "" && len(cfg.AdminPassword) < 8 {
		errs = append(errs, errors.New("ADMIN_PASSWORD precisa ter pelo menos 8 caracteres"))
	}

	var err error
	if cfg.CookieSecure, err = boolean("COOKIE_SECURE", true); err != nil {
		errs = append(errs, err)
	}
	if cfg.MKHTTPTimeout, err = duration("MK_HTTP_TIMEOUT", 10*time.Second); err != nil {
		errs = append(errs, err)
	}
	if cfg.MKTokenTTL, err = duration("MK_TOKEN_TTL", 10*time.Minute); err != nil {
		errs = append(errs, err)
	}
	if cfg.TrackerCollect, err = boolean("TRACKER_COLLECT", false); err != nil {
		errs = append(errs, err)
	}
	cfg.TrackerInitialDays = 400
	if v := strings.TrimSpace(os.Getenv("TRACKER_INITIAL_DAYS")); v != "" {
		if n, err := strconv.Atoi(v); err != nil || n < 1 || n > 2000 {
			errs = append(errs, errors.New("TRACKER_INITIAL_DAYS inválido"))
		} else {
			cfg.TrackerInitialDays = n
		}
	}
	if cfg.TrackerCollect && (cfg.STCUser == "" || cfg.STCPassword == "") {
		errs = append(errs, errors.New("TRACKER_COLLECT=true exige STC_USER e STC_PASSWORD"))
	}
	if cfg.ERPImport, err = boolean("ERP_IMPORTAR", false); err != nil {
		errs = append(errs, err)
	}
	if cfg.MKEnabled, err = boolean("MK_ENABLED", false); err != nil {
		errs = append(errs, err)
	}
	if raw := strings.TrimSpace(os.Getenv("MK_BASE_URL")); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "" || u.Host == "" {
			errs = append(errs, errors.New("MK_BASE_URL inválida"))
		} else {
			cfg.MKBaseURL = u
		}
	}
	if cfg.MKEnabled && (cfg.MKBaseURL == nil || cfg.MKServiceCode == "" || cfg.MKUserAccessToken == "" || cfg.MKWebserviceCounterPassword == "") {
		errs = append(errs, errors.New("MK_ENABLED=true exige MK_BASE_URL, MK_SERVICE_CODE, MK_USER_ACCESS_TOKEN e MK_WEBSERVICE_COUNTER_PASSWORD"))
	}

	return cfg, errors.Join(errs...)
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func duration(key string, def time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return def, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s inválido", key)
	}
	return d, nil
}

func boolean(key string, def bool) (bool, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s inválido", key)
	}
	return b, nil
}

func envFloat(key string, def float64) float64 {
	if v, err := strconv.ParseFloat(strings.TrimSpace(os.Getenv(key)), 64); err == nil && v > 0 {
		return v
	}
	return def
}
