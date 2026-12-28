package share

import (
	"bytes"
	"context"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/auth"
	"pvp-platform/backend/internal/db"
)

func TestRenderVictoryCardPNG(t *testing.T) {
	cases := []struct {
		name string
		card VictoryCard
	}{
		{
			name: "real_poker_win",
			card: VictoryCard{
				Token:      "0123456789abcdef0123456789abcdef",
				UserID:     1,
				Username:   "champion_uz",
				GameCode:   "poker",
				WinAmount:  decimal.RequireFromString("2.400000000"),
				IsFreeGame: false,
			},
		},
		{
			name: "free_chess_win",
			card: VictoryCard{
				Token:      "fedcba9876543210fedcba9876543210",
				UserID:     2,
				Username:   "grandmaster",
				GameCode:   "chess",
				WinAmount:  decimal.Zero,
				IsFreeGame: true,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := RenderVictoryCardPNG(tc.card, "duelclub_bot")
			if err != nil {
				t.Fatalf("render failed: %v", err)
			}
			img, err := png.Decode(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("decode png failed: %v", err)
			}
			bounds := img.Bounds()
			if bounds.Dx() != 1080 || bounds.Dy() != 1920 {
				t.Fatalf("expected 1080x1920, got %dx%d", bounds.Dx(), bounds.Dy())
			}
		})
	}
}

func TestFormatWinAmountTON(t *testing.T) {
	if got := FormatWinAmountTON(decimal.RequireFromString("2.4")); got != "+2.40 TON" {
		t.Fatalf("got %q", got)
	}
	if got := FormatWinAmountTON(decimal.RequireFromString("10.000000000")); got != "+10.00 TON" {
		t.Fatalf("got %q", got)
	}
	if got := FormatWinAmountTON(decimal.RequireFromString("1.2345")); got != "+1.2345 TON" {
		t.Fatalf("got %q", got)
	}
	if got := FormatWinAmountTON(decimal.RequireFromString("0.556")); got != "+0.556 TON" {
		t.Fatalf("got %q", got)
	}
}

func TestShareHelpers(t *testing.T) {
	if !IsValidToken("0123456789abcdef0123456789abcdef") {
		t.Fatalf("expected valid token")
	}
	if IsValidToken("0123456789ABCDEF0123456789ABCDEF") {
		t.Fatalf("expected uppercase token rejected")
	}
	if IsValidToken("short") {
		t.Fatalf("expected short token rejected")
	}
	if got := BuildShareCardURL("https://example.com/", "abc"); got != "https://example.com/api/v1/share/victory/abc.png" {
		t.Fatalf("unexpected url %q", got)
	}
	if got := BuildShareCardURL("api.duelclub.io", "abc"); got != "https://api.duelclub.io/api/v1/share/victory/abc.png" {
		t.Fatalf("unexpected url %q", got)
	}
	if got := BuildShareBotLink("@my_bot", "AB12CD34"); !strings.EqualFold(got, "https://t.me/my_bot?startapp=ref_AB12CD34") {
		t.Fatalf("unexpected bot link %q", got)
	}
}

type stubCardFetcher struct {
	card VictoryCard
	bot  string
}

func (s stubCardFetcher) GetCard(_ context.Context, token string) (VictoryCard, error) {
	if token != s.card.Token {
		return VictoryCard{}, ErrCardNotFound
	}
	return s.card, nil
}

func (s stubCardFetcher) BotUsername() string {
	return s.bot
}

func TestVictoryCardHTTPHandlerSuccess(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	token := "0123456789abcdef0123456789abcdef"
	mux := http.NewServeMux()
	newHandlerWithFetcher(stubCardFetcher{
		card: VictoryCard{
			Token:      token,
			Username:   "hero_player",
			GameCode:   "poker",
			WinAmount:  decimal.RequireFromString("2.400000000"),
			IsFreeGame: false,
		},
		bot: "duelclub_bot",
	}, logger).RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/share/victory/"+token+".png", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("expected Content-Type image/png, got %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=86400" {
		t.Fatalf("expected Cache-Control public, max-age=86400, got %q", cc)
	}
	img, err := png.Decode(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("decode png bytes: %v", err)
	}
	if img.Bounds().Dx() != 1080 || img.Bounds().Dy() != 1920 {
		t.Fatalf("expected 1080x1920 png, got %dx%d", img.Bounds().Dx(), img.Bounds().Dy())
	}
}

