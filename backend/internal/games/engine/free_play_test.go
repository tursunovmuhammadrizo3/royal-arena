package engine_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/admin"
	"pvp-platform/backend/internal/auth"
	"pvp-platform/backend/internal/config"
	"pvp-platform/backend/internal/db"
	"pvp-platform/backend/internal/games/bura"
	"pvp-platform/backend/internal/games/checkers"
	"pvp-platform/backend/internal/games/chess"
	"pvp-platform/backend/internal/games/engine"
	"pvp-platform/backend/internal/games/poker"
	"pvp-platform/backend/internal/share"
	"pvp-platform/backend/internal/tournament"
	"pvp-platform/backend/internal/wallet"
)

type spyBroadcaster struct {
	mu       sync.Mutex
	messages map[int64][]map[string]any
}

func newSpyBroadcaster() *spyBroadcaster {
	return &spyBroadcaster{
		messages: make(map[int64][]map[string]any),
	}
}

func (b *spyBroadcaster) SendToUser(userID int64, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return
	}
	b.mu.Lock()
	b.messages[userID] = append(b.messages[userID], decoded)
	b.mu.Unlock()
}

func (b *spyBroadcaster) hasMessageType(userID int64, msgType string) (map[string]any, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, m := range b.messages[userID] {
		if t, _ := m["type"].(string); t == msgType {
			return m, true
		}
	}
	return nil, false
}

func TestFreePlayErrorCodeJSON(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	mm := engine.NewMatchManager(nil, nil, engine.Config{AppEnv: config.EnvDev}, logger)
	h := engine.NewHandler(mm, logger)

	mux := http.NewServeMux()
	h.RegisterRoutes(mux, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r)
		})
	})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/matches", bytes.NewBufferString(`{"game_code":"chess","is_free_game":true}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without user in context, got %d", rec.Code)
	}
}

