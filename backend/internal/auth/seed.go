package auth

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

const adminSeedLockID int64 = 742910483220

func SeedAdmin(ctx context.Context, pool *pgxpool.Pool, rawEmail string, password string, logger *slog.Logger) error {
	email := strings.ToLower(strings.TrimSpace(rawEmail))
	if email == "" || password == "" {
		logger.Warn("admin_seed_skipped_missing_env")
		return nil
	}

	if len(password) > 72 {
		return fmt.Errorf("ADMIN_PASSWORD exceeds maximum bcrypt length of 72 bytes")
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin admin seed transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", adminSeedLockID); err != nil {
		return fmt.Errorf("acquire admin seed lock: %w", err)
	}

	var adminExists bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE role = $1)", roleAdmin).Scan(&adminExists); err != nil {
		return fmt.Errorf("check existing admin: %w", err)
	}
	if adminExists {
		logger.Info("admin_seed_skipped_exists")
		return nil
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash admin password: %w", err)
	}

	usernamePtr, err := pickAvailableUsername(ctx, tx, "admin")
	if err != nil {
		return err
	}

	publicCode, err := GenerateUniquePublicCode(ctx, tx)
	if err != nil {
		return err
	}
	var adminID int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO users (public_code, username, role)
		VALUES ($1, $2, $3)
		RETURNING id
	`, publicCode, usernamePtr, roleAdmin).Scan(&adminID); err != nil {
		return fmt.Errorf("insert admin user: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO user_identities (user_id, provider, provider_uid, password_hash)
		VALUES ($1, $2, $3, $4)
	`, adminID, providerEmail, email, string(passwordHash)); err != nil {
		return fmt.Errorf("insert admin identity: %w", err)
	}

	if _, err := tx.Exec(ctx, "INSERT INTO wallets (user_id) VALUES ($1)", adminID); err != nil {
		return fmt.Errorf("insert admin wallet: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit admin seed transaction: %w", err)
	}

	logger.Info("admin_seeded", "user_id", adminID, "email", email)
	return nil
}
