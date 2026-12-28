package auth

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"pvp-platform/backend/internal/config"
)

func TestFreeGamesRemainingAndProfileRoutes(t *testing.T) {
	if got := computeFreeGamesRemaining(3, 0); got != 3 {
		t.Fatalf("expected 3, got %d", got)
	}
	if got := computeFreeGamesRemaining(3, 2); got != 1 {
		t.Fatalf("expected 1, got %d", got)
	}
	if got := computeFreeGamesRemaining(3, 5); got != 0 {
		t.Fatalf("expected 0, got %d", got)
	}
	if got := computeFreeGamesRemaining(0, 0); got != 0 {
		t.Fatalf("expected 0, got %d", got)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewService(nil, Config{AppEnv: config.EnvDev, JWTSecret: "test-secret-at-least-32-characters-long"}, logger)
	mux := http.NewServeMux()
	NewHandler(svc, logger).RegisterRoutes(mux)

	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/profile"},
		{http.MethodPost, "/api/v1/profile/onboarding-complete"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s: expected 401 without bearer token, got %d", tc.method, tc.path, rec.Code)
		}
	}
}
