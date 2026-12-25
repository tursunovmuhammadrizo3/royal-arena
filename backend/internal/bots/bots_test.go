package bots

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/config"
	"pvp-platform/backend/internal/db"
	"pvp-platform/backend/internal/games/bura"
	"pvp-platform/backend/internal/games/checkers"
	"pvp-platform/backend/internal/games/chess"
	"pvp-platform/backend/internal/games/engine"
	"pvp-platform/backend/internal/games/poker"
	"pvp-platform/backend/internal/wallet"
)

func TestDefaultPersonasUniqueAndClean(t *testing.T) {
	personas := DefaultPersonas()
	if len(personas) != 100 {
		t.Fatalf("expected 100 personas, got %d", len(personas))
	}

	seen := make(map[string]struct{}, len(personas))
	for _, p := range personas {
		lower := strings.ToLower(p.Username)
		if lower == "" {
			t.Fatalf("empty persona username")
		}
		if _, dup := seen[lower]; dup {
			t.Fatalf("duplicate persona username: %s", p.Username)
		}
		seen[lower] = struct{}{}

		for _, forbidden := range []string{"bot", "test", "demo"} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("persona username %q contains forbidden word %q", p.Username, forbidden)
			}
		}
		if p.EloRating < 1080 || p.EloRating > 1740 {
			t.Fatalf("persona %s ELO %d out of range", p.Username, p.EloRating)
		}
		if p.MinThinkMs <= 0 || p.MaxThinkMs <= p.MinThinkMs {
			t.Fatalf("persona %s invalid think range %d..%d", p.Username, p.MinThinkMs, p.MaxThinkMs)
		}
		if len(p.PreferredGames) == 0 {
			t.Fatalf("persona %s has no preferred games", p.Username)
		}
	}
}

func TestGivebackEligibilityAndZeroDeficit(t *testing.T) {
	now := time.Now().UTC()
	settings := defaultBotSettings()
	basePool := PoolState{
		AvailableGivebackPool: decimal.RequireFromString("10.0"),
		RecoveryDebt:          decimal.Zero,
	}
	baseHuman := HumanProfile{
		UserID:          101,
		NetProfitVsBots: decimal.RequireFromString("-2.0"),
	}
	exposure := decimal.RequireFromString("1.0")

	if !isGivebackEligible(basePool, baseHuman, settings, exposure, now) {
		t.Fatalf("expected giveback eligible on baseline valid state")
	}

	debtPool := basePool
	debtPool.RecoveryDebt = decimal.RequireFromString("0.5")
	if isGivebackEligible(debtPool, baseHuman, settings, exposure, now) {
		t.Fatalf("expected giveback blocked when recovery_debt > 0")
	}

	tooLarge := decimal.RequireFromString("3.0")
	if isGivebackEligible(basePool, baseHuman, settings, tooLarge, now) {
		t.Fatalf("expected giveback blocked when exposure exceeds 25%% single giveback cap")
	}

	winnerHuman := baseHuman
	winnerHuman.NetProfitVsBots = decimal.RequireFromString("0.1")
	if isGivebackEligible(basePool, winnerHuman, settings, exposure, now) {
		t.Fatalf("expected giveback blocked when human net profit > 0")
	}

	recent := now.Add(-15 * time.Minute)
	cooldownHuman := baseHuman
	cooldownHuman.LastGivebackAt = &recent
	if isGivebackEligible(basePool, cooldownHuman, settings, exposure, now) {
		t.Fatalf("expected giveback blocked within 45m cooldown")
	}

	future := now.Add(2 * time.Hour)
	sharkHuman := baseHuman
	sharkHuman.SharkBlockedUntil = &future
	if isGivebackEligible(basePool, sharkHuman, settings, exposure, now) {
		t.Fatalf("expected giveback blocked for shark-blocked user")
	}
}

