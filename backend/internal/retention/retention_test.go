package retention

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNormalizePeriod(t *testing.T) {
	if got, err := normalizePeriod(""); err != nil || got != periodWeekly {
		t.Fatalf("expected empty period to default to weekly, got %q err=%v", got, err)
	}
	if got, err := normalizePeriod("WEEKLY"); err != nil || got != periodWeekly {
		t.Fatalf("expected WEEKLY normalized to weekly, got %q err=%v", got, err)
	}
	if got, err := normalizePeriod(" monthly "); err != nil || got != periodMonthly {
		t.Fatalf("expected monthly normalized, got %q err=%v", got, err)
	}
	if _, err := normalizePeriod("daily"); !errors.Is(err, ErrInvalidPeriod) {
		t.Fatalf("expected ErrInvalidPeriod for daily, got %v", err)
	}
}

func TestPeriodStartUTC(t *testing.T) {
	wednesday := time.Date(2026, time.December, 16, 14, 30, 0, 0, time.UTC)
	wantMonday := time.Date(2026, time.December, 14, 0, 0, 0, 0, time.UTC)
	if got := periodStartUTC(wednesday, periodWeekly); !got.Equal(wantMonday) {
		t.Fatalf("expected monday %s for wednesday, got %s", wantMonday, got)
	}

	sunday := time.Date(2026, time.December, 20, 23, 59, 0, 0, time.UTC)
	if got := periodStartUTC(sunday, periodWeekly); !got.Equal(wantMonday) {
		t.Fatalf("expected monday %s for sunday, got %s", wantMonday, got)
	}

	wantMonth := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	if got := periodStartUTC(wednesday, periodMonthly); !got.Equal(wantMonth) {
		t.Fatalf("expected month start %s, got %s", wantMonth, got)
	}
}

func TestDailyQuestSpecs(t *testing.T) {
	if len(dailyQuestSpecs) != 3 {
		t.Fatalf("expected 3 daily quests, got %d", len(dailyQuestSpecs))
	}
	for _, spec := range dailyQuestSpecs {
		if spec.code == "" || spec.title == "" || spec.target <= 0 || spec.reward.IsNegative() || spec.reward.IsZero() {
			t.Fatalf("invalid quest spec: %+v", spec)
		}
		if questTitleByCode(spec.code) != spec.title {
			t.Fatalf("quest title mismatch for %s", spec.code)
		}
	}
}

func TestHandlersValidationAndAuth(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewHandler(NewService(nil, nil), logger)

	reqTicker := httptest.NewRequest(http.MethodGet, "/api/v1/activity/ticker?limit=999", nil)
	recTicker := httptest.NewRecorder()
	handler.handleTicker(recTicker, reqTicker)
	if recTicker.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid ticker limit, got %d", recTicker.Code)
	}

	for _, tc := range []struct {
		name string
		fn   http.HandlerFunc
		path string
	}{
		{"leaderboard", handler.handleLeaderboard, "/api/v1/leaderboard"},
		{"quests", handler.handleListQuests, "/api/v1/quests"},
		{"claim", handler.handleClaimQuest, "/api/v1/quests/1/claim"},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		tc.fn(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: expected 401 without user context, got %d", tc.name, rec.Code)
		}
	}
}
