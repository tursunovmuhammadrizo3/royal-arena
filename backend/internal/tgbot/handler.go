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

	"github.com/shopspring/decimal"
)

//go:embed start-banner.jpg
var startBannerJPEG []byte

const (
	webhookPath        = "/api/v1/telegram/webhook"
	secretHeader       = "X-Telegram-Bot-Api-Secret-Token"
	maxWebhookBytes    = 64 << 10
	defaultAPIBase     = "https://api.telegram.org"
	defaultBotUsername = "duelclub_bot"
	defaultCallLimit   = 10 * time.Second
	welcomeCaption     = "<b>Добро пожаловать в DUEL CLUB!</b>\n\nГотовы к живым поединкам против реальных соперников? Здесь всё решают мастерство, расчёт и хладнокровие.\n\n<b>Что ждёт внутри:</b>\n• <b>Покер</b> — живые кэш-столы 5-Max и 9-Max\n• <b>Бура, Шахматы и Шашки</b> — быстрые дуэли 1 на 1\n• <b>Турниры</b> — еженедельные соревнования с призовым фондом\n• <b>Кошелёк TON</b> — быстрое пополнение и вывод средств\n• <b>Бонусы</b> — награды за друзей и еженедельный Cashback\n\n<i>Нажмите кнопку ниже, чтобы открыть приложение и начать игру.</i>"
	inviteShareText    = "DUEL CLUB — покер 5/9-Max, бура, шахматы и шашки на TON!"
)

var startPayloadPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type Config struct {
	BotToken    string
	BotUsername string
	TMAURL      string
	PublicURL   string
	APIBaseURL  string
}

type RefResolver func(ctx context.Context, tgUserID int64) string

type Handler struct {
	cfg         Config
	secret      string
	httpClient  *http.Client
	logger      *slog.Logger
	refResolver RefResolver
}

type telegramUpdate struct {
	Message     *telegramMessage     `json:"message"`
	InlineQuery *telegramInlineQuery `json:"inline_query"`
}

type telegramInlineQuery struct {
	ID    string       `json:"id"`
	From  telegramUser `json:"from"`
	Query string       `json:"query"`
}

type telegramUser struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
}

type answerInlineQueryPayload struct {
	InlineQueryID string                    `json:"inline_query_id"`
	Results       []inlineQueryResultArticle `json:"results"`
	CacheTime     int                       `json:"cache_time"`
	IsPersonal    bool                      `json:"is_personal"`
}

type inlineQueryResultArticle struct {
	Type                string                `json:"type"`
	ID                  string                `json:"id"`
	Title               string                `json:"title"`
	Description         string                `json:"description,omitempty"`
	InputMessageContent inputTextMessage      `json:"input_message_content"`
	ReplyMarkup         *replyMarkup          `json:"reply_markup,omitempty"`
}

