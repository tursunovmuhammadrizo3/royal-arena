package bots

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"pvp-platform/backend/internal/auth"
)

type BotRecord struct {
	UserID          int64
	Username        string
	DisplayName     string
	EloRating       int
	PersonaTier     string
	PreferredGames  []string
	ActiveHourStart int16
	ActiveHourEnd   int16
	DailyMatchCap   int16
	Aggression      int16
	MinThinkMs      int
	MaxThinkMs      int
	LastSessionAt   *time.Time
}

type Seeder struct {
	pool   *pgxpool.Pool
	logger *slog.Logger
}

func NewSeeder(pool *pgxpool.Pool, logger *slog.Logger) *Seeder {
	if logger == nil {
		logger = slog.Default()
	}
	return &Seeder{
		pool:   pool,
		logger: logger,
	}
}

func (s *Seeder) Seed(ctx context.Context) ([]BotRecord, error) {
	if s.pool == nil {
		return nil, nil
	}

	personas := DefaultPersonas()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin bot seed tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if _, err := tx.Exec(ctx, `INSERT INTO bot_pool_state (id) VALUES (1) ON CONFLICT (id) DO NOTHING`); err != nil {
		return nil, fmt.Errorf("ensure bot_pool_state: %w", err)
	}

	records := make([]BotRecord, 0, len(personas))
	for _, p := range personas {
		rec, err := s.upsertPersonaTx(ctx, tx, p)
		if err != nil {
			return nil, err
		}
		records = append(records, rec)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit bot seed tx: %w", err)
	}

	s.logger.Info("bots_seeded", "count", len(records))
	return records, nil
}

func (s *Seeder) upsertPersonaTx(ctx context.Context, tx pgx.Tx, p PersonaSpec) (BotRecord, error) {
	var userID int64
	var elo int
	err := tx.QueryRow(ctx, `
		SELECT id, elo_rating FROM users WHERE username = $1
	`, p.Username).Scan(&userID, &elo)

	if err == pgx.ErrNoRows {
		code, codeErr := auth.GenerateUniquePublicCode(ctx, tx)
		if codeErr != nil {
			return BotRecord{}, codeErr
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO users (public_code, username, display_name, elo_rating, role, is_bot)
			VALUES ($1, $2, $3, $4, 'player', TRUE)
			RETURNING id, elo_rating
		`, code, p.Username, p.DisplayName, p.EloRating).Scan(&userID, &elo); err != nil {
			return BotRecord{}, fmt.Errorf("insert bot user %s: %w", p.Username, err)
		}
	} else if err != nil {
		return BotRecord{}, fmt.Errorf("lookup bot user %s: %w", p.Username, err)
	} else {
		if _, err := tx.Exec(ctx, `
			UPDATE users SET is_bot = TRUE, display_name = COALESCE(NULLIF(display_name, ''), $2) WHERE id = $1
		`, userID, p.DisplayName); err != nil {
			return BotRecord{}, fmt.Errorf("update bot flag %s: %w", p.Username, err)
		}
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO wallets (user_id) VALUES ($1) ON CONFLICT (user_id) DO NOTHING
	`, userID); err != nil {
		return BotRecord{}, fmt.Errorf("ensure bot wallet %s: %w", p.Username, err)
	}

	var lastSession *time.Time
	if err := tx.QueryRow(ctx, `
		INSERT INTO bot_profiles (
			user_id, persona_tier, preferred_games, active_hour_start, active_hour_end,
			daily_match_cap, aggression_factor, min_think_ms, max_think_ms
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (user_id) DO UPDATE SET
			persona_tier = EXCLUDED.persona_tier,
			preferred_games = EXCLUDED.preferred_games,
			active_hour_start = EXCLUDED.active_hour_start,
			active_hour_end = EXCLUDED.active_hour_end,
			daily_match_cap = EXCLUDED.daily_match_cap,
			aggression_factor = EXCLUDED.aggression_factor,
			min_think_ms = EXCLUDED.min_think_ms,
			max_think_ms = EXCLUDED.max_think_ms
		RETURNING last_session_at
	`, userID, p.PersonaTier, p.PreferredGames, p.ActiveHourStart, p.ActiveHourEnd,
		p.DailyMatchCap, p.Aggression, p.MinThinkMs, p.MaxThinkMs).Scan(&lastSession); err != nil {
		return BotRecord{}, fmt.Errorf("upsert bot_profiles %s: %w", p.Username, err)
	}

	return BotRecord{
		UserID:          userID,
		Username:        p.Username,
		DisplayName:     p.DisplayName,
		EloRating:       elo,
		PersonaTier:     p.PersonaTier,
		PreferredGames:  p.PreferredGames,
		ActiveHourStart: p.ActiveHourStart,
		ActiveHourEnd:   p.ActiveHourEnd,
		DailyMatchCap:   p.DailyMatchCap,
		Aggression:      p.Aggression,
		MinThinkMs:      p.MinThinkMs,
		MaxThinkMs:      p.MaxThinkMs,
		LastSessionAt:   lastSession,
	}, nil
}
