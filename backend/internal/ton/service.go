package ton

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/config"
	"pvp-platform/backend/internal/wallet"
)

const (
	settingMinDeposit          = "min_deposit"
	settingAutoWithdrawLimit   = "auto_withdraw_limit"
	settingHotWalletMaxBalance = "hot_wallet_max_balance"

	directionIn       = "in"
	directionWithdraw = "withdraw"

	statusConfirmed    = "confirmed"
	statusPending      = "pending"
	statusQueued       = "queued"
	statusSending      = "sending"
	statusManualReview = "manual_review"

	moneyScale         int32 = 9
	defaultPollRows          = 20
	devFaucetWallet          = "dev_faucet"
	maxErrorMessageLen       = 500
)

var (
	ErrDevEndpointDisabled   = errors.New("dev deposit endpoint is disabled")
	ErrInvalidAmount         = errors.New("amount must be positive with at most 9 decimal places")
	ErrHotWalletUnconfigured = errors.New("Hot hamyon sozlanmagan")

	depositMemoPattern       = regexp.MustCompile(`^dep_(\d+)$`)
	publicDepositMemoPattern = regexp.MustCompile(`(?i)^dep_([2-9a-hj-np-z]{8})$`)
	digitsOnlyPattern        = regexp.MustCompile(`^\d+$`)
	gasReserve               = decimal.RequireFromString("0.050000000")
	maxMoneyAmount           = decimal.RequireFromString("99999999999.999999999")
)

type DepositCallback func(ctx context.Context, userID int64, amount decimal.Decimal, cryptoTxID int64)

type Config struct {
	AppEnv               string
	Network              string
	HotWalletAddress     string
	ColdWalletAddress    string
	PollInterval         time.Duration
	WithdrawPollInterval time.Duration
	SweepInterval        time.Duration
}

type DepositInfo struct {
	DestinationAddress string `json:"destination_address"`
	Memo               string `json:"memo"`
	MinDeposit         string `json:"min_deposit"`
	Network            string `json:"network"`
}

type Service struct {
	pool               *pgxpool.Pool
	walletService      *wallet.Service
	fetcher            TransactionFetcher
	sender             WalletSender
	cfg                Config
	onDepositConfirmed DepositCallback
	logger             *slog.Logger
}

type withdrawRecord struct {
	id      int64
	address string
	amount  decimal.Decimal
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func NewService(
	pool *pgxpool.Pool,
	walletService *wallet.Service,
	fetcher TransactionFetcher,
	sender WalletSender,
	cfg Config,
	onDepositConfirmed DepositCallback,
	logger *slog.Logger,
) *Service {
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 10 * time.Second
	}
	if cfg.WithdrawPollInterval <= 0 {
		cfg.WithdrawPollInterval = 15 * time.Second
	}
	if cfg.SweepInterval <= 0 {
		cfg.SweepInterval = 5 * time.Minute
	}
	return &Service{
		pool:               pool,
		walletService:      walletService,
		fetcher:            fetcher,
		sender:             sender,
		cfg:                cfg,
		onDepositConfirmed: onDepositConfirmed,
		logger:             logger,
	}
}

func (s *Service) GetDepositInfo(ctx context.Context, userID int64) (DepositInfo, error) {
	minDeposit, err := readDecimalSetting(ctx, s.pool, settingMinDeposit)
	if err != nil {
		return DepositInfo{}, err
	}
	publicCode, err := s.getPublicCode(ctx, userID)
	if err != nil {
		return DepositInfo{}, err
	}

	return DepositInfo{
		DestinationAddress: s.cfg.HotWalletAddress,
		Memo:               formatDepositMemo(publicCode),
		MinDeposit:         minDeposit.StringFixed(moneyScale),
		Network:            s.cfg.Network,
	}, nil
}

