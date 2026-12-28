package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	"golang.org/x/crypto/bcrypt"

	"pvp-platform/backend/internal/auth"
	"pvp-platform/backend/internal/config"
	"pvp-platform/backend/internal/db"
	"pvp-platform/backend/internal/tournament"
	"pvp-platform/backend/internal/wallet"
)

type stubReloader struct {
	mu      sync.Mutex
	calls   []int64
	failErr error
}

func (r *stubReloader) ReloadTable(_ context.Context, tableID int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failErr != nil {
		return r.failErr
	}
	r.calls = append(r.calls, tableID)
	return nil
}

func (r *stubReloader) Calls() []int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]int64, len(r.calls))
	copy(out, r.calls)
	return out
}

type stubTelemetry struct {
	balance    decimal.Decimal
	balanceErr error
	hotAddr    string
	coldAddr   string
}

func (t *stubTelemetry) HotWalletBalance(_ context.Context) (decimal.Decimal, error) {
	if t.balanceErr != nil {
		return decimal.Zero, t.balanceErr
	}
	return t.balance, nil
}

func (t *stubTelemetry) HotWalletAddress() string {
	return t.hotAddr
}

func (t *stubTelemetry) ColdWalletAddress() string {
	return t.coldAddr
}

type stubWithdrawalSender struct {
	mu      sync.Mutex
	balance decimal.Decimal
	balErr  error
	sendErr error
	txHash  string
	calls   []struct {
		dest    string
		amount  decimal.Decimal
		comment string
	}
}

func (s *stubWithdrawalSender) GetWalletBalance(_ context.Context) (decimal.Decimal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.balErr != nil {
		return decimal.Zero, s.balErr
	}
	return s.balance, nil
}

func (s *stubWithdrawalSender) SendTON(_ context.Context, destination string, amount decimal.Decimal, comment string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, struct {
		dest    string
		amount  decimal.Decimal
		comment string
	}{dest: destination, amount: amount, comment: comment})
	if s.sendErr != nil {
		return "", s.sendErr
	}
	s.balance = s.balance.Sub(amount)
	if s.txHash != "" {
		return s.txHash, nil
	}
	return fmt.Sprintf("auto_tx_%d", len(s.calls)), nil
}

func (s *stubWithdrawalSender) CallCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

func TestValidateSettingValue(t *testing.T) {
	got, err := validateSettingValue("min_deposit", "1.5")
	if err != nil || got != "1.500000000" {
		t.Fatalf("expected 1.500000000, got (%q, %v)", got, err)
	}

	got, err = validateSettingValue("hot_wallet_max_balance", "250.123456789")
	if err != nil || got != "250.123456789" {
		t.Fatalf("expected 250.123456789, got (%q, %v)", got, err)
	}

	pct, err := validateSettingValue("referral_pct", "2.5")
	if err != nil || pct != "2.50" {
		t.Fatalf("expected 2.50, got (%q, %v)", pct, err)
	}

	got, err = validateSettingValue("min_stake_ton", "0.1")
	if err != nil || got != "0.100000000" {
		t.Fatalf("expected 0.100000000, got (%q, %v)", got, err)
	}
	if _, err := validateSettingValue("min_stake_ton", "0.05"); !errors.Is(err, ErrMinStake) {
		t.Fatalf("expected ErrMinStake for min_stake_ton=0.05, got %v", err)
	}

	invalidCases := [][2]string{
		{"unknown_key", "1.0"},
		{"min_deposit", "-1"},
		{"min_deposit", "0.0000000001"},
		{"referral_pct", "101"},
		{"cashback_pct", "-0.5"},
		{"cashback_pct", "1.234"},
		{"auto_withdraw_limit", "abc"},
	}
	for _, tc := range invalidCases {
		if _, err := validateSettingValue(tc[0], tc[1]); !errors.Is(err, ErrInvalidSetting) {
			t.Fatalf("expected ErrInvalidSetting for %s=%q, got %v", tc[0], tc[1], err)
		}
	}
}

func TestParseAndFormatMoney(t *testing.T) {
	got, err := parseAndFormatMoney("12.3")
	if err != nil || got != "12.300000000" {
		t.Fatalf("expected 12.300000000, got (%q, %v)", got, err)
	}
	if _, err := parseAndFormatMoney("not-a-number"); err == nil {
		t.Fatalf("expected error for invalid decimal")
	}
}

