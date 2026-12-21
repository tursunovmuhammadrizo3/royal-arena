package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"pvp-platform/backend/internal/config"
	"pvp-platform/backend/internal/db"
)

func TestSignAndVerifyToken(t *testing.T) {
	now := time.Unix(1700000000, 0)
	playerSecret := "player-secret"
	adminSecret := "admin-secret"

	token, err := signToken(playerSecret, 42, rolePlayer, tokenTypePlayer, time.Hour, now)
	if err != nil {
		t.Fatalf("sign player token: %v", err)
	}

	claims, err := verifyToken(playerSecret, token, tokenTypePlayer, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("verify player token: %v", err)
	}
	if claims.UserID != 42 || claims.Role != rolePlayer {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	if _, err := verifyToken(adminSecret, token, tokenTypeAdmin, now); !errors.Is(err, errInvalidToken) {
		t.Fatalf("expected invalid token across secrets/types, got %v", err)
	}
	if _, err := verifyToken(playerSecret, token, tokenTypeAdmin, now); !errors.Is(err, errInvalidToken) {
		t.Fatalf("expected invalid token for mismatched token type, got %v", err)
	}
	if _, err := verifyToken(playerSecret, token, tokenTypePlayer, now.Add(2*time.Hour)); !errors.Is(err, errExpiredToken) {
		t.Fatalf("expected expired token error, got %v", err)
	}

	noneHeader := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	nonePayload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":1,"role":"admin","typ":"admin","iat":1700000000,"exp":1700003600}`))
	if _, err := verifyToken(adminSecret, noneHeader+"."+nonePayload+".", tokenTypeAdmin, now); !errors.Is(err, errInvalidToken) {
		t.Fatalf("expected alg none rejection, got %v", err)
	}
}

func TestDevLoginDisabledInProd(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	service := NewService(nil, Config{
		AppEnv:           config.EnvProd,
		TelegramBotToken: "123456:prod-token",
		JWTSecret:        "player-secret",
		AdminJWTSecret:   "admin-secret",
		JWTTTL:           time.Hour,
	}, logger)

	if _, err := service.AuthenticateDev(t.Context(), 100001, "ali_demo", ""); !errors.Is(err, ErrDevLoginDisabled) {
		t.Fatalf("expected ErrDevLoginDisabled, got %v", err)
	}

	mux := http.NewServeMux()
	NewHandler(service, logger).RegisterRoutes(mux)

	devReq := httptest.NewRequest(http.MethodPost, "/api/v1/dev/login", strings.NewReader(`{"telegram_id":100001,"username":"ali_demo"}`))
	devRec := httptest.NewRecorder()
	mux.ServeHTTP(devRec, devReq)
	if devRec.Code != http.StatusNotFound && devRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected dev login unregistered in prod, got status %d", devRec.Code)
	}

	cases := []struct {
		name string
		body string
	}{
		{name: "empty init_data", body: `{"init_data":""}`},
		{name: "whitespace init_data", body: `{"init_data":"   "}`},
		{name: "empty object", body: `{}`},
		{name: "dev_telegram_id in prod", body: `{"dev_telegram_id":1001}`},
		{name: "empty init_data with dev_telegram_id in prod", body: `{"init_data":"","dev_telegram_id":1001}`},
		{name: "non-empty init_data with dev_telegram_id in prod", body: `{"init_data":"abc","dev_telegram_id":1001}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/telegram", strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("expected 401 for %s in prod, got %d (%s)", tc.name, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestHandleTelegramAuthRejectsEmptyInitDataInDevWithoutDevID(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	service := NewService(nil, Config{
		AppEnv:    config.EnvDev,
		JWTSecret: "player-secret",
		JWTTTL:    time.Hour,
	}, logger)

	mux := http.NewServeMux()
	NewHandler(service, logger).RegisterRoutes(mux)

	for _, body := range []string{`{"init_data":""}`, `{"init_data":"","dev_telegram_id":0}`, `{"init_data":"","dev_telegram_id":-5}`} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/telegram", strings.NewReader(body))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for %s in dev, got %d", body, rec.Code)
		}
	}
}

func TestMeEndpointRequiresBearerToken(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	service := NewService(nil, Config{
		AppEnv:         config.EnvProd,
		JWTSecret:      "player-secret",
		AdminJWTSecret: "admin-secret",
		JWTTTL:         time.Hour,
	}, logger)

	mux := http.NewServeMux()
	NewHandler(service, logger).RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without bearer token, got %d", rec.Code)
	}
}

func TestBuildReferralLinkAndFormatMoney(t *testing.T) {
	if got := BuildReferralLink("pvp_games_bot", "K7X9M2PQ"); got != "https://t.me/pvp_games_bot?startapp=ref_K7X9M2PQ" {
		t.Fatalf("unexpected referral link: %q", got)
	}
	if got := BuildReferralLink(" @pvp_games_bot ", "K7X9M2PQ"); got != "https://t.me/pvp_games_bot?startapp=ref_K7X9M2PQ" {
		t.Fatalf("unexpected normalized referral link: %q", got)
	}
	if got := BuildReferralLink("", "K7X9M2PQ"); got != "" {
		t.Fatalf("expected empty referral link without bot username, got %q", got)
	}
	if got := BuildReferralLink("pvp_games_bot", "K7X9M2P0"); got != "" {
		t.Fatalf("expected empty referral link for invalid public code, got %q", got)
	}

	formatted, err := formatMoney("12.5")
	if err != nil {
		t.Fatalf("formatMoney error: %v", err)
	}
	if formatted != "12.500000000" {
		t.Fatalf("expected 12.500000000, got %q", formatted)
	}
	if _, err := formatMoney("not-a-number"); err == nil {
		t.Fatalf("expected error for invalid decimal")
	}
}

func TestGeneratePublicCode(t *testing.T) {
	code, err := GeneratePublicCode()
	if err != nil {
		t.Fatalf("generate public code: %v", err)
	}
	if _, ok := normalizePublicCode(code); !ok {
		t.Fatalf("generated invalid public code %q", code)
	}
	if strings.ContainsAny(code, "0O1I") {
		t.Fatalf("generated confusing public code %q", code)
	}
}

func TestAuthIntegrationFlows(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL or DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := db.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	defer pool.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := db.MigrateEmbedded(ctx, pool, logger); err != nil {
		t.Fatalf("migrate database: %v", err)
	}

	botToken := "999888:integration-bot-token"
	playerSecret := "integration-player-secret"
	adminSecret := "integration-admin-secret"
	service := NewService(pool, Config{
		AppEnv:              config.EnvProd,
		TelegramBotToken:    botToken,
		TelegramBotUsername: "test_pvp_bot",
		JWTSecret:           playerSecret,
		AdminJWTSecret:      adminSecret,
		JWTTTL:              time.Hour,
	}, logger)

	mux := http.NewServeMux()
	NewHandler(service, logger).RegisterRoutes(mux)
	mux.Handle("GET /api/admin/ping", service.RequireAdminAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))

	now := time.Now().UTC()
	refTgID := now.UnixNano()
	childTgID := refTgID + 1
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `
			DELETE FROM users WHERE id IN (
				SELECT user_id FROM user_identities WHERE provider = 'telegram' AND provider_uid IN ($1, $2)
			)
		`, strconv.FormatInt(refTgID, 10), strconv.FormatInt(childTgID, 10))
	})

	refUserJSON, _ := json.Marshal(telegramUser{ID: refTgID, Username: "ref_" + strconv.FormatInt(refTgID, 10), FirstName: "Referrer"})
	refInit := buildSignedInitData(botToken, map[string]string{
		"auth_date":   strconv.FormatInt(now.Unix(), 10),
		"start_param": "ref_99999999999",
		"user":        string(refUserJSON),
	})
	refAuth, err := service.AuthenticateTelegram(ctx, refInit)
	if err != nil {
		t.Fatalf("auth referrer: %v", err)
	}
	if refAuth.StartParam != "ref_99999999999" {
		t.Fatalf("expected start_param returned, got %q", refAuth.StartParam)
	}
	if refAuth.User.Balance != "0.000000000" {
		t.Fatalf("expected initial balance 0.000000000, got %q", refAuth.User.Balance)
	}
	if refAuth.User.PublicCode == "" || refAuth.User.ReferralLink != "https://t.me/test_pvp_bot?startapp=ref_"+refAuth.User.PublicCode {
		t.Fatalf("unexpected referral link: %q", refAuth.User.ReferralLink)
	}

	childUserJSON, _ := json.Marshal(telegramUser{ID: childTgID, Username: "ch_" + strconv.FormatInt(childTgID, 10), FirstName: "Child", LastName: "Player"})
	childInit := buildSignedInitData(botToken, map[string]string{
		"auth_date":   strconv.FormatInt(now.Unix(), 10),
		"start_param": "ref_" + refAuth.User.PublicCode,
		"user":        string(childUserJSON),
	})
	childAuth, err := service.AuthenticateTelegram(ctx, childInit)
	if err != nil {
		t.Fatalf("auth child: %v", err)
	}

	var storedReferrer *int64
	if err := pool.QueryRow(ctx, "SELECT referrer_id FROM users WHERE id = $1", childAuth.User.ID).Scan(&storedReferrer); err != nil {
		t.Fatalf("query child referrer: %v", err)
	}
	if storedReferrer == nil || *storedReferrer != refAuth.User.ID {
		t.Fatalf("expected referrer_id %d, got %v", refAuth.User.ID, storedReferrer)
	}
	if _, ok := normalizePublicCode(refAuth.User.PublicCode); !ok {
		t.Fatalf("invalid public code: %q", refAuth.User.PublicCode)
	}

	meReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meReq.Header.Set("Authorization", "Bearer "+childAuth.Token)
	meRec := httptest.NewRecorder()
	mux.ServeHTTP(meRec, meReq)
	if meRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/v1/auth/me, got %d (%s)", meRec.Code, meRec.Body.String())
	}
	var meProfile PlayerProfile
	if err := json.NewDecoder(meRec.Body).Decode(&meProfile); err != nil {
		t.Fatalf("decode me profile: %v", err)
	}
	if meProfile.ID != childAuth.User.ID || meProfile.DisplayName != "Child Player" || meProfile.ELORating != 1200 {
		t.Fatalf("unexpected me profile: %+v", meProfile)
	}
	if meProfile.AcceptedTermsAt != nil || meProfile.AcceptedTermsVersion != "" || meProfile.PreferredLang != "ru" || meProfile.PreferredTheme != "royal_stake" {
		t.Fatalf("unexpected default consent/preferences: %+v", meProfile)
	}

	termsReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/accept-terms", strings.NewReader(`{"version":"1.0"}`))
	termsReq.Header.Set("Authorization", "Bearer "+childAuth.Token)
	termsRec := httptest.NewRecorder()
	mux.ServeHTTP(termsRec, termsReq)
	if termsRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on accept-terms, got %d (%s)", termsRec.Code, termsRec.Body.String())
	}
	var acceptedProfile PlayerProfile
	if err := json.NewDecoder(termsRec.Body).Decode(&acceptedProfile); err != nil {
		t.Fatalf("decode accepted profile: %v", err)
	}
	if acceptedProfile.AcceptedTermsAt == nil || acceptedProfile.AcceptedTermsVersion != "1.0" {
		t.Fatalf("expected terms accepted v1.0, got %+v", acceptedProfile)
	}

	badTermsReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/accept-terms", strings.NewReader(`{"version":""}`))
	badTermsReq.Header.Set("Authorization", "Bearer "+childAuth.Token)
	badTermsRec := httptest.NewRecorder()
	mux.ServeHTTP(badTermsRec, badTermsReq)
	if badTermsRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on empty terms version, got %d", badTermsRec.Code)
	}

	prefReq := httptest.NewRequest(http.MethodPatch, "/api/v1/profile/preferences", strings.NewReader(`{"lang":"ru","theme":"roobet_midnight"}`))
	prefReq.Header.Set("Authorization", "Bearer "+childAuth.Token)
	prefRec := httptest.NewRecorder()
	mux.ServeHTTP(prefRec, prefReq)
	if prefRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on preferences update, got %d (%s)", prefRec.Code, prefRec.Body.String())
	}
	var prefProfile PlayerProfile
	if err := json.NewDecoder(prefRec.Body).Decode(&prefProfile); err != nil {
		t.Fatalf("decode pref profile: %v", err)
	}
	if prefProfile.PreferredLang != "ru" || prefProfile.PreferredTheme != "roobet_midnight" {
		t.Fatalf("unexpected updated preferences: %+v", prefProfile)
	}

	badPrefReq := httptest.NewRequest(http.MethodPatch, "/api/v1/profile/preferences", strings.NewReader(`{"lang":"de","theme":"invalid"}`))
	badPrefReq.Header.Set("Authorization", "Bearer "+childAuth.Token)
	badPrefRec := httptest.NewRecorder()
	mux.ServeHTTP(badPrefRec, badPrefReq)
	if badPrefRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid preferences, got %d", badPrefRec.Code)
	}

	if _, err := pool.Exec(ctx, "UPDATE users SET is_blocked = TRUE WHERE id = $1", childAuth.User.ID); err != nil {
		t.Fatalf("block child user: %v", err)
	}
	blockedRec := httptest.NewRecorder()
	mux.ServeHTTP(blockedRec, meReq)
	if blockedRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for blocked player, got %d", blockedRec.Code)
	}

	adminPingWithPlayer := httptest.NewRequest(http.MethodGet, "/api/admin/ping", nil)
	adminPingWithPlayer.Header.Set("Authorization", "Bearer "+refAuth.Token)
	adminPingRec := httptest.NewRecorder()
	mux.ServeHTTP(adminPingRec, adminPingWithPlayer)
	if adminPingRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when player token used on admin route, got %d", adminPingRec.Code)
	}

	adminEmail := "auth_test_admin_" + strconv.FormatInt(now.UnixNano(), 10) + "@example.com"
	adminPass := "StrongPass!123"
	var existingAdmin bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE role = 'admin')").Scan(&existingAdmin); err != nil {
		t.Fatalf("check existing admin: %v", err)
	}
	if !existingAdmin {
		if err := SeedAdmin(ctx, pool, adminEmail, adminPass, logger); err != nil {
			t.Fatalf("seed admin first time: %v", err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(context.Background(), `
				DELETE FROM users WHERE id IN (
					SELECT user_id FROM user_identities WHERE provider = 'email' AND provider_uid = $1
				)
			`, adminEmail)
		})
		if err := SeedAdmin(ctx, pool, adminEmail, "DifferentPass!456", logger); err != nil {
			t.Fatalf("seed admin second time: %v", err)
		}
		var hash string
		if err := pool.QueryRow(ctx, "SELECT password_hash FROM user_identities WHERE provider = 'email' AND provider_uid = $1", adminEmail).Scan(&hash); err != nil {
			t.Fatalf("read admin hash: %v", err)
		}
		if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(adminPass)); err != nil {
			t.Fatalf("expected SeedAdmin not to overwrite existing password: %v", err)
		}
		adminAuth, err := service.AuthenticateAdmin(ctx, adminEmail, adminPass)
		if err != nil {
			t.Fatalf("authenticate admin: %v", err)
		}
		okReq := httptest.NewRequest(http.MethodGet, "/api/admin/ping", nil)
		okReq.Header.Set("Authorization", "Bearer "+adminAuth.Token)
		okRec := httptest.NewRecorder()
		mux.ServeHTTP(okRec, okReq)
		if okRec.Code != http.StatusOK {
			t.Fatalf("expected 200 on admin ping, got %d", okRec.Code)
		}
	}
}
