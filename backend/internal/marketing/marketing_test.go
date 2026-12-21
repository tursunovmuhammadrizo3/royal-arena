package marketing

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/auth"
	"pvp-platform/backend/internal/config"
	"pvp-platform/backend/internal/db"
	"pvp-platform/backend/internal/ton"
	"pvp-platform/backend/internal/wallet"
)

func TestCalculatePercentAmount(t *testing.T) {
	got := calculatePercentAmount(decimal.RequireFromString("10.000000000"), decimal.RequireFromString("2.0"))
	if !got.Equal(decimal.RequireFromString("0.2")) {
		t.Fatalf("expected 0.2, got %s", got)
	}

	tiny := calculatePercentAmount(decimal.RequireFromString("0.000000001"), decimal.RequireFromString("2.0"))
	if !tiny.Equal(decimal.Zero) {
		t.Fatalf("expected 0 for dust rounding, got %s", tiny)
	}

	if zero := calculatePercentAmount(decimal.RequireFromString("100"), decimal.Zero); !zero.Equal(decimal.Zero) {
		t.Fatalf("expected 0 when pct is 0, got %s", zero)
	}
}

func TestCalculateCashback(t *testing.T) {
	pct := decimal.RequireFromString("1.0")

	if got := calculateCashback(decimal.RequireFromString("-50.000000000"), pct); !got.Equal(decimal.RequireFromString("0.5")) {
		t.Fatalf("expected 0.5 cashback for -50 net loss, got %s", got)
	}
	if got := calculateCashback(decimal.Zero, pct); !got.Equal(decimal.Zero) {
		t.Fatalf("expected 0 cashback for break-even, got %s", got)
	}
	if got := calculateCashback(decimal.RequireFromString("25.000000000"), pct); !got.Equal(decimal.Zero) {
		t.Fatalf("expected 0 cashback for positive net result, got %s", got)
	}
}

func TestCompletedWeekBounds(t *testing.T) {
	monday := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	start, end := completedWeekBounds(monday)
	wantStart := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	wantEnd := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	if !start.Equal(wantStart) || !end.Equal(wantEnd) {
		t.Fatalf("monday bounds mismatch: got [%s, %s), want [%s, %s)", start, end, wantStart, wantEnd)
	}

	wednesday := time.Date(2026, 12, 23, 15, 30, 0, 0, time.UTC)
	start, end = completedWeekBounds(wednesday)
	if !start.Equal(wantStart) || !end.Equal(wantEnd) {
		t.Fatalf("wednesday bounds mismatch: got [%s, %s), want [%s, %s)", start, end, wantStart, wantEnd)
	}

	sunday := time.Date(2026, 12, 20, 23, 59, 59, 0, time.UTC)
	start, end = completedWeekBounds(sunday)
	wantSunStart := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	wantSunEnd := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	if !start.Equal(wantSunStart) || !end.Equal(wantSunEnd) {
		t.Fatalf("sunday bounds mismatch: got [%s, %s), want [%s, %s)", start, end, wantSunStart, wantSunEnd)
	}
}

func TestCurrentWeekBounds(t *testing.T) {
	monday := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	start, end := currentWeekBounds(monday)
	wantStart := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	wantEnd := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	if !start.Equal(wantStart) || !end.Equal(wantEnd) {
		t.Fatalf("monday current bounds mismatch: got [%s, %s), want [%s, %s)", start, end, wantStart, wantEnd)
	}

	sunday := time.Date(2026, 12, 20, 23, 59, 59, 0, time.UTC)
	start, end = currentWeekBounds(sunday)
	wantSunStart := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	wantSunEnd := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	if !start.Equal(wantSunStart) || !end.Equal(wantSunEnd) {
		t.Fatalf("sunday current bounds mismatch: got [%s, %s), want [%s, %s)", start, end, wantSunStart, wantSunEnd)
	}
}