func TestBuildCreatePokerTableParams(t *testing.T) {
	sb := decimal.RequireFromString("0.05")
	bb := decimal.RequireFromString("0.10")
	minBuy := decimal.RequireFromString("2.00")
	maxBuy := decimal.RequireFromString("10.00")

	params, err := buildCreatePokerTableParams(CreatePokerTableInput{
		Name:       "  Test 5-Max  ",
		MaxSeats:   5,
		SmallBlind: &sb,
		BigBlind:   &bb,
		MinBuyIn:   &minBuy,
		MaxBuyIn:   &maxBuy,
	})
	if err != nil {
		t.Fatalf("expected valid params, got error: %v", err)
	}
	if params.name != "Test 5-Max" || params.maxSeats != 5 || !params.isActive || params.turnSeconds != defaultTurnSeconds || params.timeBankSeconds != defaultTimeBankSec {
		t.Fatalf("unexpected defaults: %+v", params)
	}
	if !params.rakePct.Equal(defaultRakePct) || !params.rakeCap.Equal(defaultRakeCap) {
		t.Fatalf("unexpected rake defaults: pct=%s cap=%s", params.rakePct, params.rakeCap)
	}

	zero := decimal.Zero
	turn := 15
	bank := 0
	inactive := false
	params9, err := buildCreatePokerTableParams(CreatePokerTableInput{
		Name:            "VIP 9-Max",
		MaxSeats:        9,
		SmallBlind:      &sb,
		BigBlind:        &bb,
		MinBuyIn:        &minBuy,
		MaxBuyIn:        &maxBuy,
		RakePct:         &zero,
		RakeCap:         &zero,
		TurnSeconds:     &turn,
		TimeBankSeconds: &bank,
		IsActive:        &inactive,
	})
	if err != nil {
		t.Fatalf("expected valid 9-max params, got error: %v", err)
	}
	if params9.isActive || params9.timeBankSeconds != 0 || params9.turnSeconds != 15 {
		t.Fatalf("unexpected 9-max params: %+v", params9)
	}

	badScale := decimal.RequireFromString("0.0000000001")
	badPct := decimal.RequireFromString("100.5")
	badTurn := 2
	badBank := 301
	tooLongName := strings.Repeat("a", maxPokerNameRunes+1)
	overBuy := decimal.RequireFromString("1.00")
	tinyBuy := decimal.RequireFromString("0.05")
	belowBBBuy := decimal.RequireFromString("0.15")
	medBB := decimal.RequireFromString("0.20")
	bigSB := decimal.RequireFromString("0.50")

	if _, err := buildCreatePokerTableParams(CreatePokerTableInput{
		Name: "BelowMinStake", MaxSeats: 5, SmallBlind: &sb, BigBlind: &bb, MinBuyIn: &tinyBuy, MaxBuyIn: &maxBuy,
	}); !errors.Is(err, ErrMinStake) {
		t.Fatalf("expected ErrMinStake for buy-in 0.05, got %v", err)
	}

	invalid := []CreatePokerTableInput{
		{Name: "   ", MaxSeats: 5, SmallBlind: &sb, BigBlind: &bb, MinBuyIn: &minBuy, MaxBuyIn: &maxBuy},
		{Name: tooLongName, MaxSeats: 5, SmallBlind: &sb, BigBlind: &bb, MinBuyIn: &minBuy, MaxBuyIn: &maxBuy},
		{Name: "BadSeats", MaxSeats: 6, SmallBlind: &sb, BigBlind: &bb, MinBuyIn: &minBuy, MaxBuyIn: &maxBuy},
		{Name: "MissingBB", MaxSeats: 5, SmallBlind: &sb, MinBuyIn: &minBuy, MaxBuyIn: &maxBuy},
		{Name: "BadScale", MaxSeats: 5, SmallBlind: &badScale, BigBlind: &bb, MinBuyIn: &minBuy, MaxBuyIn: &maxBuy},
		{Name: "SBBigger", MaxSeats: 5, SmallBlind: &bigSB, BigBlind: &bb, MinBuyIn: &minBuy, MaxBuyIn: &maxBuy},
		{Name: "MinBelowBB", MaxSeats: 5, SmallBlind: &sb, BigBlind: &medBB, MinBuyIn: &belowBBBuy, MaxBuyIn: &maxBuy},
		{Name: "MaxBelowMin", MaxSeats: 5, SmallBlind: &sb, BigBlind: &bb, MinBuyIn: &minBuy, MaxBuyIn: &overBuy},
		{Name: "BadPct", MaxSeats: 5, SmallBlind: &sb, BigBlind: &bb, MinBuyIn: &minBuy, MaxBuyIn: &maxBuy, RakePct: &badPct},
		{Name: "BadTurn", MaxSeats: 5, SmallBlind: &sb, BigBlind: &bb, MinBuyIn: &minBuy, MaxBuyIn: &maxBuy, TurnSeconds: &badTurn},
		{Name: "BadBank", MaxSeats: 5, SmallBlind: &sb, BigBlind: &bb, MinBuyIn: &minBuy, MaxBuyIn: &maxBuy, TimeBankSeconds: &badBank},
	}
	for _, tc := range invalid {
		if _, err := buildCreatePokerTableParams(tc); !errors.Is(err, ErrInvalidPokerTable) {
			t.Fatalf("expected ErrInvalidPokerTable for %q, got %v", tc.Name, err)
		}
	}
}

