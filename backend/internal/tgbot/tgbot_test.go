package tgbot

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func TestParseStartCommandAndURLs(t *testing.T) {
	payload, ok := parseStartCommand("/start", "duelclub_bot")
	if !ok || payload != "" {
		t.Fatalf("expected plain /start match, got ok=%v payload=%q", ok, payload)
	}

	payload, ok = parseStartCommand("/start@duelclub_bot ref_42", "duelclub_bot")
	if !ok || payload != "ref_42" {
		t.Fatalf("expected ref_42 payload, got ok=%v payload=%q", ok, payload)
	}

	if _, ok := parseStartCommand("/start@other_bot ref_42", "duelclub_bot"); ok {
		t.Fatalf("expected mismatched bot username ignored")
	}

	if _, ok := parseStartCommand("/help", "duelclub_bot"); ok {
		t.Fatalf("expected non-start command ignored")
	}

	if got := buildLaunchURL("https://duel-club.pages.dev/", "ref_42"); got != "https://duel-club.pages.dev?startapp=ref_42" {
		t.Fatalf("unexpected launch URL: %q", got)
	}
	if got := buildLaunchURL("https://duel-club.pages.dev/", ""); got != "https://duel-club.pages.dev" {
		t.Fatalf("unexpected plain launch URL: %q", got)
	}

	share := buildInviteShareURL("duelclub_bot", "https://duel-club.pages.dev")
	if !strings.HasPrefix(share, "https://t.me/share/url?") || !strings.Contains(share, "duelclub_bot") {
		t.Fatalf("unexpected invite share URL: %q", share)
	}
}

