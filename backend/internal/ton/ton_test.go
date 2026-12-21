package ton

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	tonwallet "github.com/xssnick/tonutils-go/ton/wallet"

	"pvp-platform/backend/internal/auth"
	"pvp-platform/backend/internal/config"
	"pvp-platform/backend/internal/db"
	"pvp-platform/backend/internal/wallet"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func TestParseDepositMemo(t *testing.T) {
	userID, ok := parseDepositMemo("dep_42")
	if !ok || userID != 42 {
		t.Fatalf("expected (42, true), got (%d, %v)", userID, ok)
	}

	userID, ok = parseDepositMemo("  dep_1001  ")
	if !ok || userID != 1001 {
		t.Fatalf("expected (1001, true), got (%d, %v)", userID, ok)
	}

	for _, invalid := range []string{"", "dep_", "dep_0", "dep_-5", "dep_abc", "ref_42", "dep_42_extra"} {
		if got, ok := parseDepositMemo(invalid); ok {
			t.Fatalf("expected rejection for %q, got (%d, %v)", invalid, got, ok)
		}
	}
}

func TestParseDepositPublicCode(t *testing.T) {
	if got, ok := parseDepositPublicCode("dep_K7X9M2PQ"); !ok || got != "K7X9M2PQ" {
		t.Fatalf("expected K7X9M2PQ, got (%q, %v)", got, ok)
	}
	if got, ok := parseDepositPublicCode(" dep_k7x9m2pq "); !ok || got != "K7X9M2PQ" {
		t.Fatalf("expected normalized code, got (%q, %v)", got, ok)
	}
	for _, invalid := range []string{"dep_123", "dep_K7X9M2P0", "dep_K7X9M2P", "ref_K7X9M2PQ"} {
		if got, ok := parseDepositPublicCode(invalid); ok {
			t.Fatalf("expected rejection for %q, got (%q, %v)", invalid, got, ok)
		}
	}
}

func TestNanoTONToTON(t *testing.T) {
	amount, err := nanoTONToTON("1500000000")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !amount.Equal(decimal.RequireFromString("1.5")) {
		t.Fatalf("expected 1.5, got %s", amount)
	}

	tiny, err := nanoTONToTON("1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tiny.StringFixed(9) != "0.000000001" {
		t.Fatalf("expected 0.000000001, got %s", tiny.StringFixed(9))
	}

	for _, invalid := range []string{"", "1.5", "-100", "1e9", "abc"} {
		if _, err := nanoTONToTON(invalid); err == nil {
			t.Fatalf("expected error for %q", invalid)
		}
	}
}

func TestExtractMemo(t *testing.T) {
	if got := extractMemo("dep_7", "msg.dataText", base64.StdEncoding.EncodeToString([]byte("dep_9"))); got != "dep_7" {
		t.Fatalf("expected dep_7, got %q", got)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte("dep_9"))
	if got := extractMemo("", "msg.dataText", encoded); got != "dep_9" {
		t.Fatalf("expected dep_9, got %q", got)
	}
	if got := extractMemo("", "msg.dataRaw", encoded); got != "" {
		t.Fatalf("expected empty memo for non-text msg_data, got %q", got)
	}
}

func TestDevDepositDisabledInProd(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	service := NewService(nil, nil, nil, nil, Config{
		AppEnv:  config.EnvProd,
		Network: "mainnet",
	}, nil, logger)

	if _, err := service.DevDeposit(context.Background(), 1, decimal.RequireFromString("5")); !errors.Is(err, ErrDevEndpointDisabled) {
		t.Fatalf("expected ErrDevEndpointDisabled, got %v", err)
	}

	mux := http.NewServeMux()
	passthrough := func(next http.Handler) http.Handler { return next }
	NewHandler(service, logger).RegisterRoutes(mux, passthrough)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet/dev-deposit", bytes.NewBufferString(`{"amount":"5"}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected dev endpoint unregistered in prod, got status %d", rec.Code)
	}

	legacyReq := httptest.NewRequest(http.MethodPost, "/api/v1/dev/deposit", bytes.NewBufferString(`{"amount":"5"}`))
	legacyRec := httptest.NewRecorder()
	mux.ServeHTTP(legacyRec, legacyReq)
	if legacyRec.Code != http.StatusNotFound && legacyRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected legacy dev endpoint unregistered in prod, got status %d", legacyRec.Code)
	}
}