func TestEscapeLikePattern(t *testing.T) {
	got := escapeLikePattern(`100%_test\name`)
	want := `100\%\_test\\name`
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestDecodeHelpers(t *testing.T) {
	req := httptest.NewRequest(http.MethodPatch, "/api/admin/settings", bytes.NewBufferString(`{"min_deposit":"1.25","auto_withdraw_limit":10.500000001}`))
	rec := httptest.NewRecorder()
	updates, err := decodeSettingUpdates(rec, req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if updates["min_deposit"] != "1.25" || updates["auto_withdraw_limit"] != "10.500000001" {
		t.Fatalf("unexpected decoded settings: %+v", updates)
	}

	for _, body := range []string{`null`, `{} {}`, `{"min_deposit":true}`, `{"min_deposit":null}`, `{"min_deposit":[]}`} {
		badReq := httptest.NewRequest(http.MethodPatch, "/api/admin/settings", bytes.NewBufferString(body))
		if _, err := decodeSettingUpdates(httptest.NewRecorder(), badReq); err == nil {
			t.Fatalf("expected decode error for %s", body)
		}
	}

	var emptyReject rejectWithdrawalRequest
	if err := decodeOptionalJSON(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil), &emptyReject); err != nil {
		t.Fatalf("expected nil body allowed, got %v", err)
	}
	if err := decodeOptionalJSON(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"reason":"shubhali"}`)), &emptyReject); err != nil || emptyReject.Reason != "shubhali" {
		t.Fatalf("expected reason decoded, got (%q, %v)", emptyReject.Reason, err)
	}
	if err := decodeOptionalJSON(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"unknown":"x"}`)), &emptyReject); err == nil {
		t.Fatalf("expected unknown field rejected")
	}
	if err := decodeOptionalJSON(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"reason":"a"}{"b":1}`)), &emptyReject); err == nil {
		t.Fatalf("expected trailing json rejected")
	}
}

func TestAllAdminRoutesRequireAdminAuth(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewHandler(NewService(nil, nil, nil), logger)
	mux := http.NewServeMux()
	deny := func(_ http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
		})
	}
	handler.RegisterRoutes(mux, deny)

	routes := [][2]string{
		{http.MethodGet, "/api/admin/dashboard"},
		{http.MethodGet, "/api/admin/poker-tables"},
		{http.MethodPost, "/api/admin/poker-tables"},
		{http.MethodPatch, "/api/admin/poker-tables/1"},
		{http.MethodGet, "/api/admin/settings"},
		{http.MethodPatch, "/api/admin/settings"},
		{http.MethodGet, "/api/admin/games"},
		{http.MethodPatch, "/api/admin/games/1"},
		{http.MethodGet, "/api/admin/tournaments"},
		{http.MethodPost, "/api/admin/tournaments"},
		{http.MethodPost, "/api/admin/tournaments/1/cancel"},
		{http.MethodGet, "/api/admin/users"},
		{http.MethodPatch, "/api/admin/users/1/block"},
		{http.MethodPatch, "/api/admin/users/1/test-flag"},
		{http.MethodPost, "/api/admin/system/reset-data"},
		{http.MethodGet, "/api/admin/withdrawals"},
		{http.MethodPost, "/api/admin/withdrawals/1/approve"},
		{http.MethodPost, "/api/admin/withdrawals/1/reject"},
		{http.MethodGet, "/api/admin/bots/stats"},
		{http.MethodGet, "/api/admin/bots/list"},
		{http.MethodPost, "/api/admin/bots/sync"},
		{http.MethodPatch, "/api/admin/bots/config"},
		{http.MethodPost, "/api/admin/bots/unblock-shark/1"},
	}

	for _, rt := range routes {
		req := httptest.NewRequest(rt[0], rt[1], bytes.NewBufferString(`{}`))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for %s %s, got %d", rt[0], rt[1], rec.Code)
		}
	}
}

func TestHandleErrorMappings(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewHandler(NewService(nil, nil, nil), logger)
	cases := []struct {
		err  error
		want int
	}{
		{ErrInvalidPokerTable, http.StatusBadRequest},
		{ErrMinStake, http.StatusBadRequest},
		{ErrInvalidResetConfirmation, http.StatusBadRequest},
		{ErrInvalidRejectReason, http.StatusBadRequest},
		{ErrInvalidUserType, http.StatusBadRequest},
		{ErrPokerTableNotFound, http.StatusNotFound},
		{ErrPokerTableNameExists, http.StatusConflict},
		{ErrPokerTableResizeConflict, http.StatusConflict},
		{ErrInsufficientHotWallet, http.StatusConflict},
		{ErrHotWalletUnavailable, http.StatusBadGateway},
		{ErrWithdrawalBroadcast, http.StatusBadGateway},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		h.handleError(rec, "test_event", tc.err)
		if rec.Code != tc.want {
			t.Fatalf("expected %d for %v, got %d", tc.want, tc.err, rec.Code)
		}
	}
}

type stubBotSyncer struct {
	synced int
	err    error
}

func (s *stubBotSyncer) SyncBots(_ context.Context) (int, error) {
	return s.synced, s.err
}

type stubResetController struct {
	mu      sync.Mutex
	pauses  int
	resumes int
}

func (r *stubResetController) PauseAndClearRuntime() {
	r.mu.Lock()
	r.pauses++
	r.mu.Unlock()
}

func (r *stubResetController) ResumeAfterReset() {
	r.mu.Lock()
	r.resumes++
	r.mu.Unlock()
}

func TestResetEndpointRejectsInvalidConfirmation(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewService(nil, nil, nil)
	ctrl := &stubResetController{}
	svc.SetResetController(ctrl)
	h := NewHandler(svc, logger)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux, func(next http.Handler) http.Handler { return next })

	for _, body := range []string{
		`{}`,
		`{"confirm":"","reset_real_balances":false}`,
		`{"confirm":"reset_club","reset_real_balances":false}`,
		`{"confirm":"RESET_CLUB ","reset_real_balances":true}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/admin/system/reset-data", bytes.NewBufferString(body))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for body %s, got %d body=%s", body, rec.Code, rec.Body.String())
		}
	}
	if ctrl.pauses != 0 || ctrl.resumes != 0 {
		t.Fatalf("runtime reset controller must not run on invalid confirmation")
	}
}