func TestFreePlayReferralOnboardingRematchAndShareIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL or DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	pool, err := db.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	defer pool.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := db.Migrate(ctx, pool, "../../../migrations", logger); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}

	authSvc := auth.NewService(pool, auth.Config{
		AppEnv:              config.EnvDev,
		TelegramBotUsername: "duelclub_bot",
		JWTSecret:           "test-jwt-secret-key-at-least-32-chars",
		AdminJWTSecret:      "test-admin-secret-key-at-least-32-chars",
		JWTTTL:              time.Hour,
	}, logger)
	walletSvc := wallet.NewService(pool)
	shareSvc := share.NewService(pool, share.Config{
		PublicAppDomain: "api.duelclub.io",
		BotUsername:     "duelclub_bot",
	}, logger)
	mm := engine.NewMatchManager(pool, walletSvc, engine.Config{
		AppEnv:          config.EnvDev,
		TurnTimeout:     30 * time.Second,
		DisconnectGrace: 30 * time.Second,
	}, logger)
	mm.RegisterGame(chess.New)
	mm.RegisterGame(checkers.New)
	mm.RegisterGame(bura.New)
	mm.RegisterGame(poker.New)
	spy := newSpyBroadcaster()
	mm.SetBroadcaster(spy)
	mm.SetShareCardCreator(func(sCtx context.Context, userID int64, username string, gameCode string, winAmount decimal.Decimal, isFreeGame bool) (string, string, error) {
		info, sErr := shareSvc.CreateVictoryCard(sCtx, userID, username, gameCode, winAmount, isFreeGame)
		if sErr != nil {
			return "", "", sErr
		}
		return info.ShareCardURL, info.ShareBotLink, nil
	})
	var (
		tgMu   sync.Mutex
		tgMsgs []string
	)
	tgSent := make(chan struct{}, 4)
	mm.SetTelegramNotifier(func(_ context.Context, chatID int64, text string) error {
		tgMu.Lock()
		tgMsgs = append(tgMsgs, fmt.Sprintf("%d:%s", chatID, text))
		tgMu.Unlock()
		tgSent <- struct{}{}
		return nil
	})
	mm.SetBotRematchGate(func(_ context.Context, _ int64, _ int64, _ decimal.Decimal, isFreeGame bool) (bool, error) {
		return isFreeGame, nil
	})
	defer mm.Stop()

	tourSvc := tournament.NewService(pool, walletSvc, mm, time.Minute, logger)
	adminSvc := admin.NewService(pool, walletSvc, tourSvc)

	mux := http.NewServeMux()
	auth.NewHandler(authSvc, logger).RegisterRoutes(mux)
	engine.NewHandler(mm, logger).RegisterRoutes(mux, authSvc.RequirePlayerAuth)
	tournament.NewHandler(tourSvc, logger).RegisterRoutes(mux, authSvc.RequirePlayerAuth)

	baseTgID := time.Now().UnixNano()%1_000_000_000 + 800_000_000_000
	refAuth, err := authSvc.AuthenticateDev(ctx, baseTgID+1, fmt.Sprintf("ref_%d", baseTgID), "")
	if err != nil {
		t.Fatalf("auth referrer: %v", err)
	}
	u1Auth, err := authSvc.AuthenticateDev(ctx, baseTgID+2, fmt.Sprintf("u1_%d", baseTgID), "ref_"+refAuth.User.PublicCode)
	if err != nil {
		t.Fatalf("auth u1: %v", err)
	}
	u2Auth, err := authSvc.AuthenticateDev(ctx, baseTgID+3, fmt.Sprintf("u2_%d", baseTgID), "")
	if err != nil {
		t.Fatalf("auth u2: %v", err)
	}

	botCode, err := auth.GeneratePublicCode()
	if err != nil {
		t.Fatalf("generate bot code: %v", err)
	}
	var botID int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO users (public_code, username, role, is_bot)
		VALUES ($1, $2, 'player', TRUE)
		RETURNING id
	`, botCode, "testbot_"+strings.ToLower(botCode)).Scan(&botID); err != nil {
		t.Fatalf("insert bot: %v", err)
	}

	userIDs := []int64{refAuth.User.ID, u1Auth.User.ID, u2Auth.User.ID, botID}
	var createdMatchIDs []int64
	var createdTournamentIDs []int64

	var origFreeLimit, origMinPoker string
	_ = pool.QueryRow(ctx, "SELECT value FROM system_settings WHERE key = 'free_daily_games_limit'").Scan(&origFreeLimit)
	_ = pool.QueryRow(ctx, "SELECT value FROM system_settings WHERE key = 'story_share_min_poker_win_ton'").Scan(&origMinPoker)

	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanCancel()
		if origFreeLimit != "" {
			_, _ = pool.Exec(cleanCtx, "UPDATE system_settings SET value = $1 WHERE key = 'free_daily_games_limit'", origFreeLimit)
		}
		if origMinPoker != "" {
			_, _ = pool.Exec(cleanCtx, "UPDATE system_settings SET value = $1 WHERE key = 'story_share_min_poker_win_ton'", origMinPoker)
		}
		for _, tid := range createdTournamentIDs {
			_, _ = pool.Exec(cleanCtx, "DELETE FROM tournament_participants WHERE tournament_id = $1", tid)
			_, _ = pool.Exec(cleanCtx, "DELETE FROM tournaments WHERE id = $1", tid)
		}
		for _, uid := range userIDs {
			_, _ = pool.Exec(cleanCtx, "DELETE FROM victory_share_cards WHERE user_id = $1", uid)
		}
		for _, mid := range createdMatchIDs {
			_, _ = pool.Exec(cleanCtx, "DELETE FROM matches WHERE id = $1", mid)
		}
		for _, uid := range userIDs {
			_, _ = pool.Exec(cleanCtx, "DELETE FROM match_players WHERE user_id = $1", uid)
			_, _ = pool.Exec(cleanCtx, "DELETE FROM transactions WHERE user_id = $1", uid)
			_, _ = pool.Exec(cleanCtx, "DELETE FROM wallets WHERE user_id = $1", uid)
			_, _ = pool.Exec(cleanCtx, "DELETE FROM user_identities WHERE user_id = $1", uid)
			_, _ = pool.Exec(cleanCtx, "DELETE FROM users WHERE id = $1", uid)
		}
	})

	doJSON := func(method, path, token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	var beforeBotWins, beforeBotLosses, beforeLocked, beforeAvail, beforeRes, beforeDebt string
	if err := pool.QueryRow(ctx, `
		SELECT total_bot_wins::text, total_bot_losses::text, locked_house_profit::text,
		       available_giveback_pool::text, reserved_giveback_pool::text, recovery_debt::text
		FROM bot_pool_state WHERE id = 1
	`).Scan(&beforeBotWins, &beforeBotLosses, &beforeLocked, &beforeAvail, &beforeRes, &beforeDebt); err != nil {
		t.Fatalf("read initial bot_pool_state: %v", err)
	}
	var beforeLedgerCount int64
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM bot_house_ledger WHERE human_user_id = ANY($1)`, userIDs).Scan(&beforeLedgerCount); err != nil {
		t.Fatalf("read initial ledger count: %v", err)
	}

	onbRec := doJSON(http.MethodPost, "/api/v1/profile/onboarding-complete", u1Auth.Token, `{}`)
	if onbRec.Code != http.StatusOK {
		t.Fatalf("onboarding-complete expected 200, got %d body=%s", onbRec.Code, onbRec.Body.String())
	}
	var prof auth.PlayerProfile
	if err := json.Unmarshal(onbRec.Body.Bytes(), &prof); err != nil {
		t.Fatalf("decode profile: %v", err)
	}
	if !prof.OnboardingCompleted || prof.FreeGamesUsedToday != 0 || prof.FreeGamesRemaining != 3 || prof.FreerollTickets != 0 {
		t.Fatalf("unexpected profile after onboarding: %+v", prof)
	}

	createFree := func(gameCode string) int64 {
		rec := doJSON(http.MethodPost, "/api/v1/games/tables", u1Auth.Token, fmt.Sprintf(`{"game_code":%q,"is_free_game":true}`, gameCode))
		if rec.Code != http.StatusCreated {
			t.Fatalf("create free %s expected 201, got %d body=%s", gameCode, rec.Code, rec.Body.String())
		}
		var tbl engine.TableSummary
		if err := json.Unmarshal(rec.Body.Bytes(), &tbl); err != nil {
			t.Fatalf("decode table: %v", err)
		}
		if !tbl.IsFreeGame || tbl.StakeAmount != "0.000000000" {
			t.Fatalf("expected free zero-stake table, got %+v", tbl)
		}
		createdMatchIDs = append(createdMatchIDs, tbl.ID)
		return tbl.ID
	}

	m1 := createFree("chess")
	m2 := createFree("checkers")
	m3 := createFree("bura")

	rec4 := doJSON(http.MethodPost, "/api/v1/games/tables", u1Auth.Token, `{"game_code":"chess","is_free_game":true}`)
	if rec4.Code != http.StatusForbidden {
		t.Fatalf("4th free game expected 403, got %d body=%s", rec4.Code, rec4.Body.String())
	}
	var errPayload map[string]string
	if err := json.Unmarshal(rec4.Body.Bytes(), &errPayload); err != nil {
		t.Fatalf("decode 4th free game error: %v", err)
	}
	if errPayload["code"] != "FREE_GAMES_LIMIT_REACHED" {
		t.Fatalf("expected FREE_GAMES_LIMIT_REACHED, got %+v", errPayload)
	}

	if err := mm.CancelTable(ctx, m2, u1Auth.User.ID); err != nil {
		t.Fatalf("cancel free table m2: %v", err)
	}
	if err := mm.CancelTable(ctx, m3, u1Auth.User.ID); err != nil {
		t.Fatalf("cancel free table m3: %v", err)
	}

	if _, err := mm.JoinTable(ctx, m1, u2Auth.User.ID, "127.0.0.1"); err != nil {
		t.Fatalf("u2 join free match m1: %v", err)
	}
	if err := mm.ForfeitMatch(ctx, m1, u2Auth.User.ID); err != nil {
		t.Fatalf("u2 forfeit free match m1: %v", err)
	}

	finishedMsg, ok := spy.hasMessageType(u1Auth.User.ID, "match_finished")
	if !ok {
		t.Fatalf("expected winner u1 to receive match_finished WS message")
	}
	shareURL, _ := finishedMsg["share_card_url"].(string)
	if !strings.HasPrefix(shareURL, "https://api.duelclub.io/api/v1/share/victory/") {
		t.Fatalf("expected share_card_url in match_finished, got %+v", finishedMsg)
	}
	if shareBot, _ := finishedMsg["share_bot_link"].(string); !strings.Contains(shareBot, "startapp=ref_"+u1Auth.User.PublicCode) {
		t.Fatalf("expected share_bot_link with user ref, got %q", shareBot)
	}

	select {
	case <-tgSent:
	case <-time.After(3 * time.Second):
		t.Fatalf("expected referral ticket telegram notification")
	}
	tgMu.Lock()
	if len(tgMsgs) != 1 || !strings.Contains(tgMsgs[0], "Ваш друг сыграл первую игру") {
		t.Fatalf("unexpected telegram notification: %+v", tgMsgs)
	}
	tgMu.Unlock()

	var u1Elo int
	if err := pool.QueryRow(ctx, "SELECT elo_rating FROM users WHERE id = $1", u1Auth.User.ID).Scan(&u1Elo); err != nil {
		t.Fatalf("query u1 elo: %v", err)
	}
	if u1Elo <= 1200 {
		t.Fatalf("expected winner ELO > 1200 after free win, got %d", u1Elo)
	}

	rematchRec := doJSON(http.MethodPost, fmt.Sprintf("/api/v1/matches/%d/rematch", m1), u1Auth.Token, `{}`)
	if rematchRec.Code != http.StatusOK {
		t.Fatalf("human rematch offer expected 200, got %d body=%s", rematchRec.Code, rematchRec.Body.String())
	}
	if _, ok := spy.hasMessageType(u2Auth.User.ID, "rematch_offer"); !ok {
		t.Fatalf("expected u2 to receive rematch_offer WS message")
	}
	acceptRec := doJSON(http.MethodPost, fmt.Sprintf("/api/v1/matches/%d/rematch", m1), u2Auth.Token, `{}`)
	if acceptRec.Code != http.StatusCreated {
		t.Fatalf("human rematch accept expected 201, got %d body=%s", acceptRec.Code, acceptRec.Body.String())
	}
	var accepted engine.RematchResponse
	if err := json.Unmarshal(acceptRec.Body.Bytes(), &accepted); err != nil {
		t.Fatalf("decode accepted rematch: %v", err)
	}
	createdMatchIDs = append(createdMatchIDs, accepted.MatchID)
	if accepted.Status != "started" || !accepted.IsFreeGame {
		t.Fatalf("unexpected rematch response: %+v", accepted)
	}
	if err := mm.ForfeitMatch(ctx, accepted.MatchID, u2Auth.User.ID); err != nil {
		t.Fatalf("forfeit rematch: %v", err)
	}

	refProfRec := doJSON(http.MethodGet, "/api/v1/profile", refAuth.Token, ``)
	if refProfRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/profile expected 200, got %d", refProfRec.Code)
	}
	var refProf auth.PlayerProfile
	if err := json.Unmarshal(refProfRec.Body.Bytes(), &refProf); err != nil {
		t.Fatalf("decode ref profile: %v", err)
	}
	if refProf.FreerollTickets != 1 {
		t.Fatalf("expected exactly 1 freeroll_ticket awarded idempotently after 2 matches, got %d", refProf.FreerollTickets)
	}

	freeBotTable := createFree("chess")
	if err := mm.JoinHouseBotTable(ctx, freeBotTable, botID); err != nil {
		t.Fatalf("bot join free table: %v", err)
	}
	if err := mm.ForfeitMatch(ctx, freeBotTable, botID); err != nil {
		t.Fatalf("bot forfeit free table: %v", err)
	}

	if _, err := pool.Exec(ctx, "UPDATE users SET free_games_reset_date = CURRENT_DATE - 1 WHERE id = $1", u1Auth.User.ID); err != nil {
		t.Fatalf("backdate reset date: %v", err)
	}
	afterResetProf, err := authSvc.GetPlayerProfile(ctx, u1Auth.User.ID)
	if err != nil {
		t.Fatalf("profile after date reset: %v", err)
	}
	if afterResetProf.FreeGamesUsedToday != 0 || afterResetProf.FreeGamesRemaining != 3 {
		t.Fatalf("expected free games counter reset to 0/3, got %+v", afterResetProf)
	}

	botRematchRec := doJSON(http.MethodPost, fmt.Sprintf("/api/v1/matches/%d/rematch", freeBotTable), u1Auth.Token, `{}`)
	if botRematchRec.Code != http.StatusCreated {
		t.Fatalf("bot rematch expected 201, got %d body=%s", botRematchRec.Code, botRematchRec.Body.String())
	}
	var botRematch engine.RematchResponse
	if err := json.Unmarshal(botRematchRec.Body.Bytes(), &botRematch); err != nil {
		t.Fatalf("decode bot rematch: %v", err)
	}
	createdMatchIDs = append(createdMatchIDs, botRematch.MatchID)
	if botRematch.Status != "started" || botRematch.OpponentID != botID {
		t.Fatalf("unexpected bot rematch response: %+v", botRematch)
	}
	if err := mm.ForfeitMatch(ctx, botRematch.MatchID, u1Auth.User.ID); err != nil {
		t.Fatalf("forfeit bot rematch: %v", err)
	}

	var txCount int64
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM transactions WHERE user_id = ANY($1)`, userIDs).Scan(&txCount); err != nil {
		t.Fatalf("count transactions: %v", err)
	}
	if txCount != 0 {
		t.Fatalf("expected ZERO wallet transactions from free games, got %d", txCount)
	}
	var afterBotWins, afterBotLosses, afterLocked, afterAvail, afterRes, afterDebt string
	if err := pool.QueryRow(ctx, `
		SELECT total_bot_wins::text, total_bot_losses::text, locked_house_profit::text,
		       available_giveback_pool::text, reserved_giveback_pool::text, recovery_debt::text
		FROM bot_pool_state WHERE id = 1
	`).Scan(&afterBotWins, &afterBotLosses, &afterLocked, &afterAvail, &afterRes, &afterDebt); err != nil {
		t.Fatalf("read final bot_pool_state: %v", err)
	}
	if beforeBotWins != afterBotWins || beforeBotLosses != afterBotLosses || beforeLocked != afterLocked || beforeAvail != afterAvail || beforeRes != afterRes || beforeDebt != afterDebt {
		t.Fatalf("free games modified bot_pool_state!")
	}
	var afterLedgerCount int64
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM bot_house_ledger WHERE human_user_id = ANY($1)`, userIDs).Scan(&afterLedgerCount); err != nil {
		t.Fatalf("read final ledger count: %v", err)
	}
	if afterLedgerCount != beforeLedgerCount {
		t.Fatalf("free games wrote to bot_house_ledger!")
	}

	freeroll, err := adminSvc.CreateTournament(ctx, admin.CreateTournamentInput{
		GameCode:   "chess",
		Title:      "Weekly Freeroll Test",
		EntryFee:   "0",
		MaxPlayers: 8,
		StartsAt:   time.Now().UTC().Add(2 * time.Hour),
	})
	if err != nil {
		t.Fatalf("create freeroll tournament: %v", err)
	}
	createdTournamentIDs = append(createdTournamentIDs, freeroll.ID)

	noTicketRec := doJSON(http.MethodPost, fmt.Sprintf("/api/v1/tournaments/%d/join", freeroll.ID), u2Auth.Token, `{}`)
	if noTicketRec.Code != http.StatusForbidden {
		t.Fatalf("join freeroll without ticket expected 403, got %d body=%s", noTicketRec.Code, noTicketRec.Body.String())
	}

	joinFreeRec := doJSON(http.MethodPost, fmt.Sprintf("/api/v1/tournaments/%d/join", freeroll.ID), refAuth.Token, `{}`)
	if joinFreeRec.Code != http.StatusOK {
		t.Fatalf("join freeroll with ticket expected 200, got %d body=%s", joinFreeRec.Code, joinFreeRec.Body.String())
	}
	var ticketsAfterJoin int
	_ = pool.QueryRow(ctx, "SELECT freeroll_tickets FROM users WHERE id = $1", refAuth.User.ID).Scan(&ticketsAfterJoin)
	if ticketsAfterJoin != 0 {
		t.Fatalf("expected 0 tickets after joining freeroll, got %d", ticketsAfterJoin)
	}
	if _, err := adminSvc.CancelTournament(ctx, freeroll.ID); err != nil {
		t.Fatalf("cancel freeroll tournament: %v", err)
	}
	var ticketsAfterCancel int
	_ = pool.QueryRow(ctx, "SELECT freeroll_tickets FROM users WHERE id = $1", refAuth.User.ID).Scan(&ticketsAfterCancel)
	if ticketsAfterCancel != 1 {
		t.Fatalf("expected 1 ticket refunded after freeroll cancel, got %d", ticketsAfterCancel)
	}

	updatedSettings, err := adminSvc.UpdateSettings(ctx, map[string]string{
		"free_daily_games_limit":        "5",
		"story_share_min_poker_win_ton": "1.25",
	})
	if err != nil {
		t.Fatalf("UpdateSettings failed: %v", err)
	}
	if updatedSettings["free_daily_games_limit"] != "5" || updatedSettings["story_share_min_poker_win_ton"] != "1.250000000" {
		t.Fatalf("unexpected updated settings: %+v", updatedSettings)
	}
	newLimit := 4
	newMin := decimal.RequireFromString("0.75")
	updatedCfg, err := adminSvc.UpdateBotConfig(ctx, admin.BotConfigUpdateInput{
		FreeDailyGamesLimit:      &newLimit,
		StoryShareMinPokerWinTON: &newMin,
	})
	if err != nil {
		t.Fatalf("UpdateBotConfig failed: %v", err)
	}
	if updatedCfg.FreeDailyGamesLimit != 4 || updatedCfg.StoryShareMinPokerWinTON != "0.750000000" {
		t.Fatalf("unexpected updated bot config: %+v", updatedCfg)
	}

	pokerMgr := poker.NewManager(pool, walletSvc, poker.ManagerConfig{AppEnv: config.EnvDev}, logger)
	if err := pokerMgr.Start(ctx); err != nil {
		t.Fatalf("start poker manager: %v", err)
	}
	defer pokerMgr.Stop()
	tables, err := pokerMgr.ListTables(ctx, 0)
	if err != nil {
		t.Fatalf("list poker tables: %v", err)
	}
	var freeTableID int64
	for _, tbl := range tables {
		if tbl.IsFreeGame && tbl.Name == "Тренировка / Бесплатный стол" {
			freeTableID = tbl.ID
			break
		}
	}
	if freeTableID == 0 {
		t.Fatalf("expected seeded free training poker table")
	}
	if _, err := pokerMgr.Sit(ctx, freeTableID, u1Auth.User.ID, 0, decimal.RequireFromString("1000"), false); err != nil {
		t.Fatalf("sit free poker table: %v", err)
	}
	if _, err := pokerMgr.Stand(ctx, freeTableID, u1Auth.User.ID); err != nil {
		t.Fatalf("stand free poker table: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM transactions WHERE user_id = $1`, u1Auth.User.ID).Scan(&txCount); err != nil {
		t.Fatalf("recheck transactions: %v", err)
	}
	if txCount != 0 {
		t.Fatalf("expected ZERO transactions after free poker table sit/stand, got %d", txCount)
	}
}