func TestMockClient(t *testing.T) {
	client := NewMockClient(decimal.RequireFromString("10"))
	ctx := context.Background()

	bal, err := client.GetBalance(ctx)
	if err != nil || !bal.Equal(decimal.RequireFromString("10")) {
		t.Fatalf("expected balance 10, got (%s, %v)", bal, err)
	}

	client.EnqueueIncoming(IncomingTransaction{Hash: "h1", Source: "EQ1", ValueNano: "1000000000", Memo: "dep_1"})
	client.EnqueueIncoming(IncomingTransaction{Hash: "h2", Source: "EQ2", ValueNano: "2000000000", Memo: "dep_2"})
	txs, err := client.FetchTransactions(ctx, "EQHot", 1)
	if err != nil || len(txs) != 1 || txs[0].Hash != "h1" {
		t.Fatalf("unexpected fetched txs: %+v, err=%v", txs, err)
	}

	txHash, err := client.SendTON(ctx, "EQDest", decimal.RequireFromString("4.5"), "wd_1")
	if err != nil || txHash != "mock_tx_1" {
		t.Fatalf("unexpected send result: %q, err=%v", txHash, err)
	}
	bal, err = client.GetBalance(ctx)
	if err != nil || !bal.Equal(decimal.RequireFromString("5.5")) {
		t.Fatalf("expected remaining balance 5.5, got (%s, %v)", bal, err)
	}
	if _, err := client.SendTON(ctx, "EQDest", decimal.RequireFromString("6"), "wd_2"); err == nil {
		t.Fatalf("expected insufficient balance error")
	}
	if len(client.SentTransfers()) != 1 {
		t.Fatalf("expected 1 recorded transfer, got %d", len(client.SentTransfers()))
	}
}

func TestTruncateErrorMessage(t *testing.T) {
	long := strings.Repeat("x", maxErrorMessageLen+25)
	got := truncateErrorMessage(long)
	if len(got) != maxErrorMessageLen {
		t.Fatalf("expected length %d, got %d", maxErrorMessageLen, len(got))
	}
}

func TestTonPollerDepositWithdrawAndSweep(t *testing.T) {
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

	var userID int64
	publicCode, err := auth.GeneratePublicCode()
	if err != nil {
		t.Fatalf("generate public code: %v", err)
	}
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

	mock := NewMockClient(decimal.RequireFromString("5.049999999"))
	var callbackCalls atomic.Int32
	walletSvc := wallet.NewService(pool)
	service := NewService(pool, walletSvc, mock, mock, Config{
		AppEnv:            config.EnvDev,
		Network:           "testnet",
		HotWalletAddress:  "EQHotTest",
		ColdWalletAddress: "EQColdTest",
	}, func(_ context.Context, uid int64, _ decimal.Decimal, _ int64) {
		if uid == userID {
			callbackCalls.Add(1)
		}
	}, logger)

	dupHash := fmt.Sprintf("dep_hash_%d_%d", userID, time.Now().UnixNano())
	mock.EnqueueIncoming(IncomingTransaction{Hash: dupHash + "_small", Source: "EQS", ValueNano: "100000000", Memo: formatDepositMemo(publicCode)})
	mock.EnqueueIncoming(IncomingTransaction{Hash: dupHash + "_badmemo", Source: "EQS", ValueNano: "5000000000", Memo: "invalid"})
	mock.EnqueueIncoming(IncomingTransaction{Hash: dupHash, Source: "EQS", ValueNano: "10000000000", Memo: formatDepositMemo(publicCode)})
	mock.EnqueueIncoming(IncomingTransaction{Hash: dupHash, Source: "EQS", ValueNano: "10000000000", Memo: formatDepositMemo(publicCode)})

	if err := service.PollDeposits(ctx); err != nil {
		t.Fatalf("poll deposits: %v", err)
	}
	if callbackCalls.Load() != 1 {
		t.Fatalf("expected deposit callback once, got %d", callbackCalls.Load())
	}

	if err := walletSvc.ReduceWager(ctx, userID, decimal.RequireFromString("10")); err != nil {
		t.Fatalf("clear wager: %v", err)
	}

	lowBalTr, err := walletSvc.RequestWithdraw(ctx, userID, decimal.RequireFromString("5"), "UQDest1")
	if err != nil {
		t.Fatalf("request withdraw low hot bal: %v", err)
	}
	if err := service.ProcessPendingWithdrawals(ctx); err != nil {
		t.Fatalf("process low hot bal withdraw: %v", err)
	}
	var status, errMsg string
	if err := pool.QueryRow(ctx, "SELECT status, COALESCE(error_message, '') FROM crypto_transfers WHERE id = $1", lowBalTr.ID).Scan(&status, &errMsg); err != nil {
		t.Fatalf("query low hot bal transfer: %v", err)
	}
	if status != statusManualReview || errMsg == "" {
		t.Fatalf("expected manual_review with error_message, got (%q, %q)", status, errMsg)
	}
	if len(mock.SentTransfers()) != 0 {
		t.Fatalf("expected no broadcast on low hot balance")
	}

	mock.SetBalance(decimal.RequireFromString("10"))
	mock.SetSendError(errors.New("simulated broadcast failure"))
	errTr, err := walletSvc.RequestWithdraw(ctx, userID, decimal.RequireFromString("2"), "UQDest2")
	if err != nil {
		t.Fatalf("request withdraw broadcast fail: %v", err)
	}
	if err := service.ProcessPendingWithdrawals(ctx); err != nil {
		t.Fatalf("process broadcast fail withdraw: %v", err)
	}
	if err := pool.QueryRow(ctx, "SELECT status, COALESCE(error_message, '') FROM crypto_transfers WHERE id = $1", errTr.ID).Scan(&status, &errMsg); err != nil {
		t.Fatalf("query broadcast fail transfer: %v", err)
	}
	if status != statusManualReview || !strings.Contains(errMsg, "broadcast failed") {
		t.Fatalf("expected manual_review on broadcast error, got (%q, %q)", status, errMsg)
	}

	mock.SetSendError(nil)
	mock.SetBalance(decimal.RequireFromString("2.050000000"))
	okTr, err := walletSvc.RequestWithdraw(ctx, userID, decimal.RequireFromString("2"), "UQDest3")
	if err != nil {
		t.Fatalf("request withdraw success: %v", err)
	}
	if err := service.ProcessPendingWithdrawals(ctx); err != nil {
		t.Fatalf("process success withdraw: %v", err)
	}
	if err := pool.QueryRow(ctx, "SELECT status FROM crypto_transfers WHERE id = $1", okTr.ID).Scan(&status); err != nil {
		t.Fatalf("query success transfer: %v", err)
	}
	if status != "completed" {
		t.Fatalf("expected completed status, got %q", status)
	}

	maxBal, err := readDecimalSetting(ctx, pool, settingHotWalletMaxBalance)
	if err != nil {
		t.Fatalf("read hot_wallet_max_balance: %v", err)
	}
	mock.SetBalance(maxBal.Add(decimal.RequireFromString("0.04")))
	if err := service.CheckAndSweepHotWallet(ctx); err != nil {
		t.Fatalf("sweep small excess: %v", err)
	}
	if len(mock.SentTransfers()) != 1 {
		t.Fatalf("expected no sweep for <= 0.05 excess")
	}

	mock.SetBalance(maxBal.Add(decimal.RequireFromString("1.5")))
	if err := service.CheckAndSweepHotWallet(ctx); err != nil {
		t.Fatalf("sweep excess: %v", err)
	}
	sent := mock.SentTransfers()
	if len(sent) != 2 || sent[1].Destination != "EQColdTest" || sent[1].Comment != "auto_sweep" || !sent[1].Amount.Equal(decimal.RequireFromString("1.5")) {
		t.Fatalf("unexpected sweep transfer: %+v", sent)
	}
}