func TestChessCheckersBuraPokerAIEngines(t *testing.T) {
	chessView := chess.PlayerView{
		FEN:        "rnbqkbnr/pppppppp/8/8/4P3/8/PPPP1PPP/RNBQKBNR b KQkq - 0 1",
		YourColor:  "black",
		LegalMoves: []string{"e7e5", "c7c5"},
	}
	for _, mode := range []SkillMode{SkillApex, SkillStrong, SkillGiveback} {
		raw, err := ChooseChessMove(chessView, mode)
		if err != nil {
			t.Fatalf("chess AI failed in mode %s: %v", mode, err)
		}
		var out map[string]string
		if err := json.Unmarshal(raw, &out); err != nil || out["uci"] == "" {
			t.Fatalf("invalid chess move JSON in mode %s: %s", mode, string(raw))
		}
	}

	var board [8][8]int8
	board[5][0] = 1
	board[2][1] = -1
	checkersView := checkers.PlayerView{
		Board:  board,
		YouAre: "white",
		LegalMoves: []checkers.LegalMove{
			{From: [2]int{5, 0}, To: [2]int{4, 1}, Capture: false},
			{From: [2]int{5, 0}, To: [2]int{4, 1}, Capture: false},
		},
	}
	rawCheckers, err := ChooseCheckersMove(checkersView, SkillApex)
	if err != nil || !strings.Contains(string(rawCheckers), "from") {
		t.Fatalf("checkers AI failed: err=%v raw=%s", err, string(rawCheckers))
	}

	buraView := bura.PlayerView{
		Phase:     "attack",
		TrumpSuit: "H",
		Hand:      []string{"AS", "10S", "7C"},
		OwnPoints: 12,
	}
	rawBura, err := ChooseBuraMove(buraView, SkillApex)
	if err != nil || !strings.Contains(string(rawBura), "attack") {
		t.Fatalf("bura AI failed: err=%v raw=%s", err, string(rawBura))
	}

	pokerView := poker.TableView{
		BigBlind:   "0.10",
		CurrentBet: "0.20",
		MinRaise:   "0.20",
		PotTotal:   "0.50",
		Seats: []poker.SeatView{
			{
				SeatIndex: 0,
				Occupied:  true,
				UserID:    55,
				Stack:     "10.00",
				StreetBet: "0.10",
				HoleCards: []string{"AS", "KS"},
			},
		},
	}
	dec := ChoosePokerAction(pokerView, 55, SkillApex, 75)
	if dec.Action != "call" && dec.Action != "raise" {
		t.Fatalf("expected aggressive action with AKs, got %s", dec.Action)
	}
}

func TestPokerSeatViewHidesIsBot(t *testing.T) {
	seat := poker.SeatView{
		SeatIndex: 1,
		Occupied:  true,
		UserID:    99,
		Username:  "dmitry_k",
		IsBot:     true,
	}
	raw, err := json.Marshal(seat)
	if err != nil {
		t.Fatalf("marshal seat view: %v", err)
	}
	if strings.Contains(string(raw), "is_bot") {
		t.Fatalf("player-facing SeatView leaked is_bot: %s", string(raw))
	}
}

func TestSupervisedLoopSurvivesPanicAndContinues(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	var ticks atomic.Int32
	done := make(chan struct{})
	go runSupervised(ctx, logger, "panic_test_worker", 5*time.Millisecond, func(context.Context) error {
		n := ticks.Add(1)
		if n == 1 {
			panic("simulated crash")
		}
		if n == 2 {
			return context.DeadlineExceeded
		}
		close(done)
		cancel()
		return nil
	})

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("expected supervised loop to recover and complete 3 ticks, got %d", ticks.Load())
	}
	if ticks.Load() != 3 {
		t.Fatalf("expected 3 ticks, got %d", ticks.Load())
	}
}