func TestBotEndpointsEmptyAndUnit(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewService(nil, nil, nil)
	svc.SetBotSyncer(&stubBotSyncer{synced: 100})
	h := NewHandler(svc, logger)
	mux := http.NewServeMux()
	allow := func(next http.Handler) http.Handler { return next }
	h.RegisterRoutes(mux, allow)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/bots/stats", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /api/admin/bots/stats, got %d body=%s", rec.Code, rec.Body.String())
	}
	var stats BotStatsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode bot stats: %v", err)
	}
	if stats.RecentLedger == nil || stats.SharkBlockedUsers == nil {
		t.Fatalf("expected non-nil empty slices in bot stats, got %+v", stats)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/admin/bots/list?limit=20&offset=0", nil)
	listRec := httptest.NewRecorder()
	mux.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /api/admin/bots/list, got %d", listRec.Code)
	}
	var listPage BotListPage
	if err := json.Unmarshal(listRec.Body.Bytes(), &listPage); err != nil {
		t.Fatalf("decode bot list: %v", err)
	}
	if listPage.Items == nil {
		t.Fatalf("expected non-nil items in bot list")
	}

	syncReq := httptest.NewRequest(http.MethodPost, "/api/admin/bots/sync", bytes.NewBufferString(`{}`))
	syncRec := httptest.NewRecorder()
	mux.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /api/admin/bots/sync, got %d", syncRec.Code)
	}
	var syncRes BotSyncResponse
	if err := json.Unmarshal(syncRec.Body.Bytes(), &syncRes); err != nil || syncRes.Synced != 100 {
		t.Fatalf("unexpected sync response: %+v err=%v", syncRes, err)
	}

	for raw, want := range map[string]string{
		"":       "humans",
		"humans": "humans",
		"bots":   "bots",
		"all":    "all",
	} {
		got, err := normalizeUserTypeFilter(raw)
		if err != nil || got != want {
			t.Fatalf("normalizeUserTypeFilter(%q) = (%q, %v), want %q", raw, got, err, want)
		}
	}
	if _, err := normalizeUserTypeFilter("robots"); !errors.Is(err, ErrInvalidUserType) {
		t.Fatalf("expected ErrInvalidUserType, got %v", err)
	}
}

