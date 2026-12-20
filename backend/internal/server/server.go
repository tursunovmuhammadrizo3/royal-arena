package server

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"pvp-platform/backend/internal/auth"
	"pvp-platform/backend/internal/config"
	"pvp-platform/backend/internal/games/poker"
	"pvp-platform/backend/internal/wallet"
	"pvp-platform/backend/internal/ws"
)

func RegisterPoker(
	ctx context.Context,
	mux *http.ServeMux,
	pool *pgxpool.Pool,
	walletService *wallet.Service,
	authService *auth.Service,
	wsHub *ws.Hub,
	cfg config.Config,
	ipResolver func(*http.Request) string,
	logger *slog.Logger,
) (*poker.Manager, error) {
	pokerManager := poker.NewManager(pool, walletService, poker.ManagerConfig{
		AppEnv:           cfg.Env,
		ClientIPResolver: ipResolver,
	}, logger)
	pokerManager.SetBroadcaster(wsHub)
	wsHub.SetPokerHandler(pokerManager)

	if err := pokerManager.Start(ctx); err != nil {
		return nil, err
	}

	poker.NewHandler(pokerManager, logger).RegisterRoutes(mux, authService.RequirePlayerAuth)
	return pokerManager, nil
}