func (s *Service) StartPoller(ctx context.Context) {
	depositTicker := time.NewTicker(s.cfg.PollInterval)
	withdrawTicker := time.NewTicker(s.cfg.WithdrawPollInterval)
	sweepTicker := time.NewTicker(s.cfg.SweepInterval)
	defer depositTicker.Stop()
	defer withdrawTicker.Stop()
	defer sweepTicker.Stop()

	s.logger.Info(
		"ton_poller_started",
		"deposit_interval", s.cfg.PollInterval.String(),
		"withdraw_interval", s.cfg.WithdrawPollInterval.String(),
		"sweep_interval", s.cfg.SweepInterval.String(),
		"network", s.cfg.Network,
	)

	for {
		select {
		case <-ctx.Done():
			s.logger.Info("ton_poller_stopped")
			return
		case <-depositTicker.C:
			cycleCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			if err := s.PollDeposits(cycleCtx); err != nil {
				s.logger.Error("ton_deposit_poll_failed", "error", err)
			}
			cancel()
		case <-withdrawTicker.C:
			cycleCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
			if err := s.ProcessPendingWithdrawals(cycleCtx); err != nil {
				s.logger.Error("ton_withdraw_poll_failed", "error", err)
			}
			cancel()
		case <-sweepTicker.C:
			cycleCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
			if err := s.CheckAndSweepHotWallet(cycleCtx); err != nil {
				s.logger.Error("ton_hot_wallet_sweep_failed", "error", err)
			}
			cancel()
		}
	}
}

func (s *Service) PollDeposits(ctx context.Context) error {
	if s.fetcher == nil || s.cfg.HotWalletAddress == "" {
		return nil
	}

	txs, err := s.fetcher.FetchTransactions(ctx, s.cfg.HotWalletAddress, defaultPollRows)
	if err != nil {
		return err
	}

	for _, tx := range txs {
		if _, err := s.ProcessIncomingDeposit(ctx, tx); err != nil {
			s.logger.Error("ton_process_deposit_failed", "tx_hash", tx.Hash, "error", err)
		}
	}

	return nil
}

func (s *Service) ProcessIncomingDeposit(ctx context.Context, tx IncomingTransaction) (bool, error) {
	userID, memo, ok, err := s.resolveDepositMemo(ctx, tx.Memo)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}

	txHash := strings.TrimSpace(tx.Hash)
	if txHash == "" || len(txHash) > 128 {
		return false, nil
	}

	amount, err := nanoTONToTON(tx.ValueNano)
	if err != nil || amount.LessThanOrEqual(decimal.Zero) {
		return false, nil
	}

	minDeposit, err := readDecimalSetting(ctx, s.pool, settingMinDeposit)
	if err != nil {
		return false, err
	}
	if amount.LessThan(minDeposit) {
		return false, nil
	}

	source := strings.TrimSpace(tx.Source)
	if source == "" || len(source) > 128 {
		source = "unknown"
	}

	transferID, credited, err := s.creditConfirmedDeposit(ctx, userID, amount, txHash, source, memo)
	if err != nil || !credited {
		return false, err
	}

	s.logger.Info("ton_deposit_confirmed", "user_id", userID, "transfer_id", transferID, "tx_hash", txHash, "amount", amount.StringFixed(moneyScale))
	return true, nil
}

func (s *Service) DevDeposit(ctx context.Context, userID int64, amount decimal.Decimal) (int64, error) {
	if s.cfg.AppEnv != config.EnvDev {
		return 0, ErrDevEndpointDisabled
	}
	if amount.LessThanOrEqual(decimal.Zero) || amount.GreaterThan(maxMoneyAmount) || !amount.Equal(amount.Round(moneyScale)) {
		return 0, ErrInvalidAmount
	}

	publicCode, err := s.getPublicCode(ctx, userID)
	if err != nil {
		return 0, err
	}
	txHash := fmt.Sprintf("dev_%d_%d", userID, time.Now().UnixNano())
	transferID, credited, err := s.creditConfirmedDeposit(ctx, userID, amount, txHash, devFaucetWallet, formatDepositMemo(publicCode))
	if err != nil {
		return 0, err
	}
	if !credited {
		return 0, fmt.Errorf("dev deposit was not credited")
	}

	s.logger.Info("dev_deposit_confirmed", "user_id", userID, "transfer_id", transferID, "amount", amount.StringFixed(moneyScale))
	return transferID, nil
}

func (s *Service) ProcessPendingWithdrawals(ctx context.Context) error {
	if err := s.classifyPendingWithdrawals(ctx); err != nil {
		return err
	}
	if s.sender == nil {
		return nil
	}
	return s.dispatchQueuedWithdrawals(ctx)
}

