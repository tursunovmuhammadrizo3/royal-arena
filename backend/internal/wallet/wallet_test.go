package wallet

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/auth"

	"pvp-platform/backend/internal/db"
)

func TestCalculateSettlement(t *testing.T) {
	stake := decimal.RequireFromString("10.000000000")
	commissionPct := decimal.RequireFromString("6.00")

	pot, commission, payout, err := calculateSettlement(stake, commissionPct)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !pot.Equal(decimal.RequireFromString("20")) {
		t.Fatalf("expected pot 20, got %s", pot)
	}
	if !commission.Equal(decimal.RequireFromString("1.2")) {
		t.Fatalf("expected commission 1.2, got %s", commission)
	}
	if !payout.Equal(decimal.RequireFromString("18.8")) {
		t.Fatalf("expected payout 18.8, got %s", payout)
	}

	tinyStake := decimal.RequireFromString("0.000000011")
	tinyPot, tinyCommission, tinyPayout, err := calculateSettlement(tinyStake, decimal.RequireFromString("6.00"))
	if err != nil {
		t.Fatalf("unexpected error for tiny stake: %v", err)
	}
	if !tinyCommission.Add(tinyPayout).Equal(tinyPot) {
		t.Fatalf("expected commission + payout == pot, got %s + %s != %s", tinyCommission, tinyPayout, tinyPot)
	}

	if _, _, _, err := calculateSettlement(stake, decimal.RequireFromString("-1")); !errors.Is(err, ErrInvalidCommission) {
		t.Fatalf("expected invalid commission error for negative pct, got %v", err)
	}
	if _, _, _, err := calculateSettlement(stake, decimal.RequireFromString("101")); !errors.Is(err, ErrInvalidCommission) {
		t.Fatalf("expected invalid commission error for >100 pct, got %v", err)
	}
}

func TestValidatePositiveAmount(t *testing.T) {
	validCases := []string{"0.000000001", "1", "10.500000000", "99999999999.999999999"}
	for _, raw := range validCases {
		if err := validatePositiveAmount(decimal.RequireFromString(raw)); err != nil {
			t.Fatalf("expected valid amount %s, got %v", raw, err)
		}
	}

	invalidCases := []string{"0", "-1", "0.0000000001", "100000000000"}
	for _, raw := range invalidCases {
		if err := validatePositiveAmount(decimal.RequireFromString(raw)); !errors.Is(err, ErrInvalidAmount) {
			t.Fatalf("expected ErrInvalidAmount for %s, got %v", raw, err)
		}
	}
}

func TestValidateNonNegativeAmount(t *testing.T) {
	validCases := []string{"0", "0.000000001", "10.5", "99999999999.999999999"}
	for _, raw := range validCases {
		if err := validateNonNegativeAmount(decimal.RequireFromString(raw)); err != nil {
			t.Fatalf("expected valid non-negative amount %s, got %v", raw, err)
		}
	}

	invalidCases := []string{"-0.000000001", "-1", "0.0000000001", "100000000000"}
	for _, raw := range invalidCases {
		if err := validateNonNegativeAmount(decimal.RequireFromString(raw)); !errors.Is(err, ErrInvalidAmount) {
			t.Fatalf("expected ErrInvalidAmount for %s, got %v", raw, err)
		}
	}
}

func TestNormalizeDistinctPositiveIDs(t *testing.T) {
	got, err := normalizeDistinctPositiveIDs([]int64{42, 7, 19})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 3 || got[0] != 7 || got[1] != 19 || got[2] != 42 {
		t.Fatalf("expected [7 19 42], got %v", got)
	}

	invalidInputs := [][]int64{{}, {0, 1}, {-5, 2}, {5, 5}}
	for _, ids := range invalidInputs {
		if _, err := normalizeDistinctPositiveIDs(ids); !errors.Is(err, ErrInvalidMatchPlayers) {
			t.Fatalf("expected ErrInvalidMatchPlayers for %v, got %v", ids, err)
		}
	}
}

func TestIdempotencyKeyHelpers(t *testing.T) {
	if got := formatDepositIdempotencyKey(42); got != "dep_42" {
		t.Fatalf("expected dep_42, got %q", got)
	}
	if got := formatDepositIdempotencyKey(0); got != "" {
		t.Fatalf("expected empty key for 0, got %q", got)
	}
	if got := formatBonusIdempotencyKey("referral", 12, 5); got != "referral_12_5" {
		t.Fatalf("expected referral_12_5, got %q", got)
	}
	if got := formatDrawRefundIdempotencyKey(77, 9); got != "draw_refund_77_9" {
		t.Fatalf("expected draw_refund_77_9, got %q", got)
	}
}