type inputTextMessage struct {
	MessageText string `json:"message_text"`
	ParseMode   string `json:"parse_mode"`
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
	if cfg.BotUsername == "" {
		cfg.BotUsername = defaultBotUsername
	}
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

func (h *Handler) SetRefResolver(resolver RefResolver) {
	h.refResolver = resolver
}

func (h *Handler) SendMessage(ctx context.Context, chatID int64, text string) error {
	if h == nil || h.cfg.BotToken == "" || chatID == 0 {
		return nil
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	return h.postTelegramJSON(ctx, "sendMessage", map[string]any{
		"chat_id": chatID,
		"text":    trimmed,
	})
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
		AllowedUpdates: []string{"message", "callback_query", "inline_query", "chosen_inline_result"},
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

	if update.InlineQuery != nil && update.InlineQuery.ID != "" {
		iqCtx, cancel := context.WithTimeout(r.Context(), defaultCallLimit)
		err := h.handleInlineQuery(iqCtx, *update.InlineQuery)
		cancel()
		if err != nil {
			h.logger.Error("telegram_inline_query_failed", "inline_query_id", update.InlineQuery.ID, "error", err)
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

func (h *Handler) handleInlineQuery(ctx context.Context, iq telegramInlineQuery) error {
	ref := ""
	if h.refResolver != nil && iq.From.ID > 0 {
		ref = strings.TrimSpace(h.refResolver(ctx, iq.From.ID))
	}
	if ref == "" && iq.From.ID > 0 {
		ref = strconv.FormatInt(iq.From.ID, 10)
	}

	results := h.buildInlineArticles(iq.Query, ref)
	payload := answerInlineQueryPayload{
		InlineQueryID: iq.ID,
		Results:       results,
		CacheTime:     10,
		IsPersonal:    true,
	}
	return h.postTelegramJSON(ctx, "answerInlineQuery", payload)
}

func parseInlineQuery(raw string) (gameFilter string, stakeText string) {
	tokens := strings.Fields(strings.ToLower(strings.TrimSpace(raw)))
	for _, tok := range tokens {
		clean := strings.Trim(tok, ",.!?;:")
		switch {
		case strings.Contains(clean, "шахмат") || strings.Contains(clean, "shaxmat") || strings.Contains(clean, "chess"):
			gameFilter = "chess"
		case strings.Contains(clean, "бур") || strings.Contains(clean, "bura"):
			gameFilter = "bura"
		case strings.Contains(clean, "шашк") || strings.Contains(clean, "shashk") || strings.Contains(clean, "checker"):
			gameFilter = "checkers"
		case strings.Contains(clean, "покер") || strings.Contains(clean, "poker"):
			gameFilter = "poker"
		default:
			normalizedNum := strings.ReplaceAll(clean, ",", ".")
			minStake := decimal.RequireFromString("0.1")
			maxStake := decimal.RequireFromString("10000")
			if val, err := decimal.NewFromString(normalizedNum); err == nil && val.GreaterThanOrEqual(minStake) && val.LessThanOrEqual(maxStake) {
				stakeText = val.String()
			}
		}
	}
	return gameFilter, stakeText
}

func buildInlineStartAppURL(botUsername string, startParam string) string {
	return fmt.Sprintf("https://t.me/%s?startapp=%s", botUsername, url.QueryEscape(startParam))
}

func encodeInlineInviteParam(game string, stakeText string, ref string) string {
	parts := []string{"invite", game}
	if stakeText != "" {
		safeStake := strings.ReplaceAll(stakeText, ".", "p")
		parts = append(parts, "s"+safeStake)
	}
	if ref != "" {
		parts = append(parts, "r"+ref)
	}
	return strings.Join(parts, "_")
}

func (h *Handler) buildInlineArticles(rawQuery string, ref string) []inlineQueryResultArticle {
	gameFilter, stakeText := parseInlineQuery(rawQuery)
	stakeSuffix := ""
	if stakeText != "" {
		stakeSuffix = fmt.Sprintf("\n\n💎 Ставка: <b>%s TON</b>", stakeText)
	}

	refParam := "ref_" + ref
	if ref == "" {
		refParam = "club"
	}

	type cardSpec struct {
		key         string
		id          string
		title       string
		description string
		message     string
		buttonText  string
		startParam  string
	}

	allCards := []cardSpec{
		{
			key:         "chess",
			id:          "duel_chess",
			title:       "♟ Вызов в Шахматы (1 на 1)",
			description: "Блиц 3 / 5 / 10 мин против реальных соперников",
			message:     "♟ <b>Вызов на дуэль в Шахматы!</b>\n\nКто сильнее в блице 3 / 5 / 10 мин? Принимай вызов в <b>Duel Club</b>." + stakeSuffix,
			buttonText:  "⚔️ Принять вызов",
			startParam:  encodeInlineInviteParam("chess", stakeText, ref),
		},
		{
			key:         "bura",
			id:          "duel_bura",
			title:       "🃏 Вызов в Буру (1 на 1)",
			description: "Классическая карточная дуэль на TON",
			message:     "🃏 <b>Вызов на партию в Буру!</b>\n\nПроверим мастерство и расчёт за столом <b>Duel Club</b>." + stakeSuffix,
			buttonText:  "🃏 Играть в Буру",
			startParam:  encodeInlineInviteParam("bura", stakeText, ref),
		},
		{
			key:         "checkers",
			id:          "duel_checkers",
			title:       "⚫ Вызов в Шашки (1 на 1)",
			description: "Быстрая партия 1 на 1 в Duel Club",
			message:     "⚫ <b>Вызов на дуэль в Шашки!</b>\n\nГотов сыграть 1 на 1? Заходи в <b>Duel Club</b>." + stakeSuffix,
			buttonText:  "⚫ Принять вызов",
			startParam:  encodeInlineInviteParam("checkers", stakeText, ref),
		},
		{
			key:         "poker",
			id:          "duel_poker",
			title:       "♠️ Покер 5-Max / 9-Max — За стол",
			description: "Живые кэш-столы Texas Hold'em на TON",
			message:     "♠️ <b>Живые столы Покера в Duel Club!</b>\n\nКэш-столы 5-Max и 9-Max против реальных игроков." + stakeSuffix,
			buttonText:  "♠️ Сесть за стол",
			startParam:  encodeInlineInviteParam("poker", stakeText, ref),
		},
		{
			key:         "club",
			id:          "duel_club",
			title:       "🐺 Пригласить в Duel Club",
			description: "Покер, Бура, Шахматы и Шашки на TON",
			message:     "🐺 <b>Duel Club — PvP-клуб в Telegram</b>\n\nПокер, Бура, Шахматы и Шашки против реальных соперников на TON.",
			buttonText:  "🎮 Открыть Duel Club",
			startParam:  refParam,
		},
	}

	buildArticle := func(c cardSpec) inlineQueryResultArticle {
		return inlineQueryResultArticle{
			Type:        "article",
			ID:          c.id,
			Title:       c.title,
			Description: c.description,
			InputMessageContent: inputTextMessage{
				MessageText: c.message,
				ParseMode:   "HTML",
			},
			ReplyMarkup: &replyMarkup{
				InlineKeyboard: [][]inlineButton{
					{
						{
							Text: c.buttonText,
							URL:  buildInlineStartAppURL(h.cfg.BotUsername, c.startParam),
						},
					},
				},
			},
		}
	}

	results := make([]inlineQueryResultArticle, 0, len(allCards))
	if gameFilter != "" {
		for _, c := range allCards {
			if c.key == gameFilter {
				results = append(results, buildArticle(c))
			}
		}
		for _, c := range allCards {
			if c.key != gameFilter {
				results = append(results, buildArticle(c))
			}
		}
		return results
	}

	for _, c := range allCards {
		results = append(results, buildArticle(c))
	}
	return results
}