func TestWebhookSecurityAndStartPhotoReply(t *testing.T) {
	if len(startBannerJPEG) == 0 {
		t.Fatalf("expected embedded start banner image")
	}

	var (
		webhookSet   setWebhookPayload
		photoFields  = make(map[string]string)
		photoLen     int
		calledMethod string
	)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewHandler(Config{
		BotToken:    "123456:test-token",
		BotUsername: "duelclub_bot",
		TMAURL:      "https://duel-club.pages.dev/",
		PublicURL:   "https://royal-arena-noho.onrender.com/",
		APIBaseURL:  "https://mock-telegram.local",
	}, logger)
	h.httpClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch {
			case strings.HasSuffix(req.URL.Path, "/setWebhook"):
				_ = json.NewDecoder(req.Body).Decode(&webhookSet)
			case strings.HasSuffix(req.URL.Path, "/sendPhoto"):
				calledMethod = "sendPhoto"
				_, params, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
				if err != nil {
					t.Fatalf("parse content-type: %v", err)
				}
				mr := multipart.NewReader(req.Body, params["boundary"])
				for {
					part, err := mr.NextPart()
					if err == io.EOF {
						break
					}
					if err != nil {
						t.Fatalf("read multipart part: %v", err)
					}
					data, _ := io.ReadAll(part)
					if part.FormName() == "photo" {
						photoLen = len(data)
					} else {
						photoFields[part.FormName()] = string(data)
					}
				}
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
	if calledMethod != "sendPhoto" || photoLen != len(startBannerJPEG) {
		t.Fatalf("expected sendPhoto with embedded banner (%d bytes), got method=%s len=%d", len(startBannerJPEG), calledMethod, photoLen)
	}
	if photoFields["chat_id"] != "99" || photoFields["parse_mode"] != "HTML" {
		t.Fatalf("unexpected sendPhoto fields: %+v", photoFields)
	}
	if !strings.Contains(photoFields["caption"], "Добро пожаловать в DUEL CLUB!") {
		t.Fatalf("unexpected caption: %q", photoFields["caption"])
	}

	var markup replyMarkup
	if err := json.Unmarshal([]byte(photoFields["reply_markup"]), &markup); err != nil {
		t.Fatalf("decode reply_markup: %v", err)
	}
	if len(markup.InlineKeyboard) != 2 {
		t.Fatalf("expected 2 inline button rows, got %d", len(markup.InlineKeyboard))
	}
	openBtn := markup.InlineKeyboard[0][0]
	if openBtn.Text != "🎮 Открыть Duel Club" || openBtn.WebApp == nil || openBtn.WebApp.URL != "https://duel-club.pages.dev?startapp=join_ABCD12" {
		t.Fatalf("unexpected open button: %+v", openBtn)
	}
	inviteBtn := markup.InlineKeyboard[1][0]
	if inviteBtn.Text != "👥 Пригласить друзей" || !strings.HasPrefix(inviteBtn.URL, "https://t.me/share/url?") {
		t.Fatalf("unexpected invite button: %+v", inviteBtn)
	}
}

func TestInlineQueryHandling(t *testing.T) {
	var captured answerInlineQueryPayload
	var calledMethod string

	h := NewHandler(Config{
		BotToken:    "123456:TEST_TOKEN",
		BotUsername: "duelclub_bot",
		TMAURL:      "https://duel-club.pages.dev",
		PublicURL:   "https://royal-arena-noho.onrender.com",
	}, nil)
	h.SetRefResolver(func(_ context.Context, tgUserID int64) string {
		if tgUserID == 777 {
			return "K7X9M2PQ"
		}
		return ""
	})
	h.httpClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			parts := strings.Split(strings.Trim(req.URL.Path, "/"), "/")
			calledMethod = parts[len(parts)-1]
			bodyBytes, _ := io.ReadAll(req.Body)
			_ = json.Unmarshal(bodyBytes, &captured)
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
			}, nil
		}),
	}

	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	emptyReq := httptest.NewRequest(http.MethodPost, webhookPath, bytes.NewBufferString(`{"inline_query":{"id":"iq_1","from":{"id":777,"first_name":"Ali"},"query":""}}`))
	emptyReq.Header.Set(secretHeader, h.secret)
	emptyRec := httptest.NewRecorder()
	mux.ServeHTTP(emptyRec, emptyReq)
	if emptyRec.Code != http.StatusOK || calledMethod != "answerInlineQuery" {
		t.Fatalf("expected 200 and answerInlineQuery, got code=%d method=%s", emptyRec.Code, calledMethod)
	}
	if len(captured.Results) != 5 || !captured.IsPersonal || captured.CacheTime != 10 {
		t.Fatalf("unexpected inline results metadata: count=%d personal=%v cache=%d", len(captured.Results), captured.IsPersonal, captured.CacheTime)
	}
	if captured.Results[0].ReplyMarkup.InlineKeyboard[0][0].URL != "https://t.me/duelclub_bot?startapp=invite_chess_rK7X9M2PQ" {
		t.Fatalf("unexpected chess url: %s", captured.Results[0].ReplyMarkup.InlineKeyboard[0][0].URL)
	}
	if captured.Results[4].ReplyMarkup.InlineKeyboard[0][0].URL != "https://t.me/duelclub_bot?startapp=ref_K7X9M2PQ" {
		t.Fatalf("unexpected club url: %s", captured.Results[4].ReplyMarkup.InlineKeyboard[0][0].URL)
	}

	filteredReq := httptest.NewRequest(http.MethodPost, webhookPath, bytes.NewBufferString(`{"inline_query":{"id":"iq_2","from":{"id":888,"first_name":"Vali"},"query":"шахматы 2"}}`))
	filteredReq.Header.Set(secretHeader, h.secret)
	filteredRec := httptest.NewRecorder()
	mux.ServeHTTP(filteredRec, filteredReq)
	if filteredRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for filtered inline query, got %d", filteredRec.Code)
	}
	if captured.Results[0].ID != "duel_chess" {
		t.Fatalf("expected chess first for filtered query, got %s", captured.Results[0].ID)
	}
	if captured.Results[0].ReplyMarkup.InlineKeyboard[0][0].URL != "https://t.me/duelclub_bot?startapp=invite_chess_s2_r888" {
		t.Fatalf("unexpected filtered chess url: %s", captured.Results[0].ReplyMarkup.InlineKeyboard[0][0].URL)
	}
	if !strings.Contains(captured.Results[0].InputMessageContent.MessageText, "2 TON") {
		t.Fatalf("expected stake in message text, got %q", captured.Results[0].InputMessageContent.MessageText)
	}
}

func TestParseInlineQueryEnforcesMinStake(t *testing.T) {
	game, stake := parseInlineQuery("chess 0.05")
	if game != "chess" || stake != "" {
		t.Fatalf("expected dust stake 0.05 rejected, got game=%q stake=%q", game, stake)
	}
	game, stake = parseInlineQuery("bura 0.1")
	if game != "bura" || stake != "0.1" {
		t.Fatalf("expected 0.1 accepted, got game=%q stake=%q", game, stake)
	}
	game, stake = parseInlineQuery("poker 2,5")
	if game != "poker" || stake != "2.5" {
		t.Fatalf("expected 2.5 accepted, got game=%q stake=%q", game, stake)
	}
}
