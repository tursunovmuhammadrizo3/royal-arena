package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

const (
	EnvDev          = "dev"
	EnvProd         = "prod"
	minSecretLength = 32
	minAdminPassLen = 12
)

type Config struct {
	Env                  string
	DevSimulation        bool
	DevDataPath          string
	Port                 string
	LogLevel             slog.Level
	DatabaseURL          string
	MigrationsDir        string
	CORSAllowedOrigins   []string
	TrustedProxyCIDRs    []string
	FrontendTMAURL       string
	PublicURL            string
	PublicAppDomain      string
	TelegramBotToken     string
	TelegramBotUsername  string
	JWTSecret            string
	AdminJWTSecret       string
	JWTTTL               time.Duration
	AdminEmail           string
	AdminPassword        string
	TonNetwork           string
	TonAPIURL            string
	TonAPIKey            string
	TonHotWalletAddress  string
	TonHotWalletMnemonic string
	TonColdWalletAddress string
	TonLiteConfigURL     string
	TonPollInterval      time.Duration
	ShutdownTimeout      time.Duration
	ReadTimeout          time.Duration
	WriteTimeout         time.Duration
	IdleTimeout          time.Duration
}

func Load() (Config, error) {
	if err := loadDotEnvFiles(".env", "../.env"); err != nil {
		return Config{}, err
	}

	return loadFromEnv()
}

func loadDotEnvFiles(paths ...string) error {
	for _, path := range paths {
		if err := godotenv.Load(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("load %s: %w", path, err)
		}
	}
	return nil
}

