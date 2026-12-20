package config

import (
	"os"
	"path/filepath"
	"testing"
)

func clearConfigEnv(t *testing.T) {
	t.Helper()
	keys := []string{
		"APP_ENV",
		"DEV_SIMULATION",
		"DEV_DATA_PATH",
		"PORT",
		"LOG_LEVEL",
		"DATABASE_URL",
		"MIGRATIONS_DIR",
		"CORS_ALLOWED_ORIGINS",
		"TRUSTED_PROXY_CIDRS",
		"TELEGRAM_BOT_TOKEN",
		"TELEGRAM_BOT_USERNAME",
		"JWT_SECRET",
		"ADMIN_JWT_SECRET",
		"JWT_TTL_HOURS",
		"ADMIN_SEED_EMAIL",
		"ADMIN_SEED_PASSWORD",
		"ADMIN_EMAIL",
		"ADMIN_PASSWORD",
		"TON_NETWORK",
		"TON_API_URL",
		"TON_API_KEY",
		"TON_HOT_WALLET_ADDRESS",
		"TON_HOT_WALLET_MNEMONIC",
		"TON_COLD_WALLET_ADDRESS",
		"TON_LITE_CONFIG_URL",
		"TON_POLL_INTERVAL_SECONDS",
		"SHUTDOWN_TIMEOUT_SECONDS",
		"READ_TIMEOUT_SECONDS",
		"WRITE_TIMEOUT_SECONDS",
		"IDLE_TIMEOUT_SECONDS",
	}
	for _, key := range keys {
		t.Setenv(key, "")
	}
}

func setValidProdEnv(t *testing.T) {
	t.Helper()
	clearConfigEnv(t)
	t.Setenv("APP_ENV", "prod")
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost:5432/db")
	t.Setenv("JWT_SECRET", "player-secret-with-at-least-32-characters-123")
	t.Setenv("ADMIN_JWT_SECRET", "admin-secret-with-at-least-32-characters-456")
	t.Setenv("TELEGRAM_BOT_TOKEN", "123456:prod-telegram-token")
	t.Setenv("TELEGRAM_BOT_USERNAME", "pvp_games_bot")
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://tma.example.com,https://admin.example.com")
	t.Setenv("TON_HOT_WALLET_ADDRESS", "EQHotWalletAddress")
	t.Setenv("TON_HOT_WALLET_MNEMONIC", "word1 word2 word3")
	t.Setenv("TON_COLD_WALLET_ADDRESS", "EQColdWalletAddress")
}

func TestProdForcesDevSimulationFalse(t *testing.T) {
	setValidProdEnv(t)
	t.Setenv("DEV_SIMULATION", "true")

	cfg, err := loadFromEnv()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.DevSimulation {
		t.Fatalf("expected DevSimulation to be forced false in prod")
	}
}