func (s *Service) CheckAndSweepHotWallet(ctx context.Context) error {
	if s.sender == nil || s.cfg.ColdWalletAddress == "" {
		return nil
	}

	maxBalance, err := readDecimalSetting(ctx, s.pool, settingHotWalletMaxBalance)
	if err != nil {
		return err
	}

	balance, err := s.sender.GetBalance(ctx)
	if err != nil {
		return err
	}

	targetKeep := maxBalance
	if targetKeep.LessThan(gasReserve) {
		targetKeep = gasReserve
	}
	excess := balance.Sub(targetKeep)
	if excess.LessThanOrEqual(gasReserve) {
		return nil
	}

	txHash, err := s.sender.SendTON(ctx, s.cfg.ColdWalletAddress, excess, "auto_sweep")
	if err != nil {
		return err
	}

	s.logger.Info("ton_hot_wallet_swept", "amount", excess.StringFixed(moneyScale), "tx_hash", txHash)
	return nil
}

func (s *Service) HotWalletBalance(ctx context.Context) (decimal.Decimal, error) {
	if s.sender == nil {
		return decimal.Zero, nil
	}
	return s.sender.GetBalance(ctx)
}

func (s *Service) GetWalletBalance(ctx context.Context) (decimal.Decimal, error) {
	if s.sender == nil {
		return decimal.Zero, ErrHotWalletUnconfigured
	}
	return s.sender.GetBalance(ctx)
}

func (s *Service) SendTON(ctx context.Context, destination string, amount decimal.Decimal, comment string) (string, error) {
	if s.sender == nil {
		return "", ErrHotWalletUnconfigured
	}
	return s.sender.SendTON(ctx, destination, amount, comment)
}

func (s *Service) HotWalletAddress() string {
	return s.cfg.HotWalletAddress
}

func (s *Service) ColdWalletAddress() string {
	return s.cfg.ColdWalletAddress
}

func (s *Service) creditConfirmedDeposit(ctx context.Context, userID int64, amount decimal.Decimal, txHash string, walletAddress string, memo string) (int64, bool, error) {
	dbTx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, false, fmt.Errorf("begin deposit transaction: %w", err)
	}

	defer func() {
		_ = dbTx.Rollback(ctx)
	}()

	var userExists bool
	if err := dbTx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)", userID).Scan(&userExists); err != nil {
		return 0, false, fmt.Errorf("check deposit user: %w", err)
	}
	if !userExists {
		return 0, false, nil
	}

	var transferID int64
	err = dbTx.QueryRow(ctx, `
		INSERT INTO crypto_transfers (user_id, direction, tx_hash, wallet_address, memo, amount, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (tx_hash) DO NOTHING
		RETURNING id
	`, userID, directionIn, txHash, walletAddress, memo, amount.StringFixed(moneyScale), statusConfirmed).Scan(&transferID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("insert deposit transfer: %w", err)
	}

	if err := s.walletService.CreditDepositTx(ctx, dbTx, userID, amount, transferID); err != nil {
		return 0, false, err
	}

	if err := dbTx.Commit(ctx); err != nil {
		return 0, false, fmt.Errorf("commit deposit transaction: %w", err)
	}

	if s.onDepositConfirmed != nil {
		s.onDepositConfirmed(ctx, userID, amount, transferID)
	}

	return transferID, true, nil
}

func (s *Service) getPublicCode(ctx context.Context, userID int64) (string, error) {
	var publicCode string
	if err := s.pool.QueryRow(ctx, "SELECT public_code FROM users WHERE id = $1", userID).Scan(&publicCode); err != nil {
		return "", fmt.Errorf("query deposit user public code: %w", err)
	}
	return publicCode, nil
}

func (s *Service) resolveDepositMemo(ctx context.Context, memo string) (int64, string, bool, error) {
	trimmed := strings.TrimSpace(memo)
	if userID, ok := parseDepositMemo(trimmed); ok {
		return userID, trimmed, true, nil
	}
	publicCode, ok := parseDepositPublicCode(trimmed)
	if !ok {
		return 0, "", false, nil
	}
	var userID int64
	if err := s.pool.QueryRow(ctx, "SELECT id FROM users WHERE public_code = $1", publicCode).Scan(&userID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, "", false, nil
		}
		return 0, "", false, fmt.Errorf("lookup deposit user by public code: %w", err)
	}
	return userID, "dep_" + publicCode, true, nil
}

