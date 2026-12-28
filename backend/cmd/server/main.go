package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/admin"
	"pvp-platform/backend/internal/auth"
	"pvp-platform/backend/internal/bots"
	"pvp-platform/backend/internal/config"
	"pvp-platform/backend/internal/db"
	"pvp-platform/backend/internal/devsim"
	"pvp-platform/backend/internal/games/bura"
	"pvp-platform/backend/internal/games/checkers"
	"pvp-platform/backend/internal/games/chess"
	"pvp-platform/backend/internal/games/engine"
	"pvp-platform/backend/internal/games/poker"
	"pvp-platform/backend/internal/marketing"
	"pvp-platform/backend/internal/middleware"
	"pvp-platform/backend/internal/retention"
	"pvp-platform/backend/internal/server"
	"pvp-platform/backend/internal/share"
	"pvp-platform/backend/internal/tgbot"
	"pvp-platform/backend/internal/ton"
	"pvp-platform/backend/internal/tournament"
	"pvp-platform/backend/internal/wallet"
	"pvp-platform/backend/internal/ws"
)

type healthResponse struct {
	Status string `json:"status"`
	Env    string `json:"env"`
	DB     string `json:"db"`
}

func main() {
	if err := run(); err != nil {
		slog.Error("server_failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	logger := newLogger(cfg)
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var pool *pgxpool.Pool
	if cfg.DatabaseURL == "" {
		logger.Warn("database_url_not_configured")
	} else {
		startupCtx, cancelStartup := context.WithTimeout(ctx, 30*time.Second)
		pool, err = db.Connect(startupCtx, cfg.DatabaseURL)
		if err != nil {
			cancelStartup()
			return err
		}
		defer pool.Close()

		err = db.MigrateEmbedded(startupCtx, pool, logger)
		cancelStartup()
		if err != nil {
			return err
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", healthHandler(cfg, pool, logger))
	ipResolver := middleware.NewClientIPResolver(cfg.TrustedProxyCIDRs)

	tgBotHandler := tgbot.NewHandler(tgbot.Config{
		BotToken:    cfg.TelegramBotToken,
		BotUsername: cfg.TelegramBotUsername,
		TMAURL:      cfg.FrontendTMAURL,
		PublicURL:   cfg.PublicURL,
	}, logger)
	tgBotHandler.RegisterRoutes(mux)
	if cfg.Env == config.EnvProd && cfg.TelegramBotToken != "" && cfg.PublicURL != "" && cfg.FrontendTMAURL != "" {
		go func() {
			regCtx, cancelReg := context.WithTimeout(ctx, 15*time.Second)
			defer cancelReg()
			if regErr := tgBotHandler.RegisterWebhook(regCtx); regErr != nil {
				logger.Error("telegram_webhook_register_failed", "error", regErr)
			}
		}()
	}

	var pollerWG sync.WaitGroup
	if pool != nil {
		tgBotHandler.SetRefResolver(func(resCtx context.Context, tgUserID int64) string {
			var publicCode string
			qErr := pool.QueryRow(resCtx, `
				SELECT COALESCE(u.public_code, '')
				FROM users u
				JOIN user_identities ui ON ui.user_id = u.id
				WHERE ui.provider = 'telegram' AND ui.provider_uid = $1
				LIMIT 1
			`, strconv.FormatInt(tgUserID, 10)).Scan(&publicCode)
			if qErr == nil && publicCode != "" {
				return publicCode
			}
			return strconv.FormatInt(tgUserID, 10)
		})

		seedCtx, cancelSeed := context.WithTimeout(ctx, 15*time.Second)
		err = auth.SeedAdmin(seedCtx, pool, cfg.AdminEmail, cfg.AdminPassword, logger)
		cancelSeed()
		if err != nil {
			return err
		}

		if cfg.TelegramBotToken == "" || cfg.JWTSecret == "" || cfg.AdminJWTSecret == "" {
			logger.Warn("auth_secrets_incomplete")
		}

		authService := auth.NewService(pool, auth.Config{
			AppEnv:              cfg.Env,
			TelegramBotToken:    cfg.TelegramBotToken,
			TelegramBotUsername: cfg.TelegramBotUsername,
			JWTSecret:           cfg.JWTSecret,
			AdminJWTSecret:      cfg.AdminJWTSecret,
			JWTTTL:              cfg.JWTTTL,
		}, logger)
		auth.NewHandler(authService, logger).RegisterRoutes(mux)

		walletService := wallet.NewService(pool)
		wallet.NewHandler(walletService, logger).RegisterRoutes(mux, authService.RequirePlayerAuth)

		devSimActive := cfg.Env == config.EnvDev && cfg.DevSimulation
		var devSeeder *devsim.Seeder
		if devSimActive {
			devSeeder = devsim.NewSeeder(pool, walletService, cfg.DevDataPath, cfg.Env, cfg.DevSimulation, logger)
			devSeedCtx, cancelDevSeed := context.WithTimeout(ctx, 20*time.Second)
			if seedErr := devSeeder.Seed(devSeedCtx); seedErr != nil {
				logger.Error("devsim_seed_failed", "error", seedErr)
			}
			cancelDevSeed()
		}

		marketingService := marketing.NewService(pool, walletService, logger)
		marketingService.SetBotUsername(cfg.TelegramBotUsername)
		marketing.NewHandler(marketingService, logger).RegisterRoutes(mux, authService.RequirePlayerAuth)

		retentionService := retention.NewService(pool, walletService)
		retention.NewHandler(retentionService, logger).RegisterRoutes(mux, authService.RequirePlayerAuth)

		shareService := share.NewService(pool, share.Config{
			PublicAppDomain: cfg.PublicAppDomain,
			BotUsername:     cfg.TelegramBotUsername,
		}, logger)
		share.NewHandler(shareService, logger).RegisterRoutes(mux)

		pollerWG.Add(1)
		go func() {
			defer pollerWG.Done()
			shareService.StartCleanupLoop(ctx, 6*time.Hour)
		}()

		shareCreator := func(sCtx context.Context, userID int64, username string, gameCode string, winAmount decimal.Decimal, isFreeGame bool) (string, string, error) {
			info, sErr := shareService.CreateVictoryCard(sCtx, userID, username, gameCode, winAmount, isFreeGame)
			if sErr != nil {
				return "", "", sErr
			}
			return info.ShareCardURL, info.ShareBotLink, nil
		}

		matchManager := engine.NewMatchManager(pool, walletService, engine.Config{
			AppEnv:           cfg.Env,
			TurnTimeout:      30 * time.Second,
			DisconnectGrace:  45 * time.Second,
			ClientIPResolver: ipResolver,
		}, logger)
		matchManager.RegisterGame(checkers.New)
		matchManager.RegisterGame(bura.New)
		matchManager.RegisterGame(chess.New)
		matchManager.RegisterGame(poker.New)
		matchManager.SetShareCardCreator(shareCreator)
		matchManager.SetTelegramNotifier(tgBotHandler.SendMessage)
		wsHub := ws.NewHub(matchManager, logger)
		matchManager.SetBroadcaster(wsHub)
		matchManager.SetOnLobbyChanged(wsHub.BroadcastLobbyUpdated)
		engine.NewHandler(matchManager, logger).RegisterRoutes(mux, authService.RequirePlayerAuth)

		pokerCtx, cancelPoker := context.WithTimeout(ctx, 15*time.Second)
		pokerManager, pokerErr := server.RegisterPoker(pokerCtx, mux, pool, walletService, authService, wsHub, cfg, ipResolver, logger)
		cancelPoker()
		if pokerErr != nil {
			return pokerErr
		}
		pokerManager.SetShareCardCreator(shareCreator)
		pokerManager.SetOnLobbyChanged(wsHub.BroadcastLobbyUpdated)
		matchManager.SetPokerLiveProvider(pokerManager)

		ws.NewHandler(wsHub, authService, cfg.CORSAllowedOrigins, logger).RegisterRoutes(mux)

		tournamentService := tournament.NewService(pool, walletService, matchManager, 15*time.Second, logger)
		matchManager.SetOnMatchFinished(tournamentService.OnMatchFinished)
		tournament.NewHandler(tournamentService, logger).RegisterRoutes(mux, authService.RequirePlayerAuth)

		var botScheduler *bots.Scheduler
		botSeedCtx, cancelBotSeed := context.WithTimeout(ctx, 20*time.Second)
		botRecords, botSeedErr := bots.NewSeeder(pool, logger).Seed(botSeedCtx)
		cancelBotSeed()
		if botSeedErr != nil {
			logger.Error("bots_seed_failed", "error", botSeedErr)
		} else {
			botGovernor := bots.NewGovernor(pool)
			botScheduler = bots.NewScheduler(ctx, pool, botGovernor, matchManager, pokerManager, botRecords, logger)
			botScheduler.Start()
			defer botScheduler.Stop()
		}

		if devSimActive {
			devsim.NewHandler(devSeeder, pool, walletService, tournamentService, pokerManager, cfg.Env, cfg.DevSimulation, logger).
				RegisterRoutes(mux, authService.RequirePlayerAuth)
			logger.Info("devsim_enabled", "data_path", cfg.DevDataPath)
		}

		defer wsHub.Close()
		defer matchManager.Stop()
		defer pokerManager.Stop()

		pollerWG.Add(1)
		go func() {
			defer pollerWG.Done()
			tournamentService.StartScheduler(ctx)
		}()

		var devMock *ton.MockClient
		if cfg.Env == config.EnvDev {
			devMock = ton.NewMockClient(decimal.RequireFromString("100.000000000"))
		}

		var tonSender ton.WalletSender
		if cfg.TonHotWalletMnemonic != "" {
			senderCtx, cancelSender := context.WithTimeout(ctx, 15*time.Second)
			hotSender, senderErr := ton.NewHotWalletSender(senderCtx, cfg.TonLiteConfigURL, cfg.TonHotWalletMnemonic)
			cancelSender()
			if senderErr != nil {
				if cfg.Env == config.EnvProd {
					return senderErr
				}
				logger.Error("ton_hot_wallet_init_failed", "error", senderErr)
			} else {
				tonSender = hotSender
				defer hotSender.Close()
			}
		} else if devMock != nil {
			tonSender = devMock
			logger.Info("ton_mock_sender_enabled", "network", cfg.TonNetwork)
		} else if cfg.Env == config.EnvProd {
			return errors.New("ton hot wallet sender is required in prod")
		} else {
			logger.Warn("ton_hot_wallet_unconfigured")
		}

		scheduler, err := marketingService.StartCron(ctx)
		if err != nil {
			return err
		}
		defer func() {
			<-scheduler.Stop().Done()
		}()

		var tonClient ton.TransactionFetcher
		if cfg.TonHotWalletAddress != "" || devMock == nil {
			tonClient = ton.NewTonCenterClient(cfg.TonAPIURL, cfg.TonAPIKey)
		} else {
			tonClient = devMock
			logger.Info("ton_mock_fetcher_enabled", "network", cfg.TonNetwork)
		}

		tonService := ton.NewService(pool, walletService, tonClient, tonSender, ton.Config{
			AppEnv:               cfg.Env,
			Network:              cfg.TonNetwork,
			HotWalletAddress:     cfg.TonHotWalletAddress,
			ColdWalletAddress:    cfg.TonColdWalletAddress,
			PollInterval:         cfg.TonPollInterval,
			WithdrawPollInterval: 15 * time.Second,
			SweepInterval:        5 * time.Minute,
		}, marketingService.OnDepositConfirmed, logger)
		ton.NewHandler(tonService, logger).RegisterRoutes(mux, authService.RequirePlayerAuth)

		adminService := admin.NewService(pool, walletService, tournamentService)
		adminService.SetAppEnv(cfg.Env)
		adminService.SetPokerReloader(pokerManager)
		adminService.SetWalletTelemetry(tonService)
		adminService.SetWithdrawalSender(tonService)
		adminService.SetBotSyncer(&botSeederSyncer{seeder: bots.NewSeeder(pool, logger)})
		if botScheduler != nil {
			adapter := &botRuntimeAdapter{scheduler: botScheduler}
			adminService.SetBotRuntime(adapter)
			adminService.SetResetController(adapter)
		}
		adminService.SetLogger(logger)
		admin.NewHandler(adminService, logger).RegisterRoutes(mux, authService.RequireAdminAuth)

		pollerWG.Add(1)
		go func() {
			defer pollerWG.Done()
			tonService.StartPoller(ctx)
		}()
		defer pollerWG.Wait()
		defer stop()
	}

	rateLimiter := middleware.NewRateLimiter(ipResolver, []middleware.RateRule{
		{Method: http.MethodPost, Path: "/api/admin/auth/login", Limit: 10, Window: time.Minute},
		{Method: http.MethodPost, Path: "/api/v1/auth/telegram", Limit: 30, Window: time.Minute},
		{Method: http.MethodPost, Path: "/api/v1/wallet/withdraw", Limit: 15, Window: time.Minute},
		{Method: http.MethodGet, Path: "/ws", Limit: 60, Window: time.Minute},
	})

	handler := middleware.RequestLogger(logger)(
		middleware.CORS(cfg.CORSAllowedOrigins)(
			middleware.SecurityHeaders(cfg.Env)(
				rateLimiter.Middleware(mux),
			),
		),
	)

	server := &http.Server{
		Addr:         cfg.Address(),
		Handler:      handler,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
		IdleTimeout:  cfg.IdleTimeout,
		ErrorLog:     slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("server_starting", "addr", cfg.Address(), "env", cfg.Env, "dev_simulation", cfg.DevSimulation)
		if serveErr := server.ListenAndServe(); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
		close(errCh)
	}()

	select {
	case serveErr := <-errCh:
		if serveErr != nil {
			return serveErr
		}
	case <-ctx.Done():
		logger.Info("server_shutting_down", "timeout", cfg.ShutdownTimeout.String())
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if shutdownErr := server.Shutdown(shutdownCtx); shutdownErr != nil {
			return shutdownErr
		}
		if serveErr := <-errCh; serveErr != nil {
			return serveErr
		}
	}

	logger.Info("server_stopped")
	return nil
}

func newLogger(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.Env == config.EnvProd {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}

func healthHandler(cfg config.Config, pool *pgxpool.Pool, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		checkCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		dbStatus := db.CheckStatus(checkCtx, pool)
		statusCode := http.StatusOK
		payload := healthResponse{
			Status: "ok",
			Env:    cfg.Env,
			DB:     dbStatus,
		}
		if dbStatus != db.StatusConnected {
			statusCode = http.StatusServiceUnavailable
			payload.Status = "error"
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		if err := json.NewEncoder(w).Encode(payload); err != nil {
			logger.Error("health_response_encode_failed", "error", err)
		}
	}
}

type botSeederSyncer struct {
	seeder *bots.Seeder
}

func (b *botSeederSyncer) SyncBots(ctx context.Context) (int, error) {
	records, err := b.seeder.Seed(ctx)
	if err != nil {
		return 0, err
	}
	return len(records), nil
}

type botRuntimeAdapter struct {
	scheduler *bots.Scheduler
}

func (a *botRuntimeAdapter) HealthSnapshot() admin.BotHealthSnapshot {
	h := a.scheduler.HealthSnapshot()
	return admin.BotHealthSnapshot{
		SchedulerAlive:          h.SchedulerAlive,
		LastSchedulerTickAt:     h.LastSchedulerTickAt,
		LastBotMoveAt:           h.LastBotMoveAt,
		MovesLast5m:             h.MovesLast5m,
		WatchdogRecoveriesToday: h.WatchdogRecoveriesToday,
	}
}

func (a *botRuntimeAdapter) RecoverNow(ctx context.Context) (admin.BotRecoveryResult, error) {
	res, err := a.scheduler.RecoverOrphanedState(ctx)
	return admin.BotRecoveryResult{
		CleanedMatches:       res.CleanedMatches,
		RecoveredPokerTables: res.RecoveredPokerTables,
		ActiveTablesAfter:    res.ActiveTablesAfter,
	}, err
}

func (a *botRuntimeAdapter) PauseAndClearRuntime() {
	a.scheduler.PauseAndClearRuntime()
}

func (a *botRuntimeAdapter) ResumeAfterReset() {
	a.scheduler.ResumeAfterReset()
}