func TestHandleWalletErrorMapsWagerNotCompleted(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewHandler(nil, logger)
	rec := httptest.NewRecorder()
	handler.handleWalletError(rec, "test", ErrWagerNotCompleted)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for ErrWagerNotCompleted, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), ErrWagerNotCompleted.Error()) {
		t.Fatalf("expected error message in body, got %s", rec.Body.String())
	}
}

func TestConcurrentLockStakeNeverNegative(t *testing.T) {
	ctx, pool := setupWalletTestDB(t)
	userID := createWalletTestUser(t, ctx, pool)

	service := NewService(pool)
	initialDeposit := decimal.RequireFromString("10.000000000")
	if err := service.CreditDeposit(ctx, userID, initialDeposit, 0); err != nil {
		t.Fatalf("credit initial deposit: %v", err)
	}

	const workers = 20
	stake := decimal.RequireFromString("3.000000000")
	start := make(chan struct{})
	var (
		wg             sync.WaitGroup
		succeeded      atomic.Int32
		insufficient   atomic.Int32
		unexpectedErrs atomic.Int32
	)

	for i := range workers {
		wg.Add(1)
		go func(matchID int64) {
			defer wg.Done()
			<-start
			err := service.LockStake(ctx, userID, stake, matchID)
			switch {
			case err == nil:
				succeeded.Add(1)
			case errors.Is(err, ErrInsufficientBalance):
				insufficient.Add(1)
			default:
				unexpectedErrs.Add(1)
			}
		}(int64(i + 1))
	}

	close(start)
	wg.Wait()

	if unexpectedErrs.Load() != 0 {
		t.Fatalf("expected 0 unexpected errors, got %d", unexpectedErrs.Load())
	}
	if succeeded.Load() != 3 {
		t.Fatalf("expected exactly 3 successful locks, got %d", succeeded.Load())
	}
	if insufficient.Load() != workers-3 {
		t.Fatalf("expected %d insufficient balance errors, got %d", workers-3, insufficient.Load())
	}

	summary, err := service.GetWallet(ctx, userID)
	if err != nil {
		t.Fatalf("get wallet: %v", err)
	}
	if summary.Balance != "1.000000000" {
		t.Fatalf("expected final balance 1.000000000, got %s", summary.Balance)
	}
	if summary.LockedBalance != "9.000000000" {
		t.Fatalf("expected final locked balance 9.000000000, got %s", summary.LockedBalance)
	}
	if summary.WagerRemaining != "10.000000000" {
		t.Fatalf("expected wager remaining 10.000000000, got %s", summary.WagerRemaining)
	}

	txs, err := service.ListTransactions(ctx, userID, "", 50, 0)
	if err != nil {
		t.Fatalf("list transactions: %v", err)
	}
	if len(txs) != 4 {
		t.Fatalf("expected 4 ledger transactions (1 deposit + 3 stake_lock), got %d", len(txs))
	}
}