func (s *Service) classifyPendingWithdrawals(ctx context.Context) error {
	ids, err := s.listWithdrawIDsByStatus(ctx, statusPending, 20)
	if err != nil {
		return err
	}

	for _, transferID := range ids {
		status, err := s.classifyWithdraw(ctx, transferID)
		if err != nil {
			s.logger.Error("ton_classify_withdraw_failed", "transfer_id", transferID, "error", err)
			continue
		}
		if status != "" {
			s.logger.Info("ton_withdraw_classified", "transfer_id", transferID, "status", status)
		}
	}

	return nil
}

func (s *Service) classifyWithdraw(ctx context.Context, transferID int64) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", fmt.Errorf("begin classify withdraw tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	autoLimit, err := readDecimalSetting(ctx, tx, settingAutoWithdrawLimit)
	if err != nil {
		return "", err
	}

	var (
		status    string
		amountStr string
	)
	err = tx.QueryRow(ctx, `
		SELECT status, amount::text
		FROM crypto_transfers
		WHERE id = $1 AND direction = $2
		FOR UPDATE
	`, transferID, directionWithdraw).Scan(&status, &amountStr)
	if errors.Is(err, pgx.ErrNoRows) || status != statusPending {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("lock pending withdraw: %w", err)
	}

	amount, err := decimal.NewFromString(amountStr)
	if err != nil {
		return "", fmt.Errorf("parse withdraw amount: %w", err)
	}

	nextStatus := statusManualReview
	if amount.LessThanOrEqual(autoLimit) {
		nextStatus = statusQueued
	}

	if _, err := tx.Exec(ctx, "UPDATE crypto_transfers SET status = $1, updated_at = NOW() WHERE id = $2", nextStatus, transferID); err != nil {
		return "", fmt.Errorf("update withdraw classification: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit classify withdraw tx: %w", err)
	}

	return nextStatus, nil
}

func (s *Service) dispatchQueuedWithdrawals(ctx context.Context) error {
	ids, err := s.listWithdrawIDsByStatus(ctx, statusQueued, 10)
	if err != nil {
		return err
	}

	for _, transferID := range ids {
		rec, claimed, err := s.claimQueuedWithdraw(ctx, transferID)
		if err != nil {
			s.logger.Error("ton_claim_withdraw_failed", "transfer_id", transferID, "error", err)
			continue
		}
		if !claimed {
			continue
		}

		hotBalance, err := s.sender.GetBalance(ctx)
		if err != nil {
			s.moveWithdrawToManualReview(ctx, rec.id, "", "hot wallet balance check failed: "+err.Error())
			continue
		}

		requiredBalance := rec.amount.Add(gasReserve)
		if hotBalance.LessThan(requiredBalance) {
			reason := fmt.Sprintf("insufficient hot wallet balance: have %s TON, need %s TON", hotBalance.StringFixed(moneyScale), requiredBalance.StringFixed(moneyScale))
			s.moveWithdrawToManualReview(ctx, rec.id, "", reason)
			continue
		}

		txHash, err := s.sender.SendTON(ctx, rec.address, rec.amount, fmt.Sprintf("wd_%d", rec.id))
		if err != nil {
			s.moveWithdrawToManualReview(ctx, rec.id, "", "broadcast failed: "+err.Error())
			continue
		}

		if err := s.walletService.FinalizeWithdraw(ctx, rec.id, txHash); err != nil {
			s.moveWithdrawToManualReview(ctx, rec.id, txHash, "finalize failed after broadcast: "+err.Error())
			continue
		}

		s.logger.Info("ton_auto_withdraw_sent", "transfer_id", rec.id, "tx_hash", txHash, "amount", rec.amount.StringFixed(moneyScale))
	}

	return nil
}

func (s *Service) moveWithdrawToManualReview(ctx context.Context, transferID int64, txHash string, reason string) {
	safeReason := truncateErrorMessage(reason)
	s.logger.Error("ton_withdraw_moved_to_manual_review", "transfer_id", transferID, "tx_hash", txHash, "reason", safeReason)

	updateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	if txHash != "" {
		_, err := s.pool.Exec(updateCtx, `
			UPDATE crypto_transfers
			SET status = $1, tx_hash = COALESCE(NULLIF($2, ''), tx_hash), error_message = $3, updated_at = NOW()
			WHERE id = $4 AND status = $5
		`, statusManualReview, txHash, safeReason, transferID, statusSending)
		if err == nil {
			return
		}
		s.logger.Error("ton_manual_review_tx_hash_update_failed", "transfer_id", transferID, "tx_hash", txHash, "error", err)
	}

	if _, err := s.pool.Exec(updateCtx, `
		UPDATE crypto_transfers
		SET status = $1, error_message = $2, updated_at = NOW()
		WHERE id = $3 AND status = $4
	`, statusManualReview, safeReason, transferID, statusSending); err != nil {
		s.logger.Error("ton_manual_review_update_failed", "transfer_id", transferID, "error", err)
	}
}