func loadFromEnv() (Config, error) {
	env := strings.ToLower(readEnvOrDefault("APP_ENV", EnvDev))
	if env != EnvDev && env != EnvProd {
		return Config{}, fmt.Errorf("invalid APP_ENV %q: must be %q or %q", env, EnvDev, EnvProd)
	}

	devSimulation, err := readBoolOrDefault("DEV_SIMULATION", false)
	if err != nil {
		return Config{}, err
	}
	if env != EnvDev {
		devSimulation = false
	}

	port := readEnvOrDefault("PORT", "8080")
	portNum, err := strconv.Atoi(port)
	if err != nil || portNum < 1 || portNum > 65535 {
		return Config{}, fmt.Errorf("invalid PORT %q: must be between 1 and 65535", port)
	}

	logLevel, err := parseLogLevel(os.Getenv("LOG_LEVEL"), env)
	if err != nil {
		return Config{}, err
	}

	jwtTTL, err := readPositiveDuration("JWT_TTL_HOURS", 24, time.Hour)
	if err != nil {
		return Config{}, err
	}

	tonNetwork, err := parseTonNetwork(os.Getenv("TON_NETWORK"), env)
	if err != nil {
		return Config{}, err
	}

	tonPollInterval, err := readPositiveDuration("TON_POLL_INTERVAL_SECONDS", 10, time.Second)
	if err != nil {
		return Config{}, err
	}

	shutdownTimeout, err := readPositiveDuration("SHUTDOWN_TIMEOUT_SECONDS", 10, time.Second)
	if err != nil {
		return Config{}, err
	}

	readTimeout, err := readPositiveDuration("READ_TIMEOUT_SECONDS", 15, time.Second)
	if err != nil {
		return Config{}, err
	}

	writeTimeout, err := readPositiveDuration("WRITE_TIMEOUT_SECONDS", 15, time.Second)
	if err != nil {
		return Config{}, err
	}

	idleTimeout, err := readPositiveDuration("IDLE_TIMEOUT_SECONDS", 60, time.Second)
	if err != nil {
		return Config{}, err
	}

	trustedProxyCIDRs, err := parseTrustedProxyCIDRs(os.Getenv("TRUSTED_PROXY_CIDRS"))
	if err != nil {
		return Config{}, err
	}

	corsOrigins := parseOrigins(os.Getenv("CORS_ALLOWED_ORIGINS"), env)
	frontendTMAURL := strings.TrimRight(strings.TrimSpace(os.Getenv("FRONTEND_TMA_URL")), "/")
	if frontendTMAURL == "" {
		for _, origin := range corsOrigins {
			if origin != "*" {
				frontendTMAURL = origin
				break
			}
		}
	}
	publicURL := strings.TrimRight(readFirstEnv("PUBLIC_URL", "RENDER_EXTERNAL_URL"), "/")
	publicAppDomain := normalizeAppDomain(readFirstEnv("PUBLIC_APP_DOMAIN"))
	if publicAppDomain == "" {
		publicAppDomain = normalizeAppDomain(publicURL)
	}

	cfg := Config{
		Env:                  env,
		DevSimulation:        devSimulation,
		DevDataPath:          readEnvOrDefault("DEV_DATA_PATH", "../devdata/fake_seed.json"),
		Port:                 port,
		LogLevel:             logLevel,
		DatabaseURL:          strings.TrimSpace(os.Getenv("DATABASE_URL")),
		MigrationsDir:        readEnvOrDefault("MIGRATIONS_DIR", "migrations"),
		CORSAllowedOrigins:   corsOrigins,
		TrustedProxyCIDRs:    trustedProxyCIDRs,
		FrontendTMAURL:       frontendTMAURL,
		PublicURL:            publicURL,
		PublicAppDomain:      publicAppDomain,
		TelegramBotToken:     strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN")),
		TelegramBotUsername:  strings.TrimSpace(os.Getenv("TELEGRAM_BOT_USERNAME")),
		JWTSecret:            strings.TrimSpace(os.Getenv("JWT_SECRET")),
		AdminJWTSecret:       strings.TrimSpace(os.Getenv("ADMIN_JWT_SECRET")),
		JWTTTL:               jwtTTL,
		AdminEmail:           strings.TrimSpace(readFirstEnv("ADMIN_SEED_EMAIL", "ADMIN_EMAIL")),
		AdminPassword:        readFirstRawEnv("ADMIN_SEED_PASSWORD", "ADMIN_PASSWORD"),
		TonNetwork:           tonNetwork,
		TonAPIURL:            readEnvOrDefault("TON_API_URL", defaultTonAPIURL(tonNetwork)),
		TonAPIKey:            strings.TrimSpace(os.Getenv("TON_API_KEY")),
		TonHotWalletAddress:  strings.TrimSpace(os.Getenv("TON_HOT_WALLET_ADDRESS")),
		TonHotWalletMnemonic: strings.TrimSpace(os.Getenv("TON_HOT_WALLET_MNEMONIC")),
		TonColdWalletAddress: strings.TrimSpace(os.Getenv("TON_COLD_WALLET_ADDRESS")),
		TonLiteConfigURL:     readEnvOrDefault("TON_LITE_CONFIG_URL", defaultTonLiteConfigURL(tonNetwork)),
		TonPollInterval:      tonPollInterval,
		ShutdownTimeout:      shutdownTimeout,
		ReadTimeout:          readTimeout,
		WriteTimeout:         writeTimeout,
		IdleTimeout:          idleTimeout,
	}

	if err := validateProdConfig(cfg); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func validateProdConfig(cfg Config) error {
	if cfg.Env != EnvProd {
		return nil
	}

	required := []struct {
		name  string
		value string
	}{
		{name: "DATABASE_URL", value: cfg.DatabaseURL},
		{name: "JWT_SECRET", value: cfg.JWTSecret},
		{name: "ADMIN_JWT_SECRET", value: cfg.AdminJWTSecret},
		{name: "TELEGRAM_BOT_TOKEN", value: cfg.TelegramBotToken},
		{name: "TELEGRAM_BOT_USERNAME", value: cfg.TelegramBotUsername},
		{name: "TON_HOT_WALLET_ADDRESS", value: cfg.TonHotWalletAddress},
		{name: "TON_HOT_WALLET_MNEMONIC", value: cfg.TonHotWalletMnemonic},
		{name: "TON_COLD_WALLET_ADDRESS", value: cfg.TonColdWalletAddress},
	}

	for _, item := range required {
		if item.value == "" || strings.Contains(strings.ToLower(item.value), "change_in_prod") {
			return fmt.Errorf("invalid %s for prod environment: must be set and must not contain change_in_prod", item.name)
		}
	}

	if len(cfg.JWTSecret) < minSecretLength {
		return fmt.Errorf("invalid JWT_SECRET for prod environment: must be at least %d characters", minSecretLength)
	}
	if len(cfg.AdminJWTSecret) < minSecretLength {
		return fmt.Errorf("invalid ADMIN_JWT_SECRET for prod environment: must be at least %d characters", minSecretLength)
	}
	if cfg.JWTSecret == cfg.AdminJWTSecret {
		return errors.New("invalid JWT secrets for prod environment: JWT_SECRET and ADMIN_JWT_SECRET must differ")
	}
	if len(cfg.CORSAllowedOrigins) == 0 || slices.Contains(cfg.CORSAllowedOrigins, "*") {
		return errors.New("invalid CORS_ALLOWED_ORIGINS for prod environment: must specify explicit origins without wildcard")
	}
	if cfg.AdminPassword != "" && len(cfg.AdminPassword) < minAdminPassLen {
		return fmt.Errorf("invalid ADMIN_SEED_PASSWORD for prod environment: must be at least %d characters", minAdminPassLen)
	}

	return nil
}

func parseTrustedProxyCIDRs(raw string) ([]string, error) {
	parts := strings.Split(raw, ",")
	cidrs := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		if strings.Contains(trimmed, "/") {
			if _, err := netip.ParsePrefix(trimmed); err != nil {
				return nil, fmt.Errorf("invalid TRUSTED_PROXY_CIDRS entry %q: %w", trimmed, err)
			}
		} else {
			if _, err := netip.ParseAddr(trimmed); err != nil {
				return nil, fmt.Errorf("invalid TRUSTED_PROXY_CIDRS entry %q: %w", trimmed, err)
			}
		}
		cidrs = append(cidrs, trimmed)
	}
	return cidrs, nil
}