func TestVictoryCardEndpointInvalidTokens(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewService(nil, Config{PublicAppDomain: "api.example.com", BotUsername: "duelclub_bot"}, logger)
	mux := http.NewServeMux()
	NewHandler(svc, logger).RegisterRoutes(mux)

	for _, path := range []string{
		"/api/v1/share/victory/not-a-png",
		"/api/v1/share/victory/short.png",
		"/api/v1/share/victory/0123456789ABCDEF0123456789ABCDEF.png",
		"/api/v1/share/victory/0123456789abcdef0123456789abcdef.png",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("path %s: expected 404, got %d", path, rec.Code)
		}
	}
}

func TestShareCardIntegration(t *testing.T) {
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
	if err := db.Migrate(ctx, pool, "../../migrations", logger); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}

	code, err := auth.GeneratePublicCode()
	if err != nil {
		t.Fatalf("generate public code: %v", err)
	}
	var userID int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO users (public_code, username, role)
		VALUES ($1, $2, 'player')
		RETURNING id
	`, code, "share_u_"+strings.ToLower(code)).Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	svc := NewService(pool, Config{PublicAppDomain: "api.duelclub.io", BotUsername: "duelclub_bot"}, logger)
	info, err := svc.CreateVictoryCard(ctx, userID, "", "chess", decimal.RequireFromString("2.4"), false)
	if err != nil {
		t.Fatalf("CreateVictoryCard failed: %v", err)
	}

	expiredInfo, err := svc.CreateVictoryCard(ctx, userID, "", "bura", decimal.Zero, true)
	if err != nil {
		t.Fatalf("CreateVictoryCard expired failed: %v", err)
	}

	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanCancel()
		_, _ = pool.Exec(cleanCtx, "DELETE FROM victory_share_cards WHERE user_id = $1", userID)
		_, _ = pool.Exec(cleanCtx, "DELETE FROM users WHERE id = $1", userID)
	})

	if !strings.HasPrefix(info.ShareCardURL, "https://api.duelclub.io/api/v1/share/victory/") || !strings.HasSuffix(info.ShareCardURL, ".png") {
		t.Fatalf("unexpected share_card_url: %q", info.ShareCardURL)
	}
	wantBotLink := "https://t.me/duelclub_bot?startapp=ref_" + code
	if info.ShareBotLink != wantBotLink {
		t.Fatalf("expected share_bot_link %q, got %q", wantBotLink, info.ShareBotLink)
	}

	mux := http.NewServeMux()
	NewHandler(svc, logger).RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/share/victory/"+info.Token+".png", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("expected Content-Type image/png, got %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=86400" {
		t.Fatalf("expected Cache-Control public, max-age=86400, got %q", cc)
	}
	img, err := png.Decode(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("decode response png failed: %v", err)
	}
	if img.Bounds().Dx() != 1080 || img.Bounds().Dy() != 1920 {
		t.Fatalf("expected 1080x1920 PNG, got %dx%d", img.Bounds().Dx(), img.Bounds().Dy())
	}

	if _, err := pool.Exec(ctx, "UPDATE victory_share_cards SET created_at = NOW() - INTERVAL '8 days' WHERE token = $1", expiredInfo.Token); err != nil {
		t.Fatalf("age expired card: %v", err)
	}
	reqExp := httptest.NewRequest(http.MethodGet, "/api/v1/share/victory/"+expiredInfo.Token+".png", nil)
	recExp := httptest.NewRecorder()
	mux.ServeHTTP(recExp, reqExp)
	if recExp.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for expired card, got %d", recExp.Code)
	}
	deleted, err := svc.CleanupExpired(ctx)
	if err != nil || deleted < 1 {
		t.Fatalf("expected CleanupExpired to delete >= 1 row, got deleted=%d err=%v", deleted, err)
	}
}
