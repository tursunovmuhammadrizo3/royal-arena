package tournament

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/auth"
	"pvp-platform/backend/internal/config"
	"pvp-platform/backend/internal/db"
	"pvp-platform/backend/internal/games/bura"
	"pvp-platform/backend/internal/games/checkers"
	"pvp-platform/backend/internal/games/chess"
	"pvp-platform/backend/internal/games/engine"
	"pvp-platform/backend/internal/games/poker"
	"pvp-platform/backend/internal/wallet"
)

func TestNextPowerOfTwo(t *testing.T) {
	cases := []struct {
		in   int
		want int
	}{
		{2, 2},
		{3, 4},
		{4, 4},
		{5, 8},
		{8, 8},
		{9, 16},
	}
	for _, tc := range cases {
		if got := nextPowerOfTwo(tc.in); got != tc.want {
			t.Fatalf("nextPowerOfTwo(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestDefaultCheckInterval(t *testing.T) {
	if defaultCheckInterval != 15*time.Second {
		t.Fatalf("expected defaultCheckInterval 15s, got %s", defaultCheckInterval)
	}
}

func TestBuildBracketWithByes(t *testing.T) {
	b2, err := buildBracket([]int64{1, 2})
	if err != nil {
		t.Fatalf("buildBracket(2): %v", err)
	}
	if b2.Size != 2 || b2.TotalRounds != 1 || len(b2.Rounds[0]) != 1 {
		t.Fatalf("unexpected 2-player bracket: %+v", b2)
	}
	if ready := findReadySlots(b2); len(ready) != 1 {
		t.Fatalf("expected 1 ready match for 2 players, got %d", len(ready))
	}

	b3, err := buildBracket([]int64{1, 2, 3})
	if err != nil {
		t.Fatalf("buildBracket(3): %v", err)
	}
	if b3.Size != 4 || b3.TotalRounds != 2 {
		t.Fatalf("unexpected 3-player bracket: %+v", b3)
	}
	if !b3.Rounds[0][0].IsBye || b3.Rounds[0][0].Status != slotFinished {
		t.Fatalf("expected slot 0 bye finished: %+v", b3.Rounds[0][0])
	}
	if b3.Rounds[1][0].Player1 != b3.Rounds[0][0].WinnerID {
		t.Fatalf("expected bye winner auto-advanced to round 2")
	}
	if ready := findReadySlots(b3); len(ready) != 1 || ready[0].round != 0 || ready[0].slot != 1 {
		t.Fatalf("expected only round 1 slot 1 ready, got %+v", ready)
	}

	b5, err := buildBracket([]int64{10, 20, 30, 40, 50})
	if err != nil {
		t.Fatalf("buildBracket(5): %v", err)
	}
	if b5.Size != 8 || b5.TotalRounds != 3 {
		t.Fatalf("unexpected 5-player bracket: %+v", b5)
	}
	ready5 := findReadySlots(b5)
	if len(ready5) != 2 {
		t.Fatalf("expected 2 ready matches (round 1 slot 3 and round 2 slot 0), got %+v", ready5)
	}
	for _, slot := range b5.Rounds[0] {
		if slot.IsBye && slot.Player1 == 0 {
			t.Fatalf("unexpected empty BYE-vs-BYE slot: %+v", slot)
		}
	}

	b6, err := buildBracket([]int64{1, 2, 3, 4, 5, 6})
	if err != nil {
		t.Fatalf("buildBracket(6): %v", err)
	}
	if ready6 := findReadySlots(b6); len(ready6) != 3 {
		t.Fatalf("expected 3 ready matches for 6 players, got %+v", ready6)
	}

	b7, err := buildBracket([]int64{1, 2, 3, 4, 5, 6, 7})
	if err != nil {
		t.Fatalf("buildBracket(7): %v", err)
	}
	if ready7 := findReadySlots(b7); len(ready7) != 3 {
		t.Fatalf("expected 3 ready matches for 7 players, got %+v", ready7)
	}
}

func TestIsSlotReady(t *testing.T) {
	if !isSlotReady(BracketMatch{Status: slotPending, MatchID: 0, Player1: 1, Player2: 2}) {
		t.Fatalf("expected pending slot with 2 players to be ready")
	}
	if isSlotReady(BracketMatch{Status: slotActive, MatchID: 0, Player1: 1, Player2: 2}) {
		t.Fatalf("expected active slot not ready")
	}
	if isSlotReady(BracketMatch{Status: slotPending, MatchID: 99, Player1: 1, Player2: 2}) {
		t.Fatalf("expected slot with match id not ready")
	}
	if isSlotReady(BracketMatch{Status: slotPending, MatchID: 0, Player1: 1}) {
		t.Fatalf("expected slot with missing player not ready")
	}
}

func TestCalculatePrizes(t *testing.T) {
	p2 := calculatePrizes(decimal.RequireFromString("20.000000000"), decimal.RequireFromString("6.00"), 2)
	if p2.Commission.StringFixed(9) != "1.200000000" ||
		p2.FirstPrize.StringFixed(9) != "18.800000000" ||
		p2.SecondPrize.StringFixed(9) != "0.000000000" {
		t.Fatalf("unexpected 2-player prizes: %+v", p2)
	}

	p4 := calculatePrizes(decimal.RequireFromString("100.000000000"), decimal.RequireFromString("6.00"), 4)
	if p4.Commission.StringFixed(9) != "6.000000000" ||
		p4.FirstPrize.StringFixed(9) != "65.800000000" ||
		p4.SecondPrize.StringFixed(9) != "28.200000000" {
		t.Fatalf("unexpected 4-player prizes: %+v", p4)
	}

	pool := decimal.RequireFromString("10.000000001")
	pOdd := calculatePrizes(pool, decimal.RequireFromString("6.00"), 4)
	if !pOdd.Commission.Add(pOdd.FirstPrize).Add(pOdd.SecondPrize).Equal(pool) {
		t.Fatalf("prize sum mismatch: %+v", pOdd)
	}
}

func TestTournamentIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL or DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := db.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	defer pool.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := db.Migrate(ctx, pool, "../../migrations", logger); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}

	walletSvc := wallet.NewService(pool)
	matchMgr := engine.NewMatchManager(pool, walletSvc, engine.Config{
		AppEnv:          config.EnvDev,
		TurnTimeout:     30 * time.Second,
		DisconnectGrace: 30 * time.Second,
	}, logger)
	defer matchMgr.Stop()
	matchMgr.RegisterGame(checkers.New)
	matchMgr.RegisterGame(bura.New)
	matchMgr.RegisterGame(chess.New)
	matchMgr.RegisterGame(poker.New)

	svc := NewService(pool, walletSvc, matchMgr, 15*time.Second, logger)
	matchMgr.SetOnMatchFinished(svc.OnMatchFinished)

	var users []int64
	var tournaments []int64
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanCancel()
		for _, tid := range tournaments {
			_, _ = pool.Exec(cleanCtx, "DELETE FROM matches WHERE tournament_id = $1", tid)
			_, _ = pool.Exec(cleanCtx, "DELETE FROM tournaments WHERE id = $1", tid)
		}
		for _, uid := range users {
			_, _ = pool.Exec(cleanCtx, "DELETE FROM transactions WHERE user_id = $1", uid)
			_, _ = pool.Exec(cleanCtx, "DELETE FROM wallets WHERE user_id = $1", uid)
			_, _ = pool.Exec(cleanCtx, "DELETE FROM users WHERE id = $1", uid)
		}
	})

	createFundedUser := func(amount string) int64 {
		var uid int64
		publicCode, err := auth.GeneratePublicCode()
		if err != nil {
			t.Fatalf("generate public code: %v", err)
		}
		if err := pool.QueryRow(ctx, "INSERT INTO users (public_code, role) VALUES ($1, 'player') RETURNING id", publicCode).Scan(&uid); err != nil {
			t.Fatalf("insert user: %v", err)
		}
		if _, err := pool.Exec(ctx, "INSERT INTO wallets (user_id, balance) VALUES ($1, $2)", uid, amount); err != nil {
			t.Fatalf("insert wallet: %v", err)
		}
		users = append(users, uid)
		return uid
	}

	u1 := createFundedUser("100")
	u2 := createFundedUser("100")
	u3 := createFundedUser("100")
	u4 := createFundedUser("100")

	var pokerGameID int16
	var pokerCommStr string
	if err := pool.QueryRow(ctx, "SELECT id, commission_pct::text FROM games WHERE code = 'poker' AND is_active = TRUE").Scan(&pokerGameID, &pokerCommStr); err != nil {
		t.Fatalf("query poker game id: %v", err)
	}
	expectedPrizes := calculatePrizes(decimal.RequireFromString("40"), decimal.RequireFromString(pokerCommStr), 4)

	var tID int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO tournaments (game_id, title, entry_fee, prize_pool, max_players, status, starts_at, bracket_data)
		VALUES ($1, 'Poker 4-Max Test', 10, 0, 4, 'scheduled', $2, '{"players":[]}'::jsonb)
		RETURNING id
	`, pokerGameID, time.Now().UTC().Add(time.Hour)).Scan(&tID); err != nil {
		t.Fatalf("insert tournament: %v", err)
	}
	tournaments = append(tournaments, tID)

	if _, err := svc.JoinTournament(ctx, tID, u1); err != nil {
		t.Fatalf("u1 join: %v", err)
	}
	if _, err := svc.JoinTournament(ctx, tID, u1); !errors.Is(err, ErrAlreadyJoined) {
		t.Fatalf("expected ErrAlreadyJoined, got %v", err)
	}
	if _, err := svc.JoinTournament(ctx, tID, u2); err != nil {
		t.Fatalf("u2 join: %v", err)
	}
	if _, err := svc.JoinTournament(ctx, tID, u3); err != nil {
		t.Fatalf("u3 join: %v", err)
	}
	started, err := svc.JoinTournament(ctx, tID, u4)
	if err != nil {
		t.Fatalf("u4 join: %v", err)
	}
	if started.Status != statusActive {
		t.Fatalf("expected instant start to status active when full, got %q", started.Status)
	}
	if len(started.BracketData.Rounds) != 2 {
		t.Fatalf("expected 2 rounds in 4-player bracket, got %+v", started.BracketData)
	}

	var seededCount int64
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM tournament_participants WHERE tournament_id = $1 AND seed > 0", tID).Scan(&seededCount); err != nil {
		t.Fatalf("count seeded participants: %v", err)
	}
	if seededCount != 4 {
		t.Fatalf("expected 4 seeded participants, got %d", seededCount)
	}

	slot0 := started.BracketData.Rounds[0][0]
	slot1 := started.BracketData.Rounds[0][1]
	if slot0.MatchID == 0 || slot1.MatchID == 0 {
		t.Fatalf("expected round 1 matches launched: slot0=%+v slot1=%+v", slot0, slot1)
	}

	var roundNum, slotNum int
	if err := pool.QueryRow(ctx, "SELECT tournament_round, tournament_slot FROM matches WHERE id = $1", slot0.MatchID).Scan(&roundNum, &slotNum); err != nil {
		t.Fatalf("query match round/slot: %v", err)
	}
	if roundNum != 1 || slotNum != 0 {
		t.Fatalf("expected round=1 slot=0, got round=%d slot=%d", roundNum, slotNum)
	}

	if err := svc.advanceBracket(ctx, slot0.MatchID, engine.Result{Finished: true, IsDraw: true}); err != nil {
		t.Fatalf("draw rematch: %v", err)
	}
	afterDraw, err := svc.GetTournament(ctx, tID)
	if err != nil {
		t.Fatalf("get after draw: %v", err)
	}
	rematchSlot := afterDraw.BracketData.Rounds[0][0]
	if rematchSlot.MatchID == 0 || rematchSlot.MatchID == slot0.MatchID {
		t.Fatalf("expected new rematch match id, old=%d new=%d", slot0.MatchID, rematchSlot.MatchID)
	}

	if err := svc.advanceBracket(ctx, rematchSlot.MatchID, engine.Result{Finished: true, WinnerID: rematchSlot.Player1}); err != nil {
		t.Fatalf("advance rematch: %v", err)
	}
	if err := svc.advanceBracket(ctx, slot1.MatchID, engine.Result{Finished: true, WinnerID: slot1.Player2}); err != nil {
		t.Fatalf("advance slot 1: %v", err)
	}

	beforeFinal, err := svc.GetTournament(ctx, tID)
	if err != nil {
		t.Fatalf("get before final: %v", err)
	}
	finalSlot := beforeFinal.BracketData.Rounds[1][0]
	if finalSlot.MatchID == 0 {
		t.Fatalf("expected final match launched, got %+v", finalSlot)
	}

	if err := svc.advanceBracket(ctx, finalSlot.MatchID, engine.Result{Finished: true, WinnerID: finalSlot.Player1}); err != nil {
		t.Fatalf("advance final: %v", err)
	}
	finished, err := svc.GetTournament(ctx, tID)
	if err != nil {
		t.Fatalf("get finished tournament: %v", err)
	}
	if finished.Status != statusFinished || finished.BracketData.ChampionID != finalSlot.Player1 || finished.BracketData.RunnerUpID != finalSlot.Player2 {
		t.Fatalf("unexpected finished tournament: %+v", finished)
	}

	var eliminatedCount int64
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM tournament_participants WHERE tournament_id = $1 AND eliminated = TRUE", tID).Scan(&eliminatedCount); err != nil {
		t.Fatalf("count eliminated participants: %v", err)
	}
	if eliminatedCount != 3 {
		t.Fatalf("expected 3 eliminated participants, got %d", eliminatedCount)
	}

	var champBal, runnerBal string
	if err := pool.QueryRow(ctx, "SELECT balance::text FROM wallets WHERE user_id = $1", finished.BracketData.ChampionID).Scan(&champBal); err != nil {
		t.Fatalf("query champion balance: %v", err)
	}
	if err := pool.QueryRow(ctx, "SELECT balance::text FROM wallets WHERE user_id = $1", finished.BracketData.RunnerUpID).Scan(&runnerBal); err != nil {
		t.Fatalf("query runner balance: %v", err)
	}
	wantChamp := decimal.RequireFromString("90").Add(expectedPrizes.FirstPrize).StringFixed(9)
	wantRunner := decimal.RequireFromString("90").Add(expectedPrizes.SecondPrize).StringFixed(9)
	if decimal.RequireFromString(champBal).StringFixed(9) != wantChamp {
		t.Fatalf("expected champion balance %s, got %s", wantChamp, champBal)
	}
	if decimal.RequireFromString(runnerBal).StringFixed(9) != wantRunner {
		t.Fatalf("expected runner-up balance %s, got %s", wantRunner, runnerBal)
	}

	cancelUser := createFundedUser("50")
	var cancelTID int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO tournaments (game_id, title, entry_fee, prize_pool, max_players, status, starts_at, bracket_data)
		VALUES ($1, 'Cancel Test', 15, 0, 4, 'scheduled', $2, '{"players":[]}'::jsonb)
		RETURNING id
	`, pokerGameID, time.Now().UTC().Add(time.Minute)).Scan(&cancelTID); err != nil {
		t.Fatalf("insert cancel tournament: %v", err)
	}
	tournaments = append(tournaments, cancelTID)

	if _, err := svc.JoinTournament(ctx, cancelTID, cancelUser); err != nil {
		t.Fatalf("cancelUser join: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE tournaments SET starts_at = NOW() - INTERVAL '1 second' WHERE id = $1", cancelTID); err != nil {
		t.Fatalf("backdate cancel tournament: %v", err)
	}
	if err := svc.ProcessDueTournaments(ctx); err != nil {
		t.Fatalf("process due tournaments: %v", err)
	}
	canceled, err := svc.GetTournament(ctx, cancelTID)
	if err != nil {
		t.Fatalf("get canceled tournament: %v", err)
	}
	if canceled.Status != statusCanceled || canceled.PrizePool != "0.000000000" {
		t.Fatalf("expected canceled with 0 pool, got %+v", canceled)
	}
	var refundedBal, refundedLocked string
	if err := pool.QueryRow(ctx, "SELECT balance::text, locked_balance::text FROM wallets WHERE user_id = $1", cancelUser).Scan(&refundedBal, &refundedLocked); err != nil {
		t.Fatalf("query refunded wallet: %v", err)
	}
	if decimal.RequireFromString(refundedBal).StringFixed(9) != "50.000000000" || decimal.RequireFromString(refundedLocked).StringFixed(9) != "0.000000000" {
		t.Fatalf("expected refunded balance=50 locked=0, got bal=%s locked=%s", refundedBal, refundedLocked)
	}
}
