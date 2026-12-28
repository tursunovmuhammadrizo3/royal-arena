package share

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/db"
)

const (
	defaultBotUsername   = "duelclub_bot"
	tokenByteLength      = 16
	tokenHexLength       = 32
	defaultCleanupPeriod = 6 * time.Hour
	retentionDays        = 7
	moneyScale     int32 = 9
)

var ErrCardNotFound = errors.New("victory share card not found")

type Config struct {
	PublicAppDomain string
	BotUsername     string
}

type VictoryCard struct {
	Token      string
	UserID     int64
	Username   string
	GameCode   string
	WinAmount  decimal.Decimal
	IsFreeGame bool
	CreatedAt  time.Time
}

type ShareCardInfo struct {
	Token        string `json:"token"`
	ShareCardURL string `json:"share_card_url"`
	ShareBotLink string `json:"share_bot_link"`
}

type Service struct {
	pool   *pgxpool.Pool
	cfg    Config
	logger *slog.Logger
}

func NewService(pool *pgxpool.Pool, cfg Config, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	cfg.PublicAppDomain = normalizeDomain(cfg.PublicAppDomain)
	cfg.BotUsername = normalizeBotUsername(cfg.BotUsername)
	return &Service{
		pool:   pool,
		cfg:    cfg,
		logger: logger,
	}
}

func (s *Service) BotUsername() string {
	return s.cfg.BotUsername
}

func (s *Service) CreateVictoryCard(
	ctx context.Context,
	userID int64,
	username string,
	gameCode string,
	winAmount decimal.Decimal,
	isFreeGame bool,
) (ShareCardInfo, error) {
	if s.pool == nil || userID <= 0 {
		return ShareCardInfo{}, errors.New("invalid share card parameters")
	}

	token, err := generateToken()
	if err != nil {
		return ShareCardInfo{}, fmt.Errorf("generate share token: %w", err)
	}

	normalizedGame := strings.ToLower(strings.TrimSpace(gameCode))
	normalizedUsername := strings.TrimPrefix(strings.TrimSpace(username), "@")
	if isFreeGame || winAmount.IsNegative() {
		winAmount = decimal.Zero
	}

	var (
		dbUsername string
		publicCode string
	)
	if err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(NULLIF(username, ''), NULLIF(display_name, ''), ''), COALESCE(public_code, '')
		FROM users
		WHERE id = $1
	`, userID).Scan(&dbUsername, &publicCode); err != nil {
		return ShareCardInfo{}, fmt.Errorf("lookup share card user: %w", err)
	}
	if normalizedUsername == "" {
		normalizedUsername = dbUsername
	}
	if len(normalizedUsername) > 64 {
		normalizedUsername = normalizedUsername[:64]
	}

	if _, err := s.pool.Exec(ctx, `
		INSERT INTO victory_share_cards (token, user_id, username, game_code, win_amount, is_free_game)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, token, userID, normalizedUsername, normalizedGame, winAmount.StringFixed(moneyScale), isFreeGame); err != nil {
		return ShareCardInfo{}, fmt.Errorf("insert victory share card: %w", err)
	}

	return ShareCardInfo{
		Token:        token,
		ShareCardURL: BuildShareCardURL(s.cfg.PublicAppDomain, token),
		ShareBotLink: BuildShareBotLink(s.cfg.BotUsername, publicCode),
	}, nil
}