func (s *Service) claimQueuedWithdraw(ctx context.Context, transferID int64) (withdrawRecord, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return withdrawRecord{}, false, fmt.Errorf("begin claim withdraw tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		rec       withdrawRecord
		status    string
		amountStr string
	)
	err = tx.QueryRow(ctx, `
		SELECT id, wallet_address, amount::text, status
		FROM crypto_transfers
		WHERE id = $1 AND direction = $2
		FOR UPDATE
	`, transferID, directionWithdraw).Scan(&rec.id, &rec.address, &amountStr, &status)
	if errors.Is(err, pgx.ErrNoRows) || status != statusQueued {
		return withdrawRecord{}, false, nil
	}
	if err != nil {
		return withdrawRecord{}, false, fmt.Errorf("lock queued withdraw: %w", err)
	}

	rec.amount, err = decimal.NewFromString(amountStr)
	if err != nil {
		return withdrawRecord{}, false, fmt.Errorf("parse queued withdraw amount: %w", err)
	}

	if _, err := tx.Exec(ctx, "UPDATE crypto_transfers SET status = $1, updated_at = NOW() WHERE id = $2", statusSending, rec.id); err != nil {
		return withdrawRecord{}, false, fmt.Errorf("mark withdraw sending: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return withdrawRecord{}, false, fmt.Errorf("commit claim withdraw tx: %w", err)
	}

	return rec, true, nil
}

func (s *Service) listWithdrawIDsByStatus(ctx context.Context, status string, limit int) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id
		FROM crypto_transfers
		WHERE direction = $1 AND status = $2
		ORDER BY id ASC
		LIMIT $3
	`, directionWithdraw, status, limit)
	if err != nil {
		return nil, fmt.Errorf("query withdraws by status %s: %w", status, err)
	}
	defer rows.Close()

	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan withdraw id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate withdraw ids: %w", err)
	}
	return ids, nil
}

func readDecimalSetting(ctx context.Context, q rowQuerier, key string) (decimal.Decimal, error) {
	var raw string
	if err := q.QueryRow(ctx, "SELECT value FROM system_settings WHERE key = $1", key).Scan(&raw); err != nil {
		return decimal.Zero, fmt.Errorf("read setting %s: %w", key, err)
	}
	value, err := decimal.NewFromString(strings.TrimSpace(raw))
	if err != nil || value.IsNegative() {
		return decimal.Zero, fmt.Errorf("invalid setting %s value %q", key, raw)
	}
	return value, nil
}

func parseDepositMemo(memo string) (int64, bool) {
	matches := depositMemoPattern.FindStringSubmatch(strings.TrimSpace(memo))
	if len(matches) != 2 {
		return 0, false
	}
	userID, err := strconv.ParseInt(matches[1], 10, 64)
	if err != nil || userID <= 0 {
		return 0, false
	}
	return userID, true
}

func parseDepositPublicCode(memo string) (string, bool) {
	matches := publicDepositMemoPattern.FindStringSubmatch(strings.TrimSpace(memo))
	if len(matches) != 2 {
		return "", false
	}
	return strings.ToUpper(matches[1]), true
}

func nanoTONToTON(rawNano string) (decimal.Decimal, error) {
	trimmed := strings.TrimSpace(rawNano)
	if !digitsOnlyPattern.MatchString(trimmed) {
		return decimal.Zero, fmt.Errorf("invalid nanoTON value %q", rawNano)
	}
	nano, err := decimal.NewFromString(trimmed)
	if err != nil {
		return decimal.Zero, err
	}
	return nano.Shift(-moneyScale), nil
}

func formatDepositMemo(publicCode string) string {
	return "dep_" + publicCode
}

func truncateErrorMessage(msg string) string {
	trimmed := strings.TrimSpace(msg)
	if len(trimmed) <= maxErrorMessageLen {
		return trimmed
	}
	return trimmed[:maxErrorMessageLen]
}
