package auth

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"

	"github.com/jackc/pgx/v5"
)

const publicCodeAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

func GeneratePublicCode() (string, error) {
	code := make([]byte, 8)
	max := big.NewInt(int64(len(publicCodeAlphabet)))
	for i := range code {
		index, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		code[i] = publicCodeAlphabet[index.Int64()]
	}
	return string(code), nil
}

func GenerateUniquePublicCode(ctx context.Context, tx pgx.Tx) (string, error) {
	for range 10 {
		code, err := GeneratePublicCode()
		if err != nil {
			return "", fmt.Errorf("generate public code: %w", err)
		}
		lockKey := "public_code:" + code
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", lockKey); err != nil {
			return "", fmt.Errorf("lock public code: %w", err)
		}
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE public_code = $1)", code).Scan(&exists); err != nil {
			return "", fmt.Errorf("check public code availability: %w", err)
		}
		if !exists {
			return code, nil
		}
	}
	return "", fmt.Errorf("could not generate a unique public code after 10 attempts")
}

func normalizePublicCode(code string) (string, bool) {
	normalized := strings.ToUpper(strings.TrimSpace(code))
	if len(normalized) != 8 {
		return "", false
	}
	for i := range normalized {
		if !strings.ContainsRune(publicCodeAlphabet, rune(normalized[i])) {
			return "", false
		}
	}
	return normalized, true
}
