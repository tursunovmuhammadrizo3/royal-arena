package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"pvp-platform/backend/internal/config"
	"pvp-platform/backend/internal/db"
)

func TestHealthHandlerReturns503WhenDBUnconfigured(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := healthHandler(config.Config{Env: config.EnvProd}, nil, logger)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected status 503, got %d", rec.Code)
	}

	var payload healthResponse
	if err := json.NewDecoder(rec.Body).Decode(&payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if payload.Status != "error" || payload.Env != config.EnvProd || payload.DB != db.StatusUnconfigured {
		t.Fatalf("unexpected payload: %+v", payload)
	}
}