func TestAdminIntegrationFlows(t *testing.T) {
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

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	var adminID, playerID, botID int64
	adminCode, err := auth.GeneratePublicCode()
	if err != nil {
		t.Fatalf("generate admin public code: %v", err)
	}
	playerCode, err := auth.GeneratePublicCode()
	if err != nil {
		t.Fatalf("generate player public code: %v", err)
	}
	botCode, err := auth.GeneratePublicCode()
	if err != nil {
		t.Fatalf("generate bot public code: %v", err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO users (public_code, username, role) VALUES ($1, $2, 'admin') RETURNING id", adminCode, "adm_"+suffix).Scan(&adminID); err != nil {
		t.Fatalf("insert admin user: %v", err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO users (public_code, username, display_name, role, is_bot) VALUES ($1, $2, $3, 'player', FALSE) RETURNING id", playerCode, "pl_"+suffix, "Ali%Test_"+suffix).Scan(&playerID); err != nil {
		t.Fatalf("insert player user: %v", err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO users (public_code, username, role, is_bot) VALUES ($1, $2, 'player', TRUE) RETURNING id", botCode, "bot_"+suffix).Scan(&botID); err != nil {
		t.Fatalf("insert bot user: %v", err)
	}
	for _, uid := range []int64{adminID, playerID, botID} {
		if _, err := pool.Exec(ctx, "INSERT INTO wallets (user_id, balance, locked_balance, wager_remaining) VALUES ($1, 100.0, 20.0, 0)", uid); err != nil {
			t.Fatalf("insert wallet %d: %v", uid, err)
		}
	}

	var gameID int16
	if err := pool.QueryRow(ctx, "SELECT id FROM games WHERE code = 'checkers'").Scan(&gameID); err != nil {
		t.Fatalf("query checkers game id: %v", err)
	}
	var origCommission, origMinStake, origMaxStake string
	var origActive bool
	if err := pool.QueryRow(ctx, "SELECT commission_pct::text, min_stake::text, max_stake::text, is_active FROM games WHERE id = $1", gameID).Scan(&origCommission, &origMinStake, &origMaxStake, &origActive); err != nil {
		t.Fatalf("query original game config: %v", err)
	}
	var origMinDeposit string
	if err := pool.QueryRow(ctx, "SELECT value FROM system_settings WHERE key = 'min_deposit'").Scan(&origMinDeposit); err != nil {
		t.Fatalf("query original min_deposit: %v", err)
	}

	var tableID int64
	var tournamentID int64
	var rejectWdID, approveWdID int64
	tableName := "AuditRing_" + suffix
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if tableID > 0 {
			_, _ = pool.Exec(cleanupCtx, "DELETE FROM poker_table_seats WHERE table_id = $1", tableID)
			_, _ = pool.Exec(cleanupCtx, "DELETE FROM poker_hands WHERE table_id = $1", tableID)
			_, _ = pool.Exec(cleanupCtx, "DELETE FROM poker_tables WHERE id = $1", tableID)
		}
		if tournamentID > 0 {
			_, _ = pool.Exec(cleanupCtx, "DELETE FROM tournaments WHERE id = $1", tournamentID)
		}
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM transactions WHERE user_id = ANY($1)", []int64{adminID, playerID, botID})
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM crypto_transfers WHERE user_id = ANY($1)", []int64{adminID, playerID, botID})
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM wallets WHERE user_id = ANY($1)", []int64{adminID, playerID, botID})
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM users WHERE id = ANY($1)", []int64{adminID, playerID, botID})
		_, _ = pool.Exec(cleanupCtx, "UPDATE games SET commission_pct = $1, min_stake = $2, max_stake = $3, is_active = $4 WHERE id = $5", origCommission, origMinStake, origMaxStake, origActive, gameID)
		_, _ = pool.Exec(cleanupCtx, "UPDATE system_settings SET value = $1 WHERE key = 'min_deposit'", origMinDeposit)
	})

	walletSvc := wallet.NewService(pool)
	tournamentSvc := tournament.NewService(pool, walletSvc, nil, time.Minute, logger)
	reloader := &stubReloader{}
	telemetry := &stubTelemetry{
		balance:  decimal.RequireFromString("42.500000000"),
		hotAddr:  "EQHotAuditAddr",
		coldAddr: "EQColdAuditAddr",
	}

	sender := &stubWithdrawalSender{
		balance: decimal.RequireFromString("3.049999999"),
		txHash:  "auto_tx_" + suffix,
	}
	svc := NewService(pool, walletSvc, tournamentSvc)
	svc.SetAppEnv(config.EnvProd)
	svc.SetPokerReloader(reloader)
	svc.SetWalletTelemetry(telemetry)
	svc.SetWithdrawalSender(sender)
	svc.SetLogger(logger)

	h := NewHandler(svc, logger)
	mux := http.NewServeMux()
	authSvc := auth.NewService(pool, auth.Config{
		AppEnv:         config.EnvProd,
		JWTSecret:      "player-secret-for-test-only",
		AdminJWTSecret: "admin-secret-for-test-only",
		JWTTTL:         time.Hour,
	}, logger)
	h.RegisterRoutes(mux, authSvc.RequireAdminAuth)

	adminEmail := "adm_" + suffix + "@example.com"
	adminPass := "StrongPass!" + suffix
	pwHash, err := bcrypt.GenerateFromPassword([]byte(adminPass), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash test password: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO user_identities (user_id, provider, provider_uid, password_hash) VALUES ($1, 'email', $2, $3)", adminID, adminEmail, string(pwHash)); err != nil {
		t.Fatalf("insert admin identity: %v", err)
	}

	loginRes, err := authSvc.AuthenticateAdmin(ctx, adminEmail, adminPass)
	if err != nil {
		t.Fatalf("authenticate admin: %v", err)
	}
	doReq := func(method string, path string, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+loginRes.Token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	unauthRec := httptest.NewRecorder()
	mux.ServeHTTP(unauthRec, httptest.NewRequest(http.MethodGet, "/api/admin/dashboard", nil))
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", unauthRec.Code)
	}

	createBody := fmt.Sprintf(`{"name":%q,"max_seats":9,"small_blind":"0.05","big_blind":0.10,"min_buy_in":"2","max_buy_in":"10","rake_pct":"5.00","rake_cap":"0.50"}`, tableName)
	createRec := doReq(http.MethodPost, "/api/admin/poker-tables", createBody)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create poker table failed: status=%d body=%s", createRec.Code, createRec.Body.String())
	}
	var createdTable AdminPokerTable
	if err := json.Unmarshal(createRec.Body.Bytes(), &createdTable); err != nil {
		t.Fatalf("decode created table: %v", err)
	}
	tableID = createdTable.ID
	if createdTable.MaxSeats != 9 || createdTable.SmallBlind != "0.050000000" || !createdTable.IsActive {
		t.Fatalf("unexpected created table: %+v", createdTable)
	}
	if calls := reloader.Calls(); len(calls) != 1 || calls[0] != tableID {
		t.Fatalf("expected ReloadTable(%d) called once, got %v", tableID, calls)
	}

	dupRec := doReq(http.MethodPost, "/api/admin/poker-tables", createBody)
	if dupRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate table name, got %d", dupRec.Code)
	}

	if _, err := pool.Exec(ctx, "INSERT INTO poker_table_seats (table_id, seat_index, user_id, locked_buy_in, stack) VALUES ($1, 7, $2, 2, 2)", tableID, playerID); err != nil {
		t.Fatalf("insert player seat: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO poker_table_seats (table_id, seat_index, user_id, locked_buy_in, stack) VALUES ($1, 1, $2, 2, 2)", tableID, botID); err != nil {
		t.Fatalf("insert bot seat: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO poker_hands (table_id, hand_number, pot_total, rake_amount, rng_seed_hash) VALUES ($1, 1, 10, 0.400000000, 'hash')", tableID); err != nil {
		t.Fatalf("insert poker hand: %v", err)
	}

	shrinkConflict := doReq(http.MethodPatch, fmt.Sprintf("/api/admin/poker-tables/%d", tableID), `{"max_seats":5}`)
	if shrinkConflict.Code != http.StatusConflict {
		t.Fatalf("expected 409 shrinking occupied seat 7 to 5-max, got %d body=%s", shrinkConflict.Code, shrinkConflict.Body.String())
	}

	patchRec := doReq(http.MethodPatch, fmt.Sprintf("/api/admin/poker-tables/%d", tableID), `{"is_active":false,"rake_cap":"0.75"}`)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch poker table failed: status=%d body=%s", patchRec.Code, patchRec.Body.String())
	}
	var updatedTable AdminPokerTable
	if err := json.Unmarshal(patchRec.Body.Bytes(), &updatedTable); err != nil {
		t.Fatalf("decode updated table: %v", err)
	}
	if updatedTable.IsActive || updatedTable.RakeCap != "0.750000000" || updatedTable.OccupiedSeats != 2 || updatedTable.HandCount != 1 || updatedTable.RakeEarned != "0.400000000" {
		t.Fatalf("unexpected updated table: %+v", updatedTable)
	}
	if calls := reloader.Calls(); len(calls) != 2 || calls[1] != tableID {
		t.Fatalf("expected ReloadTable(%d) called twice, got %v", tableID, calls)
	}

	listTablesRec := doReq(http.MethodGet, "/api/admin/poker-tables", "")
	if listTablesRec.Code != http.StatusOK {
		t.Fatalf("list poker tables failed: status=%d", listTablesRec.Code)
	}

	var baselineUsers, baselinePokerPlayers int64
	if err := pool.QueryRow(ctx, "SELECT (SELECT COUNT(*) FROM users WHERE is_bot = FALSE), (SELECT COUNT(*) FROM poker_table_seats pts JOIN users u ON u.id = pts.user_id WHERE u.is_bot = FALSE)").Scan(&baselineUsers, &baselinePokerPlayers); err != nil {
		t.Fatalf("query baseline prod counts: %v", err)
	}
	var devUsers, devPokerPlayers int64
	if err := pool.QueryRow(ctx, "SELECT (SELECT COUNT(*) FROM users), (SELECT COUNT(*) FROM poker_table_seats)").Scan(&devUsers, &devPokerPlayers); err != nil {
		t.Fatalf("query baseline dev counts: %v", err)
	}

	if _, err := pool.Exec(ctx, "INSERT INTO transactions (user_id, type, amount, balance_after, status) VALUES ($1, 'commission', 0.600000000, 100.0, 'completed')", playerID); err != nil {
		t.Fatalf("insert commission tx: %v", err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO crypto_transfers (user_id, direction, wallet_address, amount, status) VALUES ($1, 'withdraw', 'UQTestReject', 5.0, 'manual_review') RETURNING id", playerID).Scan(&rejectWdID); err != nil {
		t.Fatalf("insert reject withdraw: %v", err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO crypto_transfers (user_id, direction, wallet_address, amount, status) VALUES ($1, 'withdraw', 'UQTestApprove', 3.0, 'manual_review') RETURNING id", playerID).Scan(&approveWdID); err != nil {
		t.Fatalf("insert approve withdraw: %v", err)
	}

	dashProdRec := doReq(http.MethodGet, "/api/admin/dashboard", "")
	if dashProdRec.Code != http.StatusOK {
		t.Fatalf("dashboard prod failed: status=%d body=%s", dashProdRec.Code, dashProdRec.Body.String())
	}
	var dashProd DashboardStats
	if err := json.Unmarshal(dashProdRec.Body.Bytes(), &dashProd); err != nil {
		t.Fatalf("decode dashboard prod: %v", err)
	}
	if dashProd.TotalUsers != baselineUsers || dashProd.ActivePokerPlayers != baselinePokerPlayers {
		t.Fatalf("expected bots excluded in prod dashboard: got users=%d/%d poker=%d/%d", dashProd.TotalUsers, baselineUsers, dashProd.ActivePokerPlayers, baselinePokerPlayers)
	}
	if dashProd.PendingManualWithdrawals < 2 || dashProd.HotWalletBalance != "42.500000000" || dashProd.HotWalletAddress != "EQHotAuditAddr" || dashProd.ColdWalletAddress != "EQColdAuditAddr" {
		t.Fatalf("unexpected dashboard telemetry: %+v", dashProd)
	}
	if dashProd.TotalCommissionRevenue != dashProd.PlatformCommission {
		t.Fatalf("expected total_commission_revenue and platform_commission to match: %s vs %s", dashProd.TotalCommissionRevenue, dashProd.PlatformCommission)
	}
	rev, err := decimal.NewFromString(dashProd.TotalCommissionRevenue)
	if err != nil || rev.LessThan(decimal.RequireFromString("1.000000000")) {
		t.Fatalf("expected commission revenue >= 1.0 (match commission + poker rake), got %s (err=%v)", dashProd.TotalCommissionRevenue, err)
	}

	svc.SetAppEnv(config.EnvDev)
	telemetry.balanceErr = errors.New("rpc down")
	dashDev, err := svc.GetDashboard(ctx)
	if err != nil {
		t.Fatalf("dashboard dev failed: %v", err)
	}
	if dashDev.TotalUsers != devUsers || dashDev.ActivePokerPlayers != devPokerPlayers {
		t.Fatalf("expected bots included in dev dashboard: got users=%d/%d poker=%d/%d", dashDev.TotalUsers, devUsers, dashDev.ActivePokerPlayers, devPokerPlayers)
	}
	if dashDev.HotWalletBalance != "0.000000000" {
		t.Fatalf("expected fallback 0 balance on telemetry error, got %s", dashDev.HotWalletBalance)
	}
	svc.SetAppEnv(config.EnvProd)

	wdListRec := doReq(http.MethodGet, "/api/admin/withdrawals?status=manual_review", "")
	if wdListRec.Code != http.StatusOK {
		t.Fatalf("list withdrawals failed: status=%d", wdListRec.Code)
	}

	shortRejectRec := doReq(http.MethodPost, fmt.Sprintf("/api/admin/withdrawals/%d/reject", rejectWdID), `{"reason":"ab"}`)
	if shortRejectRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for short reject reason, got %d body=%s", shortRejectRec.Code, shortRejectRec.Body.String())
	}
	emptyRejectRec := doReq(http.MethodPost, fmt.Sprintf("/api/admin/withdrawals/%d/reject", rejectWdID), `{}`)
	if emptyRejectRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty reject reason, got %d body=%s", emptyRejectRec.Code, emptyRejectRec.Body.String())
	}

	rejectRec := doReq(http.MethodPost, fmt.Sprintf("/api/admin/withdrawals/%d/reject", rejectWdID), `{"reason":"shubhali faoliyat"}`)
	if rejectRec.Code != http.StatusOK {
		t.Fatalf("reject withdrawal failed: status=%d body=%s", rejectRec.Code, rejectRec.Body.String())
	}
	var savedReason, savedRejectionReason, savedStatus string
	if err := pool.QueryRow(ctx, "SELECT status, COALESCE(error_message, ''), COALESCE(rejection_reason, '') FROM crypto_transfers WHERE id = $1", rejectWdID).Scan(&savedStatus, &savedReason, &savedRejectionReason); err != nil {
		t.Fatalf("query rejected withdrawal: %v", err)
	}
	if savedStatus != "rejected" || savedReason != "shubhali faoliyat" || savedRejectionReason != "shubhali faoliyat" {
		t.Fatalf("unexpected rejected withdrawal state: (%q, %q, %q)", savedStatus, savedReason, savedRejectionReason)
	}
	playerTxs, err := walletSvc.ListTransactions(ctx, playerID, "withdraw_refund", 10, 0)
	if err != nil {
		t.Fatalf("list player transactions: %v", err)
	}
	if len(playerTxs) == 0 || playerTxs[0].RejectionReason != "shubhali faoliyat" {
		t.Fatalf("expected rejection_reason exposed in player wallet transactions, got %+v", playerTxs)
	}

	lowBalRec := doReq(http.MethodPost, fmt.Sprintf("/api/admin/withdrawals/%d/approve", approveWdID), `{}`)
	if lowBalRec.Code != http.StatusConflict || !strings.Contains(lowBalRec.Body.String(), "Hot hamyonda mablag' yetarli emas") {
		t.Fatalf("expected 409 insufficient hot wallet error, got status=%d body=%s", lowBalRec.Code, lowBalRec.Body.String())
	}
	var afterLowStatus string
	if err := pool.QueryRow(ctx, "SELECT status FROM crypto_transfers WHERE id = $1", approveWdID).Scan(&afterLowStatus); err != nil {
		t.Fatalf("query withdrawal after low hot balance: %v", err)
	}
	if afterLowStatus != "manual_review" || sender.CallCount() != 0 {
		t.Fatalf("expected status untouched manual_review and 0 sends, got status=%s calls=%d", afterLowStatus, sender.CallCount())
	}

	sender.balance = decimal.RequireFromString("10.000000000")
	sender.sendErr = errors.New("ton liteclient timeout")
	failApproveRec := doReq(http.MethodPost, fmt.Sprintf("/api/admin/withdrawals/%d/approve", approveWdID), ``)
	if failApproveRec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on broadcast failure, got status=%d body=%s", failApproveRec.Code, failApproveRec.Body.String())
	}
	var failStatus, failErrMsg string
	if err := pool.QueryRow(ctx, "SELECT status, COALESCE(error_message, '') FROM crypto_transfers WHERE id = $1", approveWdID).Scan(&failStatus, &failErrMsg); err != nil {
		t.Fatalf("query withdrawal after broadcast failure: %v", err)
	}
	if failStatus != "manual_review" || !strings.Contains(failErrMsg, "ton liteclient timeout") {
		t.Fatalf("expected status manual_review with saved error_message, got (%q, %q)", failStatus, failErrMsg)
	}

	sender.sendErr = nil
	approveRec := doReq(http.MethodPost, fmt.Sprintf("/api/admin/withdrawals/%d/approve", approveWdID), ``)
	if approveRec.Code != http.StatusOK {
		t.Fatalf("approve withdrawal failed: status=%d body=%s", approveRec.Code, approveRec.Body.String())
	}
	var approveResp ApproveWithdrawalResult
	if err := json.Unmarshal(approveRec.Body.Bytes(), &approveResp); err != nil {
		t.Fatalf("decode approve response: %v", err)
	}
	if approveResp.TransferID != approveWdID || approveResp.Status != "sent" || approveResp.TxHash != "auto_tx_"+suffix {
		t.Fatalf("unexpected approve response: %+v", approveResp)
	}
	wantComment := fmt.Sprintf("withdraw_%d", approveWdID)
	if sender.calls[len(sender.calls)-1].comment != wantComment {
		t.Fatalf("expected transfer comment %q, got %q", wantComment, sender.calls[len(sender.calls)-1].comment)
	}

	settingsRec := doReq(http.MethodPatch, "/api/admin/settings", `{"min_deposit":1.75}`)
	if settingsRec.Code != http.StatusOK {
		t.Fatalf("patch settings failed: status=%d body=%s", settingsRec.Code, settingsRec.Body.String())
	}

	gameRec := doReq(http.MethodPatch, fmt.Sprintf("/api/admin/games/%d", gameID), `{"commission_pct":"5.50","min_stake":"0.20","max_stake":"50.00","is_active":true}`)
	if gameRec.Code != http.StatusOK {
		t.Fatalf("patch game failed: status=%d body=%s", gameRec.Code, gameRec.Body.String())
	}

	startsAt := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	tourRec := doReq(http.MethodPost, "/api/admin/tournaments", fmt.Sprintf(`{"game_code":"checkers","title":"Audit Cup","entry_fee":"1.00","max_players":8,"starts_at":%q}`, startsAt))
	if tourRec.Code != http.StatusCreated {
		t.Fatalf("create tournament failed: status=%d body=%s", tourRec.Code, tourRec.Body.String())
	}
	var createdTour tournament.Tournament
	if err := json.Unmarshal(tourRec.Body.Bytes(), &createdTour); err != nil {
		t.Fatalf("decode tournament: %v", err)
	}
	tournamentID = createdTour.ID
	cancelTourRec := doReq(http.MethodPost, fmt.Sprintf("/api/admin/tournaments/%d/cancel", tournamentID), `{}`)
	if cancelTourRec.Code != http.StatusOK {
		t.Fatalf("cancel tournament failed: status=%d body=%s", cancelTourRec.Code, cancelTourRec.Body.String())
	}

	usersRec := doReq(http.MethodGet, "/api/admin/users?search="+strings.ReplaceAll("Ali%Test_"+suffix, "%", "%25")+"&limit=20&offset=0", "")
	if usersRec.Code != http.StatusOK {
		t.Fatalf("list users failed: status=%d body=%s", usersRec.Code, usersRec.Body.String())
	}
	var page UsersPage
	if err := json.Unmarshal(usersRec.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode users page: %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != playerID {
		t.Fatalf("unexpected search result: %+v", page)
	}

	missingBoolRec := doReq(http.MethodPatch, fmt.Sprintf("/api/admin/users/%d/block", playerID), `{}`)
	if missingBoolRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when is_blocked omitted, got %d", missingBoolRec.Code)
	}
	selfBlockRec := doReq(http.MethodPatch, fmt.Sprintf("/api/admin/users/%d/block", adminID), `{"is_blocked":true}`)
	if selfBlockRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for self-block, got %d", selfBlockRec.Code)
	}
	blockRec := doReq(http.MethodPatch, fmt.Sprintf("/api/admin/users/%d/block", playerID), `{"is_blocked":true}`)
	if blockRec.Code != http.StatusOK {
		t.Fatalf("expected 200 blocking player, got %d", blockRec.Code)
	}

	creditRec := doReq(http.MethodPost, fmt.Sprintf("/api/admin/users/%d/balance", playerID), `{"amount":"15.5","type":"credit","add_wager":true,"note":"audit_credit"}`)
	if creditRec.Code != http.StatusOK {
		t.Fatalf("expected 200 crediting user balance, got %d body=%s", creditRec.Code, creditRec.Body.String())
	}
	debitRec := doReq(http.MethodPost, fmt.Sprintf("/api/admin/users/%d/balance", playerID), `{"amount":"5.5","type":"debit","add_wager":false,"note":"audit_debit"}`)
	if debitRec.Code != http.StatusOK {
		t.Fatalf("expected 200 debiting user balance, got %d body=%s", debitRec.Code, debitRec.Body.String())
	}
	overDebitRec := doReq(http.MethodPost, fmt.Sprintf("/api/admin/users/%d/balance", playerID), `{"amount":"99999","type":"debit","add_wager":false,"note":"audit_over_debit"}`)
	if overDebitRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 on negative balance debit, got %d body=%s", overDebitRec.Code, overDebitRec.Body.String())
	}

	botStatsRec := doReq(http.MethodGet, "/api/admin/bots/stats", "")
	if botStatsRec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /api/admin/bots/stats, got %d body=%s", botStatsRec.Code, botStatsRec.Body.String())
	}
	var botStats BotStatsResponse
	if err := json.Unmarshal(botStatsRec.Body.Bytes(), &botStats); err != nil {
		t.Fatalf("decode bot stats: %v", err)
	}

	badBotCfgRec := doReq(http.MethodPatch, "/api/admin/bots/config", `{"bots_giveback_share_pct":"40.0"}`)
	if badBotCfgRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for out-of-range giveback share pct, got %d", badBotCfgRec.Code)
	}
	goodBotCfgRec := doReq(http.MethodPatch, "/api/admin/bots/config", `{"bots_enabled":true,"bots_giveback_share_pct":"82.5","bots_max_single_giveback_share_pct":"20.0"}`)
	if goodBotCfgRec.Code != http.StatusOK {
		t.Fatalf("expected 200 updating bot config, got %d body=%s", goodBotCfgRec.Code, goodBotCfgRec.Body.String())
	}

	if _, err := pool.Exec(ctx, `
		INSERT INTO human_bot_profile (user_id, consecutive_wins_vs_apex, shark_blocked_until)
		VALUES ($1, 3, NOW() + INTERVAL '24 hours')
		ON CONFLICT (user_id) DO UPDATE SET consecutive_wins_vs_apex = 3, shark_blocked_until = NOW() + INTERVAL '24 hours'
	`, playerID); err != nil {
		t.Fatalf("seed shark block: %v", err)
	}
	unblockSharkRec := doReq(http.MethodPost, fmt.Sprintf("/api/admin/bots/unblock-shark/%d", playerID), `{}`)
	if unblockSharkRec.Code != http.StatusOK {
		t.Fatalf("expected 200 unblocking shark user, got %d body=%s", unblockSharkRec.Code, unblockSharkRec.Body.String())
	}

	if _, err := pool.Exec(ctx, `
		INSERT INTO users (public_code, username, display_name, role, is_bot)
		VALUES ($1, $2, 'Bot One', 'player', TRUE)
		ON CONFLICT (username) DO NOTHING
	`, "B"+suffix, "bot_test_"+suffix); err != nil {
		t.Fatalf("seed test bot: %v", err)
	}
	humansOnlyRec := doReq(http.MethodGet, "/api/admin/users?search=bot_test_"+suffix+"&user_type=humans", "")
	if humansOnlyRec.Code != http.StatusOK {
		t.Fatalf("list humans failed: status=%d", humansOnlyRec.Code)
	}
	var humansPage UsersPage
	if err := json.Unmarshal(humansOnlyRec.Body.Bytes(), &humansPage); err != nil {
		t.Fatalf("decode humans page: %v", err)
	}
	if humansPage.Total != 0 {
		t.Fatalf("expected 0 humans matching bot username, got %d", humansPage.Total)
	}
	botsOnlyRec := doReq(http.MethodGet, "/api/admin/users?search=bot_test_"+suffix+"&user_type=bots", "")
	if botsOnlyRec.Code != http.StatusOK {
		t.Fatalf("list bots via users failed: status=%d", botsOnlyRec.Code)
	}
	var botsUsersPage UsersPage
	if err := json.Unmarshal(botsOnlyRec.Body.Bytes(), &botsUsersPage); err != nil {
		t.Fatalf("decode bots users page: %v", err)
	}
	if botsUsersPage.Total != 1 {
		t.Fatalf("expected 1 bot matching bot username, got %d", botsUsersPage.Total)
	}

	botsListRec := doReq(http.MethodGet, "/api/admin/bots/list?limit=20&offset=0", "")
	if botsListRec.Code != http.StatusOK {
		t.Fatalf("list bots failed: status=%d body=%s", botsListRec.Code, botsListRec.Body.String())
	}
	syncRec := doReq(http.MethodPost, "/api/admin/bots/sync", `{}`)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("sync bots failed: status=%d body=%s", syncRec.Code, syncRec.Body.String())
	}
}