func TestBuraDefendPhaseNeverDeclaresWin(t *testing.T) {
	view := bura.PlayerView{
		Phase:          "defend",
		TrumpSuit:      "H",
		Hand:           []string{"AS", "10C", "7D"},
		AttackCards:    []string{"KC"},
		OwnPoints:      33,
		CanDeclareBura: false,
	}
	raw, err := ChooseBuraMove(view, SkillApex)
	if err != nil {
		t.Fatalf("ChooseBuraMove failed: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if payload["action"] != "defend" {
		t.Fatalf("expected defend action in defend phase with >=31 points, got %s", string(raw))
	}
}

func TestPokerAIRespectsCanRaiseFalseAndFallback(t *testing.T) {
	view := poker.TableView{
		ID:            1,
		BigBlind:      "0.10",
		CurrentBet:    "0.50",
		MinRaise:      "0.20",
		ToCall:        "0.40",
		PotTotal:      "1.00",
		CurrentTurn:   55,
		HeroSeatIndex: 0,
		CanCheck:      false,
		CanRaise:      false,
		Seats: []poker.SeatView{
			{
				SeatIndex: 0,
				Occupied:  true,
				UserID:    55,
				Stack:     "5.00",
				StreetBet: "0.10",
				HoleCards: []string{"AS", "AH"},
			},
		},
	}
	dec := ChoosePokerAction(view, 55, SkillApex, 90)
	if dec.Action == "raise" {
		t.Fatalf("bot attempted raise when CanRaise=false: %+v", dec)
	}
	if dec.Action != "call" {
		t.Fatalf("expected call with AA when CanRaise=false, got %s", dec.Action)
	}

	checkView := view
	checkView.ToCall = "0.00"
	checkView.CanCheck = true
	fb := FallbackPokerAction(checkView, 55)
	if fb.Action != "check" {
		t.Fatalf("expected fallback check when CanCheck=true, got %s", fb.Action)
	}
}

func TestCheckersMultiCaptureMustContinue(t *testing.T) {
	forced := [2]int{4, 3}
	var board [8][8]int8
	board[4][3] = 1
	board[3][4] = -1
	board[5][0] = 1
	board[4][1] = -1
	view := checkers.PlayerView{
		Board:            board,
		YouAre:           "white",
		MustCapture:      true,
		ForcedPiece:      &forced,
		MustContinueFrom: &forced,
		LegalMoves: []checkers.LegalMove{
			{From: [2]int{5, 0}, To: [2]int{3, 2}, Capture: true},
			{From: [2]int{4, 3}, To: [2]int{2, 5}, Capture: true},
		},
	}
	raw, err := ChooseCheckersMoveWithBudget(view, SkillStrong, 200*time.Millisecond)
	if err != nil {
		t.Fatalf("ChooseCheckersMoveWithBudget failed: %v", err)
	}
	var mv struct {
		From []int `json:"from"`
		To   []int `json:"to"`
	}
	if err := json.Unmarshal(raw, &mv); err != nil {
		t.Fatalf("unmarshal move: %v", err)
	}
	if len(mv.From) != 2 || mv.From[0] != 4 || mv.From[1] != 3 {
		t.Fatalf("expected forced piece [4,3], got %v", mv.From)
	}
}

func TestChessSpecialPositionsAndBudgetFallback(t *testing.T) {
	cases := []struct {
		name string
		fen  string
	}{
		{name: "promotion", fen: "7k/P7/8/8/8/8/8/7K w - - 0 1"},
		{name: "en_passant", fen: "rnbqkbnr/ppp1pppp/8/3pP3/8/8/PPPP1PPP/RNBQKBNR w KQkq d6 0 2"},
		{name: "castling", fen: "r3k2r/pppppppp/8/8/8/8/PPPPPPPP/R3K2R w KQkq - 0 1"},
		{name: "check_evasion", fen: "4r2k/8/8/8/8/8/8/4K3 w - - 0 1"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			view := chess.PlayerView{FEN: tc.fen, YourColor: "white", WhiteTimeMs: 300000, BlackTimeMs: 300000}
			raw, err := ChooseChessMoveWithBudget(view, SkillApex, 150*time.Millisecond)
			if err != nil {
				t.Fatalf("chess AI failed on %s: %v", tc.name, err)
			}
			var out map[string]string
			if err := json.Unmarshal(raw, &out); err != nil || len(out["uci"]) < 4 {
				t.Fatalf("invalid move for %s: %s", tc.name, string(raw))
			}
		})
	}
}