func TestCreditDepositAndBonusIdempotency(t *testing.T) {
	ctx, pool := setupWalletTestDB(t)
	userID := createWalletTestUser(t, ctx, pool)
	service := NewService(pool)

	var cryptoTxID int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO crypto_transfers (user_id, direction, tx_hash, wallet_address, memo, amount, status)
		VALUES ($1, 'in', $2, 'EQSender', 'dep_test', 10.0, 'confirmed')
		RETURNING id
	`, userID, "test_dep_idem_"+time.Now().Format(time.RFC3339Nano)).Scan(&cryptoTxID); err != nil {
		t.Fatalf("insert crypto transfer: %v", err)
	}

	depAmount := decimal.RequireFromString("10")
	if err := service.CreditDeposit(ctx, userID, depAmount, cryptoTxID); err != nil {
		t.Fatalf("first deposit: %v", err)
	}
	if err := service.CreditDeposit(ctx, userID, depAmount, cryptoTxID); err != nil {
		t.Fatalf("duplicate deposit: %v", err)
	}

	var storedKey string
	if err := pool.QueryRow(ctx, "SELECT idempotency_key FROM transactions WHERE user_id = $1 AND type = 'deposit'", userID).Scan(&storedKey); err != nil {
		t.Fatalf("query deposit idempotency key: %v", err)
	}
	wantKey := formatDepositIdempotencyKey(cryptoTxID)
	if storedKey != wantKey {
		t.Fatalf("expected idempotency key %q, got %q", wantKey, storedKey)
	}

	bonusAmount := decimal.RequireFromString("2.5")
	bonusKey := "bonus_test_" + time.Now().Format(time.RFC3339Nano)
	if err := service.CreditBonus(ctx, userID, bonusAmount, "referral", cryptoTxID, bonusKey); err != nil {
		t.Fatalf("first bonus: %v", err)
	}
	if err := service.CreditBonus(ctx, userID, bonusAmount, "referral", cryptoTxID, bonusKey); err != nil {
		t.Fatalf("duplicate bonus: %v", err)
	}

	summary, err := service.GetWallet(ctx, userID)
	if err != nil {
		t.Fatalf("get wallet: %v", err)
	}
	if summary.Balance != "12.500000000" {
		t.Fatalf("expected balance 12.500000000, got %s", summary.Balance)
	}
	if summary.WagerRemaining != "10.000000000" {
		t.Fatalf("expected wager remaining 10.000000000 (bonus must not add wager), got %s", summary.WagerRemaining)
	}

	filtered, err := service.ListTransactions(ctx, userID, "referral", 20, 0)
	if err != nil {
		t.Fatalf("list filtered transactions: %v", err)
	}
	if len(filtered) != 1 {
		t.Fatalf("expected 1 referral tx, got %d", len(filtered))
	}
}

func TestWagerWithdrawRoutingAndPokerHelpers(t *testing.T) {
	ctx, pool := setupWalletTestDB(t)
	userID := createWalletTestUser(t, ctx, pool)
	service := NewService(pool)

	if err := service.CreditDeposit(ctx, userID, decimal.RequireFromString("20"), 0); err != nil {
		t.Fatalf("credit deposit: %v", err)
	}

	summary, err := service.GetWallet(ctx, userID)
	if err != nil {
		t.Fatalf("get wallet: %v", err)
	}
	if summary.CanWithdraw {
		t.Fatalf("expected can_withdraw false while wager remaining > 0")
	}
	if summary.MinDeposit == "" || summary.MinWithdraw == "" || summary.AutoWithdrawLimit == "" {
		t.Fatalf("expected wallet limit fields populated: %+v", summary)
	}

	if _, err := service.RequestWithdraw(ctx, userID, decimal.RequireFromString("5"), "UQTestAddr"); !errors.Is(err, ErrWagerNotCompleted) {
		t.Fatalf("expected ErrWagerNotCompleted, got %v", err)
	}

	if err := service.ReduceWager(ctx, userID, decimal.RequireFromString("12")); err != nil {
		t.Fatalf("reduce wager partial: %v", err)
	}
	summary, err = service.GetWallet(ctx, userID)
	if err != nil {
		t.Fatalf("get wallet after partial reduce: %v", err)
	}
	if summary.WagerRemaining != "8.000000000" {
		t.Fatalf("expected wager 8.000000000, got %s", summary.WagerRemaining)
	}

	if err := service.ReduceWager(ctx, userID, decimal.RequireFromString("50")); err != nil {
		t.Fatalf("reduce wager floor: %v", err)
	}
	summary, err = service.GetWallet(ctx, userID)
	if err != nil {
		t.Fatalf("get wallet after floor reduce: %v", err)
	}
	if summary.WagerRemaining != "0.000000000" || !summary.CanWithdraw {
		t.Fatalf("expected wager 0 and can_withdraw true, got %+v", summary)
	}

	if _, err := service.RequestWithdraw(ctx, userID, decimal.RequireFromString("0.5"), "UQTestAddr"); !errors.Is(err, ErrBelowMinWithdraw) {
		t.Fatalf("expected ErrBelowMinWithdraw, got %v", err)
	}

	autoLimit, err := readDecimalSetting(ctx, pool, settingAutoWithdrawLimit)
	if err != nil {
		t.Fatalf("read auto_withdraw_limit: %v", err)
	}
	if err := service.CreditBonus(ctx, userID, autoLimit, "cashback", 0, "cb_route_"+time.Now().Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("credit bonus for manual review test: %v", err)
	}

	queued, err := service.RequestWithdraw(ctx, userID, autoLimit, "UQTestAddr1")
	if err != nil {
		t.Fatalf("request queued withdraw: %v", err)
	}
	if queued.Status != statusQueued {
		t.Fatalf("expected queued status, got %q", queued.Status)
	}

	manual, err := service.RequestWithdraw(ctx, userID, autoLimit.Add(decimal.NewFromInt(1)), "UQTestAddr2")
	if err != nil {
		t.Fatalf("request manual review withdraw: %v", err)
	}
	if manual.Status != statusManualReview {
		t.Fatalf("expected manual_review status, got %q", manual.Status)
	}

	if err := service.LockStake(ctx, userID, decimal.RequireFromString("5"), 77); err != nil {
		t.Fatalf("lock poker buy-in: %v", err)
	}
	if err := service.ReleasePokerStack(ctx, userID, decimal.RequireFromString("5"), decimal.RequireFromString("7.5"), 101); err != nil {
		t.Fatalf("release poker stack: %v", err)
	}
	cashOuts, err := service.ListTransactions(ctx, userID, txTypePokerCashOut, 10, 0)
	if err != nil {
		t.Fatalf("list poker_cash_out: %v", err)
	}
	if len(cashOuts) != 1 || cashOuts[0].Amount != "7.500000000" {
		t.Fatalf("unexpected poker_cash_out ledger: %+v", cashOuts)
	}

	if err := service.LockStake(ctx, userID, decimal.RequireFromString("2"), 78); err != nil {
		t.Fatalf("lock second poker buy-in: %v", err)
	}
	if err := service.ReleasePokerStack(ctx, userID, decimal.RequireFromString("2"), decimal.Zero, 101); err != nil {
		t.Fatalf("release busted poker stack: %v", err)
	}
}

func TestSettleMatchAndSettleDrawAscendingOrder(t *testing.T) {
	ctx, pool := setupWalletTestDB(t)
	userA := createWalletTestUser(t, ctx, pool)
	userB := createWalletTestUser(t, ctx, pool)
	service := NewService(pool)

	if err := service.CreditDeposit(ctx, userA, decimal.RequireFromString("10"), 0); err != nil {
		t.Fatalf("deposit A: %v", err)
	}
	if err := service.CreditDeposit(ctx, userB, decimal.RequireFromString("10"), 0); err != nil {
		t.Fatalf("deposit B: %v", err)
	}

	stake := decimal.RequireFromString("4")
	if err := service.LockStake(ctx, userA, stake, 1); err != nil {
		t.Fatalf("lock A: %v", err)
	}
	if err := service.LockStake(ctx, userB, stake, 1); err != nil {
		t.Fatalf("lock B: %v", err)
	}

	res, err := service.SettleMatch(ctx, 1, userB, userA, stake, decimal.RequireFromString("5"), true)
	if err != nil {
		t.Fatalf("settle match: %v", err)
	}
	if !res.WinnerPayout.Equal(decimal.RequireFromString("7.6")) || !res.Commission.Equal(decimal.RequireFromString("0.4")) {
		t.Fatalf("unexpected settlement: %+v", res)
	}

	sumA, err := service.GetWallet(ctx, userA)
	if err != nil {
		t.Fatalf("get A: %v", err)
	}
	sumB, err := service.GetWallet(ctx, userB)
	if err != nil {
		t.Fatalf("get B: %v", err)
	}
	if sumA.Balance != "6.000000000" || sumA.WagerRemaining != "6.000000000" {
		t.Fatalf("unexpected wallet A after loss: %+v", sumA)
	}
	if sumB.Balance != "13.600000000" || sumB.WagerRemaining != "6.000000000" {
		t.Fatalf("unexpected wallet B after win: %+v", sumB)
	}

	if err := service.LockStake(ctx, userA, stake, 2); err != nil {
		t.Fatalf("lock A for draw: %v", err)
	}
	if err := service.LockStake(ctx, userB, stake, 2); err != nil {
		t.Fatalf("lock B for draw: %v", err)
	}

	if err := service.SettleDraw(ctx, 900001, []int64{userB, userA}, stake); err != nil {
		t.Fatalf("settle draw: %v", err)
	}
	if err := service.SettleDraw(ctx, 900001, []int64{userA, userB}, stake); err != nil {
		t.Fatalf("duplicate settle draw: %v", err)
	}

	sumA, err = service.GetWallet(ctx, userA)
	if err != nil {
		t.Fatalf("get A after draw: %v", err)
	}
	sumB, err = service.GetWallet(ctx, userB)
	if err != nil {
		t.Fatalf("get B after draw: %v", err)
	}
	if sumA.Balance != "6.000000000" || sumA.LockedBalance != "0.000000000" || sumA.WagerRemaining != "6.000000000" {
		t.Fatalf("unexpected wallet A after draw: %+v", sumA)
	}
	if sumB.Balance != "13.600000000" || sumB.LockedBalance != "0.000000000" || sumB.WagerRemaining != "6.000000000" {
		t.Fatalf("unexpected wallet B after draw: %+v", sumB)
	}
}

func setupWalletTestDB(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL or DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	pool, err := db.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(pool.Close)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := db.Migrate(ctx, pool, "../../migrations", logger); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	return ctx, pool
}

func createWalletTestUser(t *testing.T, ctx context.Context, pool *pgxpool.Pool) int64 {
	t.Helper()
	publicCode, err := auth.GeneratePublicCode()
	if err != nil {
		t.Fatalf("generate public code: %v", err)
	}
	var userID int64
	if err := pool.QueryRow(ctx, "INSERT INTO users (public_code, role) VALUES ($1, 'player') RETURNING id", publicCode).Scan(&userID); err != nil {
		t.Fatalf("insert test user: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO wallets (user_id) VALUES ($1)", userID); err != nil {
		t.Fatalf("insert test wallet: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM transactions WHERE user_id = $1", userID)
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM crypto_transfers WHERE user_id = $1", userID)
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM wallets WHERE user_id = $1", userID)
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM users WHERE id = $1", userID)
	})
	return userID
}