func (s *Service) GetCard(ctx context.Context, token string) (VictoryCard, error) {
	if !IsValidToken(token) {
		return VictoryCard{}, ErrCardNotFound
	}
	if s.pool == nil {
		return VictoryCard{}, ErrCardNotFound
	}

	var (
		card      VictoryCard
		winStr    string
		cutoffNow = time.Now().UTC().AddDate(0, 0, -retentionDays)
	)
	err := s.pool.QueryRow(ctx, `
		SELECT token, user_id, username, game_code, win_amount::text, is_free_game, created_at
		FROM victory_share_cards
		WHERE token = $1 AND created_at >= $2
	`, token, cutoffNow).Scan(
		&card.Token,
		&card.UserID,
		&card.Username,
		&card.GameCode,
		&winStr,
		&card.IsFreeGame,
		&card.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return VictoryCard{}, ErrCardNotFound
	}
	if err != nil {
		return VictoryCard{}, fmt.Errorf("query victory share card: %w", err)
	}

	winAmount, err := decimal.NewFromString(strings.TrimSpace(winStr))
	if err != nil {
		return VictoryCard{}, fmt.Errorf("parse share card win_amount: %w", err)
	}
	card.WinAmount = winAmount
	return card, nil
}

func (s *Service) MinPokerWinTON(ctx context.Context) decimal.Decimal {
	return db.GetStoryShareMinPokerWinTON(ctx, s.pool)
}

func (s *Service) CleanupExpired(ctx context.Context) (int64, error) {
	if s.pool == nil {
		return 0, nil
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays)
	tag, err := s.pool.Exec(ctx, `DELETE FROM victory_share_cards WHERE created_at < $1`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("cleanup expired victory share cards: %w", err)
	}
	return tag.RowsAffected(), nil
}

func (s *Service) StartCleanupLoop(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = defaultCleanupPeriod
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cleanCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			deleted, err := s.CleanupExpired(cleanCtx)
			cancel()
			if err != nil {
				s.logger.Error("victory_share_cleanup_failed", "error", err)
			} else if deleted > 0 {
				s.logger.Info("victory_share_cleanup_completed", "deleted", deleted)
			}
		}
	}
}

func BuildShareCardURL(publicAppDomain string, token string) string {
	domain := normalizeDomain(publicAppDomain)
	path := "/api/v1/share/victory/" + token + ".png"
	if domain == "" {
		return path
	}
	return "https://" + domain + path
}

func BuildShareBotLink(botUsername string, publicCode string) string {
	bot := normalizeBotUsername(botUsername)
	code := strings.TrimSpace(publicCode)
	if code == "" {
		return "https://t.me/" + bot
	}
	return fmt.Sprintf("https://t.me/%s?startapp=ref_%s", bot, url.QueryEscape(code))
}

func IsValidToken(token string) bool {
	if len(token) != tokenHexLength {
		return false
	}
	for i := 0; i < len(token); i++ {
		ch := token[i]
		isDigit := ch >= '0' && ch <= '9'
		isHex := ch >= 'a' && ch <= 'f'
		if !isDigit && !isHex {
			return false
		}
	}
	return true
}

func FormatWinAmountTON(amount decimal.Decimal) string {
	if amount.IsNegative() {
		amount = decimal.Zero
	}
	rounded := amount.Round(4)
	formatted := rounded.StringFixed(4)
	dotIdx := strings.IndexByte(formatted, '.')
	if dotIdx >= 0 {
		trimmed := strings.TrimRight(formatted, "0")
		decimals := len(trimmed) - dotIdx - 1
		if decimals < 2 {
			formatted = rounded.StringFixed(2)
		} else {
			formatted = trimmed
		}
	}
	return "+" + formatted + " TON"
}

func generateToken() (string, error) {
	buf := make([]byte, tokenByteLength)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func normalizeDomain(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.Contains(trimmed, "://") {
		parsed, err := url.Parse(trimmed)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(parsed.Host)
	}
	trimmed = strings.TrimRight(trimmed, "/")
	if slashIdx := strings.IndexByte(trimmed, '/'); slashIdx >= 0 {
		trimmed = trimmed[:slashIdx]
	}
	return strings.TrimSpace(trimmed)
}

func normalizeBotUsername(raw string) string {
	cleaned := strings.TrimPrefix(strings.TrimSpace(raw), "@")
	if cleaned == "" {
		return defaultBotUsername
	}
	return cleaned
}
