package engine

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/config"
)

func TestFreeGameHelpersAndErrorMapping(t *testing.T) {
	if !isAllowedFreeGameCode("chess") || !isAllowedFreeGameCode("checkers") || !isAllowedFreeGameCode("bura") {
		t.Fatalf("expected chess, checkers, and bura allowed as free games")
	}
	if isAllowedFreeGameCode("poker") || isAllowedFreeGameCode("") {
		t.Fatalf("expected poker and empty disallowed as 1v1 free games")
	}

	stake, err := parseRequestStake("", true)
	if err != nil || !stake.IsZero() {
		t.Fatalf("expected zero stake for free game without stake_amount, got %s err=%v", stake, err)
	}
	if _, err := parseRequestStake("", false); err == nil {
		t.Fatalf("expected error for paid game missing stake_amount")
	}
	parsed, err := parseRequestStake("0.5", false)
	if err != nil || !parsed.Equal(decimal.RequireFromString("0.5")) {
		t.Fatalf("expected 0.5 for paid game, got %s err=%v", parsed, err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewHandler(NewMatchManager(nil, nil, Config{AppEnv: config.EnvDev}, logger), logger)

	rec := httptest.NewRecorder()
	h.handleError(rec, "test_limit", ErrFreeGamesLimitReached)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected HTTP 403 for ErrFreeGamesLimitReached, got %d", rec.Code)
	}
	var body errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if body.Code != "FREE_GAMES_LIMIT_REACHED" {
		t.Fatalf("expected code FREE_GAMES_LIMIT_REACHED, got %q", body.Code)
	}

	mux := http.NewServeMux()
	h.RegisterRoutes(mux, func(next http.Handler) http.Handler { return next })

	reqUnknown := httptest.NewRequest(http.MethodPost, "/api/v1/matches/foo/bar", nil)
	recUnknown := httptest.NewRecorder()
	mux.ServeHTTP(recUnknown, reqUnknown)
	if recUnknown.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown subroute, got %d", recUnknown.Code)
	}

	reqRematch := httptest.NewRequest(http.MethodPost, "/api/v1/matches/42/rematch", nil)
	recRematch := httptest.NewRecorder()
	mux.ServeHTTP(recRematch, reqRematch)
	if recRematch.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 from rematch route without auth context, got %d", recRematch.Code)
	}

	reqJoin := httptest.NewRequest(http.MethodPost, "/api/v1/matches/join-code/ABCD1234", nil)
	recJoin := httptest.NewRecorder()
	mux.ServeHTTP(recJoin, reqJoin)
	if recJoin.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 from join-code route without auth context, got %d", recJoin.Code)
	}
}