func TestProdValidationFailsOnMissingOrPlaceholderSecrets(t *testing.T) {
	cases := []struct {
		name  string
		apply func(t *testing.T)
	}{
		{
			name:  "empty database url",
			apply: func(t *testing.T) { t.Setenv("DATABASE_URL", "") },
		},
		{
			name:  "empty jwt secret",
			apply: func(t *testing.T) { t.Setenv("JWT_SECRET", "") },
		},
		{
			name:  "short jwt secret",
			apply: func(t *testing.T) { t.Setenv("JWT_SECRET", "too-short") },
		},
		{
			name:  "empty admin jwt secret",
			apply: func(t *testing.T) { t.Setenv("ADMIN_JWT_SECRET", "") },
		},
		{
			name:  "identical jwt secrets",
			apply: func(t *testing.T) { t.Setenv("ADMIN_JWT_SECRET", "player-secret-with-at-least-32-characters-123") },
		},
		{
			name:  "placeholder database url",
			apply: func(t *testing.T) { t.Setenv("DATABASE_URL", "postgres://change_in_prod@localhost/db") },
		},
		{
			name:  "placeholder jwt secret",
			apply: func(t *testing.T) { t.Setenv("JWT_SECRET", "please_change_in_prod_key_1234567890") },
		},
		{
			name:  "placeholder admin jwt secret uppercase",
			apply: func(t *testing.T) { t.Setenv("ADMIN_JWT_SECRET", "CHANGE_IN_PROD_12345678901234567890") },
		},
		{
			name:  "empty telegram bot token",
			apply: func(t *testing.T) { t.Setenv("TELEGRAM_BOT_TOKEN", "") },
		},
		{
			name:  "empty telegram bot username",
			apply: func(t *testing.T) { t.Setenv("TELEGRAM_BOT_USERNAME", "") },
		},
		{
			name:  "empty cors origins",
			apply: func(t *testing.T) { t.Setenv("CORS_ALLOWED_ORIGINS", "") },
		},
		{
			name:  "wildcard cors origin",
			apply: func(t *testing.T) { t.Setenv("CORS_ALLOWED_ORIGINS", "*") },
		},
		{
			name:  "empty hot wallet address",
			apply: func(t *testing.T) { t.Setenv("TON_HOT_WALLET_ADDRESS", "") },
		},
		{
			name:  "empty hot wallet mnemonic",
			apply: func(t *testing.T) { t.Setenv("TON_HOT_WALLET_MNEMONIC", "") },
		},
		{
			name:  "empty cold wallet address",
			apply: func(t *testing.T) { t.Setenv("TON_COLD_WALLET_ADDRESS", "") },
		},
		{
			name:  "short admin seed password",
			apply: func(t *testing.T) { t.Setenv("ADMIN_SEED_PASSWORD", "short") },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setValidProdEnv(t)
			tc.apply(t)

			if _, err := loadFromEnv(); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestTrustedProxyCIDRsValidation(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("APP_ENV", "dev")
	t.Setenv("TRUSTED_PROXY_CIDRS", "127.0.0.1, 10.0.0.0/8")

	cfg, err := loadFromEnv()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cfg.TrustedProxyCIDRs) != 2 {
		t.Fatalf("expected 2 trusted proxy entries, got %#v", cfg.TrustedProxyCIDRs)
	}

	t.Setenv("TRUSTED_PROXY_CIDRS", "not-an-ip")
	if _, err := loadFromEnv(); err == nil {
		t.Fatalf("expected error for invalid TRUSTED_PROXY_CIDRS")
	}
}

func TestDevSimulationAndAdminSeedPrecedence(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("APP_ENV", "dev")
	t.Setenv("DEV_SIMULATION", "true")
	t.Setenv("TELEGRAM_BOT_USERNAME", "my_test_bot")
	t.Setenv("ADMIN_EMAIL", "legacy@example.com")
	t.Setenv("ADMIN_PASSWORD", "legacy-pass")

	cfg, err := loadFromEnv()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cfg.DevSimulation {
		t.Fatalf("expected DevSimulation true in dev")
	}
	if cfg.DevDataPath != "../devdata/fake_seed.json" {
		t.Fatalf("unexpected DevDataPath: %q", cfg.DevDataPath)
	}
	if cfg.TelegramBotUsername != "my_test_bot" {
		t.Fatalf("unexpected TelegramBotUsername: %q", cfg.TelegramBotUsername)
	}
	if cfg.AdminEmail != "legacy@example.com" || cfg.AdminPassword != "legacy-pass" {
		t.Fatalf("expected fallback admin credentials, got %q", cfg.AdminEmail)
	}

	t.Setenv("ADMIN_SEED_EMAIL", "seed@example.com")
	t.Setenv("ADMIN_SEED_PASSWORD", "seed-pass")

	cfg, err = loadFromEnv()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.AdminEmail != "seed@example.com" || cfg.AdminPassword != "seed-pass" {
		t.Fatalf("expected ADMIN_SEED_* precedence, got %q", cfg.AdminEmail)
	}
}

func TestLoadDotEnvFilesPreservesExistingEnvAndIgnoresMissing(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")
	content := "TELEGRAM_BOT_USERNAME=from_file\nDEV_DATA_PATH=custom/seed.json\n"
	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp env: %v", err)
	}

	t.Setenv("TELEGRAM_BOT_USERNAME", "from_os")
	if err := os.Unsetenv("DEV_DATA_PATH"); err != nil {
		t.Fatalf("unset DEV_DATA_PATH: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Unsetenv("DEV_DATA_PATH")
	})

	missingPath := filepath.Join(dir, "missing.env")
	if err := loadDotEnvFiles(missingPath, envPath); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got := os.Getenv("TELEGRAM_BOT_USERNAME"); got != "from_os" {
		t.Fatalf("expected existing env preserved, got %q", got)
	}
	if got := os.Getenv("DEV_DATA_PATH"); got != "custom/seed.json" {
		t.Fatalf("expected file env loaded, got %q", got)
	}
}

func TestParseOriginsAndInvalidBool(t *testing.T) {
	origins := parseOrigins("https://tma.example.com/, https://admin.example.com///, ", EnvProd)
	if len(origins) != 2 || origins[0] != "https://tma.example.com" || origins[1] != "https://admin.example.com" {
		t.Fatalf("unexpected normalized origins: %#v", origins)
	}

	clearConfigEnv(t)
	t.Setenv("APP_ENV", "dev")
	t.Setenv("DEV_SIMULATION", "not-a-bool")
	if _, err := loadFromEnv(); err == nil {
		t.Fatalf("expected error for invalid DEV_SIMULATION")
	}
}
