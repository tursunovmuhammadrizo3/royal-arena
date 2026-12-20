package db

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

type RowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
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
