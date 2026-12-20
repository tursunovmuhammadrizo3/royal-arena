package tgbot

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	webhookPath      = "/api/v1/telegram/webhook"
	secretHeader     = "X-Telegram-Bot-Api-Secret-Token"
	maxWebhookBytes  = 64 << 10
	defaultAPIBase   = "https://api.telegram.org"
	defaultCallLimit = 10 * time.Second
)

var startPayloadPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type Config struct {
	BotToken    string
	BotUsername string
	TMAURL      string
	PublicURL   string
	APIBaseURL  string
}

type Handler struct {
	cfg        Config
	secret     string
	httpClient *http.Client
	logger     *slog.Logger
}

type telegramUpdate struct {
	Message *telegramMessage `json:"message"`
}

type telegramMessage struct {
	Chat telegramChat `json:"chat"`
	Text string       `json:"text"`
}

type telegramChat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

type sendMessagePayload struct {
	ChatID      int64       `json:"chat_id"`
	Text        string      `json:"text"`
	ReplyMarkup replyMarkup `json:"reply_markup"`
}

type replyMarkup struct {
	InlineKeyboard [][]inlineButton `json:"inline_keyboard"`
}

type inlineButton struct {
	Text   string     `json:"text"`
	WebApp webAppInfo `json:"web_app"`
}

type webAppInfo struct {
	URL string `json:"url"`
}

type setWebhookPayload struct {
	URL            string   `json:"url"`
	SecretToken    string   `json:"secret_token"`
	AllowedUpdates []string `json:"allowed_updates"`
}

type telegramAPIResponse struct {
	OK          bool   `json:"ok"`
	Description string `json:"description"`
}

func NewHandler(cfg Config, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	cfg.BotToken = strings.TrimSpace(cfg.BotToken)
	cfg.BotUsername = strings.TrimPrefix(strings.TrimSpace(cfg.BotUsername), "@")
	cfg.TMAURL = strings.TrimRight(strings.TrimSpace(cfg.TMAURL), "/")
	cfg.PublicURL = strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")
	if strings.TrimSpace(cfg.APIBaseURL) == "" {
		cfg.APIBaseURL = defaultAPIBase
	} else {
		cfg.APIBaseURL = strings.TrimRight(strings.TrimSpace(cfg.APIBaseURL), "/")
	}
	return &Handler{
		cfg:        cfg,
		secret:     deriveWebhookSecret(cfg.BotToken),
		httpClient: &http.Client{Timeout: defaultCallLimit},
		logger:     logger,
	}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	if h.cfg.BotToken == "" || h.cfg.TMAURL == "" {
		return
	}
	mux.HandleFunc("POST "+webhookPath, h.handleWebhook)
}

func (h *Handler) RegisterWebhook(ctx context.Context) error {
	if h.cfg.BotToken == "" || h.cfg.PublicURL == "" || h.cfg.TMAURL == "" {
		return nil
	}
	payload := setWebhookPayload{
		URL:            h.cfg.PublicURL + webhookPath,
		SecretToken:    h.secret,
		AllowedUpdates: []string{"message"},
	}
	if err := h.postTelegramAPI(ctx, "setWebhook", payload); err != nil {
		return fmt.Errorf("set telegram webhook: %w", err)
	}
	h.logger.Info("telegram_webhook_registered", "url", payload.URL)
	return nil
}

func (h *Handler) handleWebhook(w http.ResponseWriter, r *http.Request) {
	provided := strings.TrimSpace(r.Header.Get(secretHeader))
	if h.secret == "" || !hmac.Equal([]byte(provided), []byte(h.secret)) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxWebhookBytes)
	var update telegramUpdate
	if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	if update.Message != nil && update.Message.Chat.Type == "private" && update.Message.Chat.ID != 0 {
		if payload, ok := parseStartCommand(update.Message.Text, h.cfg.BotUsername); ok {
			sendCtx, cancel := context.WithTimeout(r.Context(), defaultCallLimit)
			err := h.sendWelcomeMessage(sendCtx, update.Message.Chat.ID, payload)
			cancel()
			if err != nil {
				h.logger.Error("telegram_start_reply_failed", "chat_id", update.Message.Chat.ID, "error", err)
			}
		}
	}

	w.WriteHeader(http.StatusOK)
}

func (h *Handler) sendWelcomeMessage(ctx context.Context, chatID int64, startPayload string) error {
	launchURL := buildLaunchURL(h.cfg.TMAURL, startPayload)
	msg := sendMessagePayload{
		ChatID: chatID,
		Text:   "Duel Club’ga xush kelibsiz!\n\nShashka, Shaxmat, Bura va 5/9-Max Poker o‘yinlarida real raqiblar bilan TON’ga bellashing.",
		ReplyMarkup: replyMarkup{
			InlineKeyboard: [][]inlineButton{
				{
					{
						Text:   "O‘yinni boshlash",
						WebApp: webAppInfo{URL: launchURL},
					},
				},
			},
		},
	}
	return h.postTelegramAPI(ctx, "sendMessage", msg)
}

func (h *Handler) postTelegramAPI(ctx context.Context, method string, body any) error {
	encoded, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("encode %s payload: %w", method, err)
	}
	endpoint := fmt.Sprintf("%s/bot%s/%s", h.cfg.APIBaseURL, h.cfg.BotToken, method)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return fmt.Errorf("build %s request: %w", method, err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := h.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("call %s: %w", method, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	if err != nil {
		return fmt.Errorf("read %s response: %w", method, err)
	}
	var apiResp telegramAPIResponse
	if err := json.Unmarshal(raw, &apiResp); err != nil {
		return fmt.Errorf("decode %s response (status %d): %w", method, resp.StatusCode, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !apiResp.OK {
		return fmt.Errorf("telegram %s failed (status %d): %s", method, resp.StatusCode, apiResp.Description)
	}
	return nil
}

func parseStartCommand(rawText string, botUsername string) (string, bool) {
	fields := strings.Fields(strings.TrimSpace(rawText))
	if len(fields) == 0 {
		return "", false
	}
	cmd := strings.ToLower(fields[0])
	if atIdx := strings.IndexByte(cmd, '@'); atIdx != -1 {
		target := cmd[atIdx+1:]
		if botUsername != "" && !strings.EqualFold(target, botUsername) {
			return "", false
		}
		cmd = cmd[:atIdx]
	}
	if cmd != "/start" {
		return "", false
	}
	if len(fields) < 2 {
		return "", true
	}
	payload := strings.TrimSpace(fields[1])
	if !startPayloadPattern.MatchString(payload) {
		return "", true
	}
	return payload, true
}

func buildLaunchURL(baseURL string, startPayload string) string {
	cleanBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if startPayload == "" {
		return cleanBase
	}
	query := url.Values{}
	query.Set("startapp", startPayload)
	return cleanBase + "?" + query.Encode()
}

func deriveWebhookSecret(botToken string) string {
	if botToken == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(botToken))
	mac.Write([]byte("tg-webhook-secret"))
	return hex.EncodeToString(mac.Sum(nil))
}
