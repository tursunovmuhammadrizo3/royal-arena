package marketing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/wallet"
)

const (
	settingReferralPct = "referral_pct"
	settingCashbackPct = "cashback_pct"

	txTypeReferral = "referral"
	txTypeCashback = "cashback"

	directionIn     = "in"
	statusConfirmed = "confirmed"
	statusCompleted = "completed"
	matchFinished   = "finished"

	moneyScale int32 = 9
	pctScale   int32 = 2
)

var (
	defaultReferralPct = decimal.RequireFromString("2.0")
	defaultCashbackPct = decimal.RequireFromString("1.0")
	decimalHundred     = decimal.NewFromInt(100)
)

type Service struct {
	pool          *pgxpool.Pool
	walletService *wallet.Service
	logger        *slog.Logger
	botUsername   string
	now           func() time.Time
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func NewService(pool *pgxpool.Pool, walletService *wallet.Service, logger *slog.Logger) *Service {
	return &Service{
		pool:          pool,
		walletService: walletService,
		logger:        logger,
		now:           time.Now,
	}
}

func (s *Service) SetBotUsername(botUsername string) {
	s.botUsername = strings.TrimSpace(botUsername)
}

func readPctSetting(ctx context.Context, q rowQuerier, key string, fallback decimal.Decimal) (decimal.Decimal, error) {
	var raw string
	err := q.QueryRow(ctx, "SELECT value FROM system_settings WHERE key = $1", key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return fallback, nil
	}
	if err != nil {
		return decimal.Zero, fmt.Errorf("read setting %s: %w", key, err)
	}

	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback, nil
	}

	value, err := decimal.NewFromString(trimmed)
	if err != nil || value.IsNegative() || value.GreaterThan(decimalHundred) {
		return decimal.Zero, fmt.Errorf("invalid setting %s value %q", key, raw)
	}
	return value, nil
}

func calculatePercentAmount(base decimal.Decimal, pct decimal.Decimal) decimal.Decimal {
	if base.LessThanOrEqual(decimal.Zero) || pct.LessThanOrEqual(decimal.Zero) {
		return decimal.Zero
	}
	return base.Mul(pct).Shift(-2).Round(moneyScale)
}
