package tgbot

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func TestParseStartCommandAndLaunchURL(t *testing.T) {
	payload, ok := parseStartCommand("/start", "duel_club_bot")
	if !ok || payload != "" {
		t.Fatalf("expected plain /start match, got ok=%v payload=%q", ok, payload)
	}

	payload, ok = parseStartCommand("/start@duel_club_bot ref_42", "duel_club_bot")
	if !ok || payload != "ref_42" {
		t.Fatalf("expected ref_42 payload, got ok=%v payload=%q", ok, payload)
	}

	if _, ok := parseStartCommand("/start@other_bot ref_42", "duel_club_bot"); ok {
		t.Fatalf("expected mismatched bot username ignored")
	}

	if _, ok := parseStartCommand("/help", "duel_club_bot"); ok {
		t.Fatalf("expected non-start command ignored")
	}

	if got := buildLaunchURL("https://duel-club.pages.dev/", "ref_42"); got != "https://duel-club.pages.dev?startapp=ref_42" {
		t.Fatalf("unexpected launch URL: %q", got)
	}
	if got := buildLaunchURL("https://duel-club.pages.dev/", ""); got != "https://duel-club.pages.dev" {
		t.Fatalf("unexpected plain launch URL: %q", got)
	}
}

func TestWebhookSecurityAndStartReply(t *testing.T) {
	var sent sendMessagePayload
	var webhookSet setWebhookPayload

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewHandler(Config{
		BotToken:    "123456:test-token",
		BotUsername: "duel_club_bot",
		TMAURL:      "https://duel-club.pages.dev/",
		PublicURL:   "https://royal-arena-noho.onrender.com/",
		APIBaseURL:  "https://mock-telegram.local",
	}, logger)
	h.httpClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch {
			case strings.HasSuffix(req.URL.Path, "/sendMessage"):
				_ = json.NewDecoder(req.Body).Decode(&sent)
			case strings.HasSuffix(req.URL.Path, "/setWebhook"):
				_ = json.NewDecoder(req.Body).Decode(&webhookSet)
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
			}, nil
		}),
	}

	if err := h.RegisterWebhook(context.Background()); err != nil {
		t.Fatalf("RegisterWebhook failed: %v", err)
	}
	if webhookSet.URL != "https://royal-arena-noho.onrender.com/api/v1/telegram/webhook" || webhookSet.SecretToken == "" {
		t.Fatalf("unexpected webhook registration payload: %+v", webhookSet)
	}

	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	badReq := httptest.NewRequest(http.MethodPost, webhookPath, bytes.NewBufferString(`{"message":{"chat":{"id":99,"type":"private"},"text":"/start"}}`))
	badRec := httptest.NewRecorder()
	mux.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without secret token, got %d", badRec.Code)
	}

	okReq := httptest.NewRequest(http.MethodPost, webhookPath, bytes.NewBufferString(`{"message":{"chat":{"id":99,"type":"private"},"text":"/start join_ABCD12"}}`))
	okReq.Header.Set(secretHeader, h.secret)
	okRec := httptest.NewRecorder()
	mux.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid webhook, got %d", okRec.Code)
	}
	if sent.ChatID != 99 {
		t.Fatalf("expected chat_id 99, got %d", sent.ChatID)
	}
	if !strings.Contains(sent.Text, "Duel Club") {
		t.Fatalf("expected Duel Club welcome message, got %q", sent.Text)
	}
	if got := sent.ReplyMarkup.InlineKeyboard[0][0].WebApp.URL; got != "https://duel-club.pages.dev?startapp=join_ABCD12" {
		t.Fatalf("unexpected web_app button URL: %q", got)
	}
}
