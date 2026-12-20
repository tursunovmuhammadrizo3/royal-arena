package tgbot

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

//go:embed start-banner.jpg
var startBannerJPEG []byte

const (
	webhookPath      = "/api/v1/telegram/webhook"
	secretHeader     = "X-Telegram-Bot-Api-Secret-Token"
	maxWebhookBytes  = 64 << 10
	defaultAPIBase   = "https://api.telegram.org"
	defaultCallLimit = 10 * time.Second
	welcomeCaption   = "<b>Добро пожаловать в DUEL CLUB!</b>\n\nГотовы к живым поединкам против реальных соперников? Здесь всё решают мастерство, расчёт и хладнокровие.\n\n<b>Что ждёт внутри:</b>\n• <b>Покер</b> — живые кэш-столы 5-Max и 9-Max\n• <b>Бура, Шахматы и Шашки</b> — быстрые дуэли 1 на 1\n• <b>Турниры</b> — еженедельные соревнования с призовым фондом\n• <b>Кошелёк TON</b> — быстрое пополнение и вывод средств\n• <b>Бонусы</b> — награды за друзей и еженедельный Cashback\n\n<i>Нажмите кнопку ниже, чтобы открыть приложение и начать игру.</i>"
	inviteShareText  = "DUEL CLUB — покер 5/9-Max, бура, шахматы и шашки на TON!"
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

type replyMarkup struct {
	InlineKeyboard [][]inlineButton `json:"inline_keyboard"`
}

type inlineButton struct {
	Text   string      `json:"text"`
	WebApp *webAppInfo `json:"web_app,omitempty"`
	URL    string      `json:"url,omitempty"`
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
	if err := h.postTelegramJSON(ctx, "setWebhook", payload); err != nil {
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
			err := h.sendWelcomePhoto(sendCtx, update.Message.Chat.ID, payload)
			cancel()
			if err != nil {
				h.logger.Error("telegram_start_reply_failed", "chat_id", update.Message.Chat.ID, "error", err)
			}
		}
	}

	w.WriteHeader(http.StatusOK)
}

func (h *Handler) sendWelcomePhoto(ctx context.Context, chatID int64, startPayload string) error {
	launchURL := buildLaunchURL(h.cfg.TMAURL, startPayload)
	inviteURL := buildInviteShareURL(h.cfg.BotUsername, h.cfg.TMAURL)
	markup := replyMarkup{
		InlineKeyboard: [][]inlineButton{
			{
				{
					Text:   "🎮 Открыть Duel Club",
					WebApp: &webAppInfo{URL: launchURL},
				},
			},
			{
				{
					Text: "👥 Пригласить друзей",
					URL:  inviteURL,
				},
			},
		},
	}
	markupBytes, err := json.Marshal(markup)
	if err != nil {
		return fmt.Errorf("encode reply_markup: %w", err)
	}

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	if err := writer.WriteField("chat_id", strconv.FormatInt(chatID, 10)); err != nil {
		return fmt.Errorf("write chat_id field: %w", err)
	}
	if err := writer.WriteField("caption", welcomeCaption); err != nil {
		return fmt.Errorf("write caption field: %w", err)
	}
	if err := writer.WriteField("parse_mode", "HTML"); err != nil {
		return fmt.Errorf("write parse_mode field: %w", err)
	}
	if err := writer.WriteField("reply_markup", string(markupBytes)); err != nil {
		return fmt.Errorf("write reply_markup field: %w", err)
	}
	photoPart, err := writer.CreateFormFile("photo", "start-banner.jpg")
	if err != nil {
		return fmt.Errorf("create photo field: %w", err)
	}
	if _, err := photoPart.Write(startBannerJPEG); err != nil {
		return fmt.Errorf("write photo bytes: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("close multipart writer: %w", err)
	}

	return h.postTelegramRaw(ctx, "sendPhoto", writer.FormDataContentType(), buf.Bytes())
}

func (h *Handler) postTelegramJSON(ctx context.Context, method string, body any) error {
	encoded, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("encode %s payload: %w", method, err)
	}
	return h.postTelegramRaw(ctx, method, "application/json", encoded)
}

func (h *Handler) postTelegramRaw(ctx context.Context, method string, contentType string, payload []byte) error {
	endpoint := fmt.Sprintf("%s/bot%s/%s", h.cfg.APIBaseURL, h.cfg.BotToken, method)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("build %s request: %w", method, err)
	}
	req.Header.Set("Content-Type", contentType)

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

func buildInviteShareURL(botUsername string, tmaURL string) string {
	target := strings.TrimRight(strings.TrimSpace(tmaURL), "/")
	if cleanBot := strings.TrimPrefix(strings.TrimSpace(botUsername), "@"); cleanBot != "" {
		target = "https://t.me/" + cleanBot
	}
	query := url.Values{}
	query.Set("url", target)
	query.Set("text", inviteShareText)
	return "https://t.me/share/url?" + query.Encode()
}

func deriveWebhookSecret(botToken string) string {
	if botToken == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(botToken))
	mac.Write([]byte("tg-webhook-secret"))
	return hex.EncodeToString(mac.Sum(nil))
}