func TestFormatReferralIdempotencyKey(t *testing.T) {
	if got := formatReferralIdempotencyKey(42); got != "ref_42" {
		t.Fatalf("expected ref_42, got %q", got)
	}
	if got := formatReferralIdempotencyKey(0); got != "" {
		t.Fatalf("expected empty key for 0, got %q", got)
	}
	if got := formatReferralIdempotencyKey(-5); got != "" {
		t.Fatalf("expected empty key for negative id, got %q", got)
	}
}

func TestMarketingIntegration(t *testing.T) {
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

	createUser := func(referrerID *int64, isBot bool) int64 {
		var id int64
		publicCode, err := auth.GeneratePublicCode()
		if err != nil {
			t.Fatalf("generate public code: %v", err)
		}
		if err := pool.QueryRow(ctx, "INSERT INTO users (public_code, referrer_id, role, is_bot) VALUES ($1, $2, 'player', $3) RETURNING id", publicCode, referrerID, isBot).Scan(&id); err != nil {
			t.Fatalf("insert user: %v", err)
		}
		if _, err := pool.Exec(ctx, "INSERT INTO wallets (user_id) VALUES ($1)", id); err != nil {
			t.Fatalf("insert wallet: %v", err)
		}
		return id
	}

	referrerID := createUser(nil, false)
	depositorID := createUser(&referrerID, false)
	idleInviteID := createUser(&referrerID, false)
	winnerID := createUser(nil, false)
	pokerOnlyID := createUser(nil, false)
	botID := createUser(&referrerID, true)

	userIDs := []int64{referrerID, depositorID, idleInviteID, winnerID, pokerOnlyID, botID}

	var tableID int64
	tableName := fmt.Sprintf("Marketing Test Table %d", time.Now().UnixNano())
	if err := pool.QueryRow(ctx, `
		INSERT INTO poker_tables (name, max_seats, small_blind, big_blind, min_buy_in, max_buy_in)
		VALUES ($1, 5, 0.02, 0.05, 1.0, 5.0)
		RETURNING id
	`, tableName).Scan(&tableID); err != nil {
		t.Fatalf("insert poker table: %v", err)
	}

	var matchIDs []int64
	var handIDs []int64
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanCancel()
		for _, id := range handIDs {
			_, _ = pool.Exec(cleanCtx, "DELETE FROM poker_hands WHERE id = $1", id)
		}
		_, _ = pool.Exec(cleanCtx, "DELETE FROM poker_tables WHERE id = $1", tableID)
		for _, id := range matchIDs {
			_, _ = pool.Exec(cleanCtx, "DELETE FROM matches WHERE id = $1", id)
		}
		for _, uid := range userIDs {
			_, _ = pool.Exec(cleanCtx, "DELETE FROM cashback_logs WHERE user_id = $1", uid)
			_, _ = pool.Exec(cleanCtx, "DELETE FROM transactions WHERE user_id = $1", uid)
			_, _ = pool.Exec(cleanCtx, "DELETE FROM crypto_transfers WHERE user_id = $1", uid)
			_, _ = pool.Exec(cleanCtx, "DELETE FROM wallets WHERE user_id = $1", uid)
			_, _ = pool.Exec(cleanCtx, "DELETE FROM users WHERE id = $1", uid)
		}
	})

	walletSvc := wallet.NewService(pool)
	marketingSvc := NewService(pool, walletSvc, logger)
	marketingSvc.SetBotUsername("test_pvp_bot")
	fixedNow := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	marketingSvc.now = func() time.Time { return fixedNow }

	tonSvc := ton.NewService(pool, walletSvc, nil, nil, ton.Config{
		AppEnv:           config.EnvDev,
		Network:          "testnet",
		HotWalletAddress: "EQHotTest",
	}, marketingSvc.OnDepositConfirmed, logger)

	devTransferID, err := tonSvc.DevDeposit(ctx, depositorID, decimal.RequireFromString("10"))
	if err != nil {
		t.Fatalf("dev deposit failed: %v", err)
	}
	if err := marketingSvc.ProcessDepositReferral(ctx, depositorID, decimal.RequireFromString("10"), devTransferID); err != nil {
		t.Fatalf("duplicate referral process failed: %v", err)
	}

	txHash := fmt.Sprintf("real_dep_%d", time.Now().UnixNano())
	ok, err := tonSvc.ProcessIncomingDeposit(ctx, ton.IncomingTransaction{
		Hash:      txHash,
		Source:    "EQSource",
		ValueNano: "5000000000",
		Memo:      fmt.Sprintf("dep_%d", depositorID),
	})
	if err != nil || !ok {
		t.Fatalf("incoming deposit failed: ok=%v err=%v", ok, err)
	}

	var refKey string
	if err := pool.QueryRow(ctx, "SELECT COALESCE(idempotency_key, '') FROM transactions WHERE user_id = $1 AND type = 'referral' AND reference_id = $2", referrerID, devTransferID).Scan(&refKey); err != nil {
		t.Fatalf("query referral tx: %v", err)
	}
	wantKey := fmt.Sprintf("ref_%d", devTransferID)
	if refKey != wantKey {
		t.Fatalf("expected idempotency_key %q, got %q", wantKey, refKey)
	}

	stats, err := marketingSvc.GetReferralStats(ctx, referrerID)
	if err != nil {
		t.Fatalf("get referral stats: %v", err)
	}
	var referrerCode string
	if err := pool.QueryRow(ctx, "SELECT public_code FROM users WHERE id = $1", referrerID).Scan(&referrerCode); err != nil {
		t.Fatalf("query referrer public code: %v", err)
	}
	wantLink := fmt.Sprintf("https://t.me/test_pvp_bot?startapp=ref_%s", referrerCode)
	if stats.ReferralLink != wantLink {
		t.Fatalf("expected referral_link %q, got %q", wantLink, stats.ReferralLink)
	}
	if stats.InvitedCount != 2 || stats.ActiveDepositors != 1 {
		t.Fatalf("expected invited=2 active_depositors=1, got invited=%d active=%d", stats.InvitedCount, stats.ActiveDepositors)
	}
	if stats.TotalEarned != "0.300000000" {
		t.Fatalf("expected total_earned 0.300000000, got %s", stats.TotalEarned)
	}
	invites, err := marketingSvc.ListReferralInvites(ctx, referrerID, 20, 0)
	if err != nil {
		t.Fatalf("list referral invites: %v", err)
	}
	if invites.Total != 2 || len(invites.Items) != 2 {
		t.Fatalf("expected 2 real referral invites, got total=%d items=%d", invites.Total, len(invites.Items))
	}
	depositedInvites := 0
	for _, invite := range invites.Items {
		if invite.HasDeposited {
			depositedInvites++
		}
	}
	if depositedInvites != 1 {
		t.Fatalf("expected 1 depositor in referral list, got %d", depositedInvites)
	}

	var gameID int16
	if err := pool.QueryRow(ctx, "SELECT id FROM games WHERE code = 'checkers'").Scan(&gameID); err != nil {
		t.Fatalf("query game id: %v", err)
	}

	prevWeekTs := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	currWeekTs := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

	insertMatch := func(finishedAt time.Time, p1 int64, b1 string, pay1 string, p2 int64, b2 string, pay2 string) {
		var mID int64
		if err := pool.QueryRow(ctx, `
			INSERT INTO matches (game_id, stake_amount, status, finished_at)
			VALUES ($1, 10, 'finished', $2)
			RETURNING id
		`, gameID, finishedAt).Scan(&mID); err != nil {
			t.Fatalf("insert match: %v", err)
		}
		matchIDs = append(matchIDs, mID)
		if _, err := pool.Exec(ctx, "INSERT INTO match_players (match_id, user_id, bet_amount, payout_amount) VALUES ($1, $2, $3, $4), ($1, $5, $6, $7)", mID, p1, b1, pay1, p2, b2, pay2); err != nil {
			t.Fatalf("insert match players: %v", err)
		}
	}

	insertPokerHand := func(finishedAt time.Time, handNum int64, entries [][2]string, uids []int64) {
		var hID int64
		if err := pool.QueryRow(ctx, `
			INSERT INTO poker_hands (table_id, hand_number, pot_total, rake_amount, rng_seed_hash, finished_at)
			VALUES ($1, $2, 100, 0, 'seed', $3)
			RETURNING id
		`, tableID, handNum, finishedAt).Scan(&hID); err != nil {
			t.Fatalf("insert poker hand: %v", err)
		}
		handIDs = append(handIDs, hID)
		for i, uid := range uids {
			if _, err := pool.Exec(ctx, "INSERT INTO poker_hand_players (hand_id, user_id, bet_amount, payout_amount) VALUES ($1, $2, $3, $4)", hID, uid, entries[i][0], entries[i][1]); err != nil {
				t.Fatalf("insert poker hand player: %v", err)
			}
		}
	}

	insertMatch(prevWeekTs, depositorID, "30", "0", winnerID, "20", "40")
	insertMatch(prevWeekTs, botID, "50", "0", winnerID, "0", "0")
	insertPokerHand(prevWeekTs, 1, [][2]string{{"10", "20"}, {"25", "10"}, {"10", "0"}, {"50", "0"}}, []int64{depositorID, winnerID, pokerOnlyID, botID})

	insertMatch(currWeekTs, depositorID, "5", "0", winnerID, "5", "9")
	insertPokerHand(currWeekTs, 2, [][2]string{{"4", "1"}}, []int64{depositorID})

	paid, err := marketingSvc.ProcessWeeklyCashback(ctx, fixedNow)
	if err != nil {
		t.Fatalf("process weekly cashback: %v", err)
	}
	if paid != 2 {
		t.Fatalf("expected 2 paid users (depositor and pokerOnly), got %d", paid)
	}

	paidAgain, err := marketingSvc.ProcessWeeklyCashback(ctx, fixedNow)
	if err != nil {
		t.Fatalf("second process weekly cashback: %v", err)
	}
	if paidAgain != 0 {
		t.Fatalf("expected idempotent 0 paid users on rerun, got %d", paidAgain)
	}

	var botLogs int64
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM cashback_logs WHERE user_id = $1", botID).Scan(&botLogs); err != nil {
		t.Fatalf("check bot cashback logs: %v", err)
	}
	if botLogs != 0 {
		t.Fatalf("expected 0 cashback logs for bot, got %d", botLogs)
	}

	history, err := marketingSvc.ListCashbackHistory(ctx, depositorID, 20, 0)
	if err != nil {
		t.Fatalf("list cashback history: %v", err)
	}
	if history.CurrentWeekNet != "-8.000000000" {
		t.Fatalf("expected current_week_net -8.000000000, got %s", history.CurrentWeekNet)
	}
	if history.NextPayoutUTC != "2026-12-28T00:00:00Z" {
		t.Fatalf("expected next_payout_utc 2026-12-28T00:00:00Z, got %s", history.NextPayoutUTC)
	}
	if len(history.Logs) != 1 || history.Logs[0].NetResult != "-20.000000000" || history.Logs[0].CashbackAmount != "0.200000000" {
		t.Fatalf("unexpected cashback logs for depositor: %+v", history.Logs)
	}
	if len(history.Items) != 1 || history.Items[0].ID != history.Logs[0].ID {
		t.Fatalf("expected items to mirror logs: %+v", history.Items)
	}

	pokerHistory, err := marketingSvc.ListCashbackHistory(ctx, pokerOnlyID, 20, 0)
	if err != nil {
		t.Fatalf("list poker only cashback history: %v", err)
	}
	if len(pokerHistory.Logs) != 1 || pokerHistory.Logs[0].NetResult != "-10.000000000" || pokerHistory.Logs[0].CashbackAmount != "0.100000000" {
		t.Fatalf("unexpected cashback logs for pokerOnly: %+v", pokerHistory.Logs)
	}
}