func TestAllFourEnginesPlayBotVsBotWithoutStall(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	sched := NewScheduler(ctx, nil, nil, nil, nil, []BotRecord{
		{UserID: 1, Username: "alpha_one", PersonaTier: "strong", Aggression: 65, MinThinkMs: 1000, MaxThinkMs: 2000},
		{UserID: 2, Username: "beta_two", PersonaTier: "strong", Aggression: 70, MinThinkMs: 1000, MaxThinkMs: 2000},
	}, logger)
	defer sched.Stop()

	chessEng := chess.New()
	if err := chessEng.Init([]int64{1, 2}); err != nil {
		t.Fatalf("init chess: %v", err)
	}
	for step := 0; step < 30; step++ {
		turn := chessEng.CurrentTurn()
		if turn == 0 {
			break
		}
		view := chessEng.StateForPlayer(turn).(chess.PlayerView)
		raw, err := ChooseChessMoveWithBudget(view, SkillStrong, 100*time.Millisecond)
		if err != nil {
			t.Fatalf("chess move step %d error: %v", step, err)
		}
		res, err := chessEng.ApplyMove(turn, raw)
		if err != nil {
			fb, fbErr := FallbackChessMove(view)
			if fbErr != nil {
				t.Fatalf("chess fallback failed: %v", fbErr)
			}
			res, err = chessEng.ApplyMove(turn, fb)
			if err != nil {
				t.Fatalf("chess move rejected step %d: %v", step, err)
			}
		}
		sched.recordBotMove()
		if res.Finished {
			break
		}
	}

	checkersEng := checkers.New()
	if err := checkersEng.Init([]int64{1, 2}); err != nil {
		t.Fatalf("init checkers: %v", err)
	}
	for step := 0; step < 40; step++ {
		turn := checkersEng.CurrentTurn()
		if turn == 0 {
			break
		}
		view := checkersEng.StateForPlayer(turn).(checkers.PlayerView)
		raw, err := ChooseCheckersMoveWithBudget(view, SkillStrong, 100*time.Millisecond)
		if err != nil {
			t.Fatalf("checkers move step %d error: %v", step, err)
		}
		res, err := checkersEng.ApplyMove(turn, raw)
		if err != nil {
			t.Fatalf("checkers move rejected step %d payload=%s err=%v", step, string(raw), err)
		}
		sched.recordBotMove()
		if res.Finished {
			break
		}
	}

	buraEng := bura.New()
	if err := buraEng.Init([]int64{1, 2}); err != nil {
		t.Fatalf("init bura: %v", err)
	}
	buraFinished := false
	for step := 0; step < 120; step++ {
		turn := buraEng.CurrentTurn()
		if turn == 0 {
			buraFinished = true
			break
		}
		view := buraEng.StateForPlayer(turn).(bura.PlayerView)
		raw, err := ChooseBuraMove(view, SkillApex)
		if err != nil {
			t.Fatalf("bura move step %d error: %v", step, err)
		}
		res, err := buraEng.ApplyMove(turn, raw)
		if err != nil {
			t.Fatalf("bura move rejected step %d phase=%s payload=%s err=%v", step, view.Phase, string(raw), err)
		}
		sched.recordBotMove()
		if res.Finished {
			buraFinished = true
			break
		}
	}
	if !buraFinished {
		t.Fatalf("bura bot-vs-bot match did not finish within 120 actions")
	}

	pm := poker.NewManager(nil, nil, poker.ManagerConfig{AppEnv: config.EnvDev}, logger)
	defer pm.Stop()
	if err := pm.ReloadTable(ctx, 1); err == nil {
		t.Fatalf("expected error without pool")
	}
	pokerView := poker.TableView{
		ID:            1,
		BigBlind:      "0.10",
		CurrentBet:    "0.10",
		MinRaise:      "0.10",
		PotTotal:      "0.15",
		CurrentTurn:   1,
		HeroSeatIndex: 0,
		CanCheck:      false,
		CanRaise:      true,
		MinRaiseTotal: "0.20",
		MaxRaiseTotal: "5.00",
		ToCall:        "0.05",
		Seats: []poker.SeatView{
			{SeatIndex: 0, Occupied: true, UserID: 1, Stack: "5.00", StreetBet: "0.05", InHand: true, HoleCards: []string{"QS", "QH"}},
			{SeatIndex: 1, Occupied: true, UserID: 2, Stack: "5.00", StreetBet: "0.10", InHand: true, HoleCards: []string{"7C", "2D"}},
		},
	}
	dec := ChoosePokerAction(pokerView, 1, SkillApex, 75)
	if dec.Action != "call" && dec.Action != "raise" && dec.Action != "fold" {
		t.Fatalf("unexpected poker action: %s", dec.Action)
	}
	sched.recordBotMove()

	health := sched.HealthSnapshot()
	if health.LastBotMoveAt == nil || health.MovesLast5m == 0 {
		t.Fatalf("expected health snapshot updated after bot moves, got %+v", health)
	}
}