func readFirstEnv(keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value
		}
	}
	return ""
}

func readFirstRawEnv(keys ...string) string {
	for _, key := range keys {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	return ""
}

func readBoolOrDefault(key string, fallback bool) (bool, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}

	value, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("invalid %s %q: must be true or false", key, raw)
	}

	return value, nil
}

func (c Config) Address() string {
	return ":" + c.Port
}

func readEnvOrDefault(key string, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}

func readPositiveDuration(key string, fallback int, unit time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return time.Duration(fallback) * unit, nil
	}

	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("invalid %s %q: must be a positive integer", key, raw)
	}

	return time.Duration(value) * unit, nil
}

func parseLogLevel(raw string, env string) (slog.Level, error) {
	levelText := strings.ToLower(strings.TrimSpace(raw))
	if levelText == "" {
		if env == EnvProd {
			return slog.LevelInfo, nil
		}
		return slog.LevelDebug, nil
	}

	switch levelText {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("invalid LOG_LEVEL %q: must be debug, info, warn, or error", raw)
	}
}

func parseOrigins(raw string, env string) []string {
	parts := strings.Split(raw, ",")
	origins := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimRight(strings.TrimSpace(part), "/")
		if trimmed != "" {
			origins = append(origins, trimmed)
		}
	}

	if len(origins) == 0 && env == EnvDev {
		return []string{"http://localhost:4200", "http://localhost:4201"}
	}

	return origins
}

func parseTonNetwork(raw string, env string) (string, error) {
	network := strings.ToLower(strings.TrimSpace(raw))
	if network == "" {
		if env == EnvProd {
			return "mainnet", nil
		}
		return "testnet", nil
	}
	if network != "testnet" && network != "mainnet" {
		return "", fmt.Errorf("invalid TON_NETWORK %q: must be testnet or mainnet", raw)
	}
	return network, nil
}

func defaultTonAPIURL(network string) string {
	if network == "mainnet" {
		return "https://toncenter.com/api/v2"
	}
	return "https://testnet.toncenter.com/api/v2"
}

func defaultTonLiteConfigURL(network string) string {
	if network == "mainnet" {
		return "https://ton.org/global.config.json"
	}
	return "https://ton.org/testnet-global.config.json"
}

func normalizeAppDomain(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.Contains(trimmed, "://") {
		parsed, err := url.Parse(trimmed)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(parsed.Host)
	}
	trimmed = strings.TrimRight(trimmed, "/")
	if slashIdx := strings.IndexByte(trimmed, '/'); slashIdx >= 0 {
		trimmed = trimmed[:slashIdx]
	}
	return strings.TrimSpace(trimmed)
}
