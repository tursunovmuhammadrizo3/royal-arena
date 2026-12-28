package db

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

const (
	MinStakeTONSettingKey               = "min_stake_ton"
	FreeDailyGamesLimitSettingKey       = "free_daily_games_limit"
	StoryShareMinPokerWinTONSettingKey  = "story_share_min_poker_win_ton"
	DefaultFreeDailyGamesLimit          = 3
)

var (
	HardMinStakeTON                 = decimal.RequireFromString("0.1")
	DefaultStoryShareMinPokerWinTON = decimal.RequireFromString("0.5")
)

type RowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func GetMinStakeTON(ctx context.Context, q RowQuerier) decimal.Decimal {
	if q == nil {
		return HardMinStakeTON
	}
	val, err := GetSettingDecimal(ctx, q, MinStakeTONSettingKey, HardMinStakeTON)
	if err != nil || val.LessThan(HardMinStakeTON) {
		return HardMinStakeTON
	}
	return val
}

func GetSettingDecimal(ctx context.Context, q RowQuerier, key string, fallback decimal.Decimal) (decimal.Decimal, error) {
	if q == nil {
		return fallback, errors.New("database querier is nil")
	}

	var raw string
	err := q.QueryRow(ctx, "SELECT value FROM system_settings WHERE key = $1", key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return fallback, nil
	}
	if err != nil {
		return fallback, fmt.Errorf("read setting %s: %w", key, err)
	}

	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback, nil
	}

	value, err := decimal.NewFromString(trimmed)
	if err != nil || value.IsNegative() {
		return fallback, fmt.Errorf("invalid setting %s value %q", key, raw)
	}

	return value, nil
}

func GetSettingInt(ctx context.Context, q RowQuerier, key string, fallback int) (int, error) {
	if q == nil {
		return fallback, errors.New("database querier is nil")
	}

	var raw string
	err := q.QueryRow(ctx, "SELECT value FROM system_settings WHERE key = $1", key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return fallback, nil
	}
	if err != nil {
		return fallback, fmt.Errorf("read setting %s: %w", key, err)
	}

	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback, nil
	}

	value, err := strconv.Atoi(trimmed)
	if err != nil || value < 0 {
		return fallback, fmt.Errorf("invalid setting %s value %q", key, raw)
	}
	return value, nil
}

func GetFreeDailyGamesLimit(ctx context.Context, q RowQuerier) int {
	if q == nil {
		return DefaultFreeDailyGamesLimit
	}
	val, err := GetSettingInt(ctx, q, FreeDailyGamesLimitSettingKey, DefaultFreeDailyGamesLimit)
	if err != nil {
		return DefaultFreeDailyGamesLimit
	}
	return val
}

func GetStoryShareMinPokerWinTON(ctx context.Context, q RowQuerier) decimal.Decimal {
	if q == nil {
		return DefaultStoryShareMinPokerWinTON
	}
	val, err := GetSettingDecimal(ctx, q, StoryShareMinPokerWinTONSettingKey, DefaultStoryShareMinPokerWinTON)
	if err != nil {
		return DefaultStoryShareMinPokerWinTON
	}
	return val
}
