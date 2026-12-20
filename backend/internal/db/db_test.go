package db

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/migrations"
)

type fakeRow struct {
	value string
	err   error
}

func (r fakeRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	target := dest[0].(*string)
	*target = r.value
	return nil
}

type fakeQuerier struct {
	row fakeRow
}

func (q fakeQuerier) QueryRow(_ context.Context, _ string, _ ...any) pgx.Row {
	return q.row
}

func TestEmbeddedMigrationsSortedAndClean(t *testing.T) {
	files, err := readMigrationFiles(migrations.FS)
	if err != nil {
		t.Fatalf("read embedded migrations: %v", err)
	}

	if len(files) < 3 {
		t.Fatalf("expected at least 3 migrations, got %v", files)
	}
	if files[0] != "001_init.sql" || files[1] != "002_poker_ring_and_retention.sql" || files[2] != "003_terms_chess_clocks_and_i18n.sql" {
		t.Fatalf("unexpected migration order: %v", files)
	}

	for _, name := range files {
		raw, err := migrations.FS.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		sql := string(raw)
		if strings.Contains(sql, "--") || strings.Contains(sql, "/*") || strings.Contains(sql, "*/") {
			t.Fatalf("migration %s contains SQL comments", name)
		}
	}
}

func TestGetSettingDecimal(t *testing.T) {
	ctx := context.Background()
	fallback := decimal.RequireFromString("2.5")

	tests := []struct {
		name      string
		querier   RowQuerier
		want      string
		wantError bool
	}{
		{
			name:    "valid decimal",
			querier: fakeQuerier{row: fakeRow{value: " 12.345678901 "}},
			want:    "12.345678901",
		},
		{
			name:    "missing row returns fallback",
			querier: fakeQuerier{row: fakeRow{err: pgx.ErrNoRows}},
			want:    "2.5",
		},
		{
			name:    "empty value returns fallback",
			querier: fakeQuerier{row: fakeRow{value: "   "}},
			want:    "2.5",
		},
		{
			name:      "negative value returns error and fallback",
			querier:   fakeQuerier{row: fakeRow{value: "-1.0"}},
			want:      "2.5",
			wantError: true,
		},
		{
			name:      "invalid decimal returns error and fallback",
			querier:   fakeQuerier{row: fakeRow{value: "abc"}},
			want:      "2.5",
			wantError: true,
		},
		{
			name:      "database error returns error and fallback",
			querier:   fakeQuerier{row: fakeRow{err: errors.New("boom")}},
			want:      "2.5",
			wantError: true,
		},
		{
			name:      "nil querier returns error and fallback",
			querier:   nil,
			want:      "2.5",
			wantError: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := GetSettingDecimal(ctx, tc.querier, "test_key", fallback)
			if tc.wantError && err == nil {
				t.Fatalf("expected error, got nil")
			}
			if !tc.wantError && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			wantDec := decimal.RequireFromString(tc.want)
			if !got.Equal(wantDec) {
				t.Fatalf("expected %s, got %s", wantDec, got)
			}
		})
	}
}

func TestMigrateEmbeddedIdempotentAndSettings(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL or DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	defer pool.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := MigrateEmbedded(ctx, pool, logger); err != nil {
		t.Fatalf("first embedded migration failed: %v", err)
	}
	if err := MigrateEmbedded(ctx, pool, logger); err != nil {
		t.Fatalf("second embedded migration failed: %v", err)
	}

	var appliedCount int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM schema_migrations WHERE version IN ('001_init.sql', '002_poker_ring_and_retention.sql', '003_terms_chess_clocks_and_i18n.sql')").Scan(&appliedCount); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	if appliedCount != 3 {
		t.Fatalf("expected 3 schema_migrations rows, got %d", appliedCount)
	}

	var gamesCount int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM games WHERE code IN ('checkers', 'bura', 'chess', 'poker')").Scan(&gamesCount); err != nil {
		t.Fatalf("count games: %v", err)
	}
	if gamesCount != 4 {
		t.Fatalf("expected 4 games, got %d", gamesCount)
	}

	var pokerTablesCount int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM poker_tables").Scan(&pokerTablesCount); err != nil {
		t.Fatalf("count poker_tables: %v", err)
	}
	if pokerTablesCount < 4 {
		t.Fatalf("expected at least 4 poker_tables, got %d", pokerTablesCount)
	}

	minWithdraw, err := GetSettingDecimal(ctx, pool, "min_withdraw", decimal.NewFromInt(99))
	if err != nil {
		t.Fatalf("get min_withdraw setting: %v", err)
	}
	if minWithdraw.IsNegative() || minWithdraw.Equal(decimal.NewFromInt(99)) {
		t.Fatalf("unexpected min_withdraw value: %s", minWithdraw)
	}

	missing, err := GetSettingDecimal(ctx, pool, "nonexistent_test_setting", decimal.RequireFromString("7.25"))
	if err != nil {
		t.Fatalf("get missing setting: %v", err)
	}
	if !missing.Equal(decimal.RequireFromString("7.25")) {
		t.Fatalf("expected fallback 7.25, got %s", missing)
	}
}