func TestTonCenterClientFetchTransactions(t *testing.T) {
	encodedMemo := base64.StdEncoding.EncodeToString([]byte("dep_55"))
	responseBody := `{
		"ok": true,
		"result": [
			{
				"transaction_id": {"hash": "abc123"},
				"in_msg": {"source": "EQSource", "value": "2500000000", "message": "dep_42"}
			},
			{
				"transaction_id": {"hash": "def456"},
				"in_msg": {"source": "EQSource2", "value": "1000000000", "message": "", "msg_data": {"@type": "msg.dataText", "text": "` + encodedMemo + `"}}
			},
			{
				"transaction_id": {"hash": "skip_external"},
				"in_msg": {"source": "", "value": "1000000000", "message": "dep_1"}
			}
		]
	}`

	var capturedKey string
	client := NewTonCenterClient("https://testnet.toncenter.com/api/v2", "secret-key")
	client.httpClient = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			capturedKey = req.Header.Get("X-API-Key")
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewBufferString(responseBody)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	txs, err := client.FetchTransactions(context.Background(), "EQHot", 20)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if capturedKey != "secret-key" {
		t.Fatalf("expected api key header, got %q", capturedKey)
	}
	if len(txs) != 2 {
		t.Fatalf("expected 2 incoming transactions, got %d", len(txs))
	}
	if txs[0].Hash != "abc123" || txs[0].Memo != "dep_42" || txs[0].ValueNano != "2500000000" {
		t.Fatalf("unexpected first tx: %+v", txs[0])
	}
	if txs[1].Hash != "def456" || txs[1].Memo != "dep_55" {
		t.Fatalf("unexpected second tx: %+v", txs[1])
	}
}

func TestWalletFromSeedWordsSupportsTONAndBIP39(t *testing.T) {
	tonSeed := tonwallet.NewSeed()
	if w, err := walletFromSeedWords(nil, tonSeed); err != nil || w == nil {
		t.Fatalf("expected 24-word TON seed to succeed, got err=%v", err)
	}

	bip39Seed := strings.Fields("abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about")
	if w, err := walletFromSeedWords(nil, bip39Seed); err != nil || w == nil {
		t.Fatalf("expected 12-word BIP39 seed to succeed, got err=%v", err)
	}

	if _, err := walletFromSeedWords(nil, []string{"invalid", "seed", "words"}); err == nil {
		t.Fatalf("expected error for invalid seed")
	}
}