func TestRecoverOrphanedStateAndWatchdogIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL or DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect db: %v", err)
	}
	defer pool.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := db.MigrateEmbedded(ctx, pool, logger); err != nil {
		t.Fatalf("migrate db: %v", err)
	}

	botRecords, err := NewSeeder(pool, logger).Seed(ctx)
	if err != nil {
		t.Fatalf("seed bots: %v", err)
	}
	if len(botRecords) < 4 {
		t.Fatalf("expected at least 4 bots seeded, got %d", len(botRecords))
	}

	var gameID int16
	if err := pool.QueryRow(ctx, `SELECT id FROM games WHERE code = 'bura'`).Scan(&gameID); err != nil {
		t.Fatalf("query bura game id: %v", err)
	}

	var orphanMatchID int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO matches (game_id, stake_amount, status, is_private, is_bot_only, game_state)
		VALUES ($1, 0.50, 'active', FALSE, TRUE, '{}'::jsonb)
		RETURNING id
	`, gameID).Scan(&orphanMatchID); err != nil {
		t.Fatalf("insert orphan active match: %v", err)
	}
	var orphanWaitingID int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO matches (game_id, stake_amount, status, is_private, is_bot_only, game_state, created_at)
		VALUES ($1, 0.25, 'waiting', FALSE, FALSE, '{}'::jsonb, NOW() - INTERVAL '5 minutes')
		RETURNING id
	`, gameID).Scan(&orphanWaitingID); err != nil {
		t.Fatalf("insert orphan waiting table: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO match_players (match_id, user_id, bet_amount, seat) VALUES ($1, $2, 0, 0)`, orphanWaitingID, botRecords[0].UserID); err != nil {
		t.Fatalf("insert orphan waiting player: %v", err)
	}

	if _, err := pool.Exec(ctx, `UPDATE bot_pool_state SET available_giveback_pool = 1.0, reserved_giveback_pool = 0.5 WHERE id = 1`); err != nil {
		t.Fatalf("seed bot_pool_state: %v", err)
	}

	walletSvc := wallet.NewService(pool)
	mm := engine.NewMatchManager(pool, walletSvc, engine.Config{AppEnv: config.EnvProd}, logger)
	mm.RegisterGame(chess.New)
	mm.RegisterGame(checkers.New)
	mm.RegisterGame(bura.New)
	pm := poker.NewManager(pool, walletSvc, poker.ManagerConfig{AppEnv: config.EnvProd}, logger)
	gov := NewGovernor(pool)
	sched := NewScheduler(ctx, pool, gov, mm, pm, botRecords, logger)

	res, err := sched.RecoverOrphanedState(ctx)
	if err != nil {
		t.Fatalf("RecoverOrphanedState failed: %v", err)
	}
	if res.CleanedMatches < 2 {
		t.Fatalf("expected >=2 cleaned matches, got %d", res.CleanedMatches)
	}

	var status1, status2 string
	_ = pool.QueryRow(ctx, `SELECT status FROM matches WHERE id = $1`, orphanMatchID).Scan(&status1)
	_ = pool.QueryRow(ctx, `SELECT status FROM matches WHERE id = $1`, orphanWaitingID).Scan(&status2)
	if status1 != "canceled" || status2 != "canceled" {
		t.Fatalf("expected both orphan matches canceled, got %s and %s", status1, status2)
	}

	ps, err := gov.GetPoolState(ctx)
	if err != nil {
		t.Fatalf("GetPoolState: %v", err)
	}
	if !ps.ReservedGivebackPool.IsZero() {
		t.Fatalf("expected reserved_giveback_pool released to 0, got %s", ps.ReservedGivebackPool)
	}

	sched.reconcileAmbientMatches(ctx)
	sched.runWatchdogAt(ctx, time.Now().UTC().Add(30*time.Second))
	sched.runWatchdogAt(ctx, time.Now().UTC().Add(45*time.Second))
	mm.Stop()
	pm.Stop()
	sched.Stop()
}
