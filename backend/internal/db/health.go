package db

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	StatusConnected    = "connected"
	StatusDisconnected = "disconnected"
	StatusUnconfigured = "unconfigured"
)

func CheckStatus(ctx context.Context, pool *pgxpool.Pool) string {
	if pool == nil {
		return StatusUnconfigured
	}

	if err := pool.Ping(ctx); err != nil {
		return StatusDisconnected
	}

	return StatusConnected
}
