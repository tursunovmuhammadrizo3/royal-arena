package wallet

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

const (
	moneyScale int32 = 9

	txTypeDeposit        = "deposit"
	txTypeStakeLock      = "stake_lock"
	txTypeStakeRefund    = "stake_refund"
	txTypeBet            = "bet"
	txTypeWin            = "win"
	txTypeCommission     = "commission"
	txTypeWithdrawLock   = "withdraw_lock"
	txTypeWithdraw       = "withdraw"
	txTypeWithdrawRefund = "withdraw_refund"
	txTypePokerCashOut   = "poker_cash_out"
	txTypeAdminCredit    = "admin_credit"
	txTypeAdminDebit     = "admin_debit"

	statusCompleted    = "completed"
	statusPending      = "pending"
	statusQueued       = "queued"
	statusSending      = "sending"
	statusManualReview = "manual_review"
	statusRejected     = "rejected"

	directionWithdraw        = "withdraw"
	settingMinDeposit        = "min_deposit"
	settingMinWithdraw       = "min_withdraw"
	settingAutoWithdrawLimit = "auto_withdraw_limit"

	maxIdempotencyKeyLen = 128
)

var (
	ErrInvalidAmount             = errors.New("amount must be positive with at most 9 decimal places")
	ErrInvalidBalanceOperation   = errors.New("balance operation must be credit or debit")
	ErrInvalidCommission         = errors.New("commission percent must be between 0 and 100")
	ErrInvalidMatchPlayers       = errors.New("players must be distinct valid users")
	ErrInvalidDestinationAddress = errors.New("invalid destination address")
	ErrInvalidTxHash             = errors.New("invalid transaction hash")
	ErrInvalidTxType             = errors.New("invalid transaction type")
	ErrInvalidIdempotencyKey     = errors.New("invalid idempotency key")
	ErrWalletNotFound            = errors.New("wallet not found")
	ErrInsufficientBalance       = errors.New("insufficient balance")
	ErrInsufficientLockedBalance = errors.New("insufficient locked balance")
	ErrBelowMinWithdraw          = errors.New("amount is below minimum withdraw")
	ErrWagerNotCompleted         = errors.New("wager requirement is not completed")
	ErrTransferNotFound          = errors.New("transfer not found")
	ErrTransferNotPending        = errors.New("transfer is not pending")
	ErrDuplicateTxHash           = errors.New("duplicate transaction hash")

	decimalTwo     = decimal.NewFromInt(2)
	decimalHundred = decimal.NewFromInt(100)
	maxMoneyAmount = decimal.RequireFromString("99999999999.999999999")
)

type Service struct {
	pool *pgxpool.Pool
}

type WalletSummary struct {
	UserID            int64     `json:"user_id"`
	Currency          string    `json:"currency"`
	Balance           string    `json:"balance"`
	LockedBalance     string    `json:"locked_balance"`
	WagerRemaining    string    `json:"wager_remaining"`
	MinDeposit        string    `json:"min_deposit"`
	MinWithdraw       string    `json:"min_withdraw"`
	AutoWithdrawLimit string    `json:"auto_withdraw_limit"`
	CanWithdraw       bool      `json:"can_withdraw"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type Transaction struct {
	ID              int64     `json:"id"`
	Type            string    `json:"type"`
	Amount          string    `json:"amount"`
	BalanceAfter    string    `json:"balance_after"`
	ReferenceID     *int64    `json:"reference_id,omitempty"`
	TxHash          *string   `json:"tx_hash,omitempty"`
	RejectionReason string    `json:"rejection_reason,omitempty"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"created_at"`
}

type Transfer struct {
	ID            int64     `json:"id"`
	UserID        int64     `json:"user_id"`
	Direction     string    `json:"direction"`
	WalletAddress string    `json:"wallet_address"`
	Amount        string    `json:"amount"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
}

type SettlementResult struct {
	Pot          decimal.Decimal
	Commission   decimal.Decimal
	WinnerPayout decimal.Decimal
}

type AdminBalanceResult struct {
	UserID         int64  `json:"user_id"`
	Balance        string `json:"balance"`
	LockedBalance  string `json:"locked_balance"`
	WagerRemaining string `json:"wager_remaining"`
}

type walletState struct {
	userID         int64
	currency       string
	balance        decimal.Decimal
	lockedBalance  decimal.Decimal
	wagerRemaining decimal.Decimal
}

type lockedTransfer struct {
	id     int64
	userID int64
	amount decimal.Decimal
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func (s *Service) GetWallet(ctx context.Context, userID int64) (WalletSummary, error) {
	minDeposit, err := readDecimalSetting(ctx, s.pool, settingMinDeposit)
	if err != nil {
		return WalletSummary{}, err
	}
	minWithdraw, err := readDecimalSetting(ctx, s.pool, settingMinWithdraw)
	if err != nil {
		return WalletSummary{}, err
	}
	autoWithdrawLimit, err := readDecimalSetting(ctx, s.pool, settingAutoWithdrawLimit)
	if err != nil {
		return WalletSummary{}, err
	}

	var (
		summary    WalletSummary
		balanceStr string
		lockedStr  string
		wagerStr   string
	)
	err = s.pool.QueryRow(ctx, `
		SELECT user_id, currency, balance::text, locked_balance::text, wager_remaining::text, updated_at
		FROM wallets
		WHERE user_id = $1
	`, userID).Scan(&summary.UserID, &summary.Currency, &balanceStr, &lockedStr, &wagerStr, &summary.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return WalletSummary{}, ErrWalletNotFound
	}
	if err != nil {
		return WalletSummary{}, fmt.Errorf("query wallet: %w", err)
	}

	balance, err := decimal.NewFromString(balanceStr)
	if err != nil {
		return WalletSummary{}, fmt.Errorf("parse balance: %w", err)
	}
	locked, err := decimal.NewFromString(lockedStr)
	if err != nil {
		return WalletSummary{}, fmt.Errorf("parse locked balance: %w", err)
	}
	wager, err := decimal.NewFromString(wagerStr)
	if err != nil {
		return WalletSummary{}, fmt.Errorf("parse wager remaining: %w", err)
	}

	summary.Balance = formatMoney(balance)
	summary.LockedBalance = formatMoney(locked)
	summary.WagerRemaining = formatMoney(wager)
	summary.MinDeposit = formatMoney(minDeposit)
	summary.MinWithdraw = formatMoney(minWithdraw)
	summary.AutoWithdrawLimit = formatMoney(autoWithdrawLimit)
	summary.CanWithdraw = wager.Equal(decimal.Zero) && balance.GreaterThanOrEqual(minWithdraw)

	return summary, nil
}

func (s *Service) ListTransactions(ctx context.Context, userID int64, txType string, limit int, offset int) ([]Transaction, error) {
	trimmedType := strings.TrimSpace(txType)
	var (
		rows pgx.Rows
		err  error
	)
	if trimmedType == "" {
		rows, err = s.pool.Query(ctx, `
			SELECT t.id, t.type, t.amount::text, t.balance_after::text, t.reference_id, NULLIF(ct.tx_hash, ''),
			       CASE WHEN ct.status = 'rejected' THEN COALESCE(NULLIF(ct.rejection_reason, ''), COALESCE(ct.error_message, '')) ELSE '' END,
			       t.status, t.created_at
			FROM transactions t
			LEFT JOIN crypto_transfers ct
			  ON ct.id = t.reference_id
			 AND ct.user_id = t.user_id
			 AND t.type IN ('deposit', 'withdraw_lock', 'withdraw', 'withdraw_refund')
			WHERE t.user_id = $1
			ORDER BY t.created_at DESC, t.id DESC
			LIMIT $2 OFFSET $3
		`, userID, limit, offset)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT t.id, t.type, t.amount::text, t.balance_after::text, t.reference_id, NULLIF(ct.tx_hash, ''),
			       CASE WHEN ct.status = 'rejected' THEN COALESCE(NULLIF(ct.rejection_reason, ''), COALESCE(ct.error_message, '')) ELSE '' END,
			       t.status, t.created_at
			FROM transactions t
			LEFT JOIN crypto_transfers ct
			  ON ct.id = t.reference_id
			 AND ct.user_id = t.user_id
			 AND t.type IN ('deposit', 'withdraw_lock', 'withdraw', 'withdraw_refund')
			WHERE t.user_id = $1 AND t.type = $2
			ORDER BY t.created_at DESC, t.id DESC
			LIMIT $3 OFFSET $4
		`, userID, trimmedType, limit, offset)
	}
	if err != nil {
		return nil, fmt.Errorf("query transactions: %w", err)
	}
	defer rows.Close()

	items := make([]Transaction, 0)
	for rows.Next() {
		var (
			item            Transaction
			amountStr       string
			balanceAfterStr string
		)
		if err := rows.Scan(&item.ID, &item.Type, &amountStr, &balanceAfterStr, &item.ReferenceID, &item.TxHash, &item.RejectionReason, &item.Status, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan transaction: %w", err)
		}

		amount, err := decimal.NewFromString(amountStr)
		if err != nil {
			return nil, fmt.Errorf("parse transaction amount: %w", err)
		}
		balanceAfter, err := decimal.NewFromString(balanceAfterStr)
		if err != nil {
			return nil, fmt.Errorf("parse transaction balance_after: %w", err)
		}

		item.Amount = formatMoney(amount)
		item.BalanceAfter = formatMoney(balanceAfter)
		items = append(items, item)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate transactions: %w", err)
	}

	return items, nil
}

func (s *Service) CreditDeposit(ctx context.Context, userID int64, amount decimal.Decimal, cryptoTxID int64) error {
	return s.runInTx(ctx, func(tx pgx.Tx) error {
		return s.CreditDepositTx(ctx, tx, userID, amount, cryptoTxID)
	})
}

func (s *Service) CreditDepositTx(ctx context.Context, tx pgx.Tx, userID int64, amount decimal.Decimal, cryptoTxID int64) error {
	return creditBalanceTx(ctx, tx, userID, amount, txTypeDeposit, cryptoTxID, true, formatDepositIdempotencyKey(cryptoTxID))
}

func (s *Service) CreditBonus(ctx context.Context, userID int64, amount decimal.Decimal, txType string, referenceID int64, idempotencyKey string) error {
	return s.runInTx(ctx, func(tx pgx.Tx) error {
		return s.CreditBonusTxWithKey(ctx, tx, userID, amount, txType, referenceID, idempotencyKey)
	})
}

func (s *Service) CreditBonusTx(ctx context.Context, tx pgx.Tx, userID int64, amount decimal.Decimal, txType string, referenceID int64) error {
	return s.CreditBonusTxWithKey(ctx, tx, userID, amount, txType, referenceID, formatBonusIdempotencyKey(txType, referenceID, userID))
}

func (s *Service) CreditBonusTxWithKey(ctx context.Context, tx pgx.Tx, userID int64, amount decimal.Decimal, txType string, referenceID int64, idempotencyKey string) error {
	return creditBalanceTx(ctx, tx, userID, amount, txType, referenceID, false, strings.TrimSpace(idempotencyKey))
}

func (s *Service) AdminAdjustBalance(ctx context.Context, userID int64, amount decimal.Decimal, opType string, addWager bool, note string) (AdminBalanceResult, error) {
	if userID <= 0 {
		return AdminBalanceResult{}, ErrWalletNotFound
	}
	if err := validatePositiveAmount(amount); err != nil {
		return AdminBalanceResult{}, err
	}
	normalizedOp := strings.ToLower(strings.TrimSpace(opType))
	if normalizedOp != "credit" && normalizedOp != "debit" {
		return AdminBalanceResult{}, ErrInvalidBalanceOperation
	}
	trimmedNote := strings.TrimSpace(note)
	if len(trimmedNote) > 500 {
		trimmedNote = trimmedNote[:500]
	}

	var result AdminBalanceResult
	err := s.runInTx(ctx, func(tx pgx.Tx) error {
		w, err := lockWallet(ctx, tx, userID)
		if err != nil {
			return err
		}

		txType := txTypeAdminCredit
		if normalizedOp == "credit" {
			w.balance = w.balance.Add(amount)
			if addWager {
				w.wagerRemaining = w.wagerRemaining.Add(amount)
			}
		} else {
			if w.balance.LessThan(amount) {
				return ErrInsufficientBalance
			}
			w.balance = w.balance.Sub(amount)
			txType = txTypeAdminDebit
		}

		if err := updateWallet(ctx, tx, w); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO transactions (user_id, type, amount, balance_after, reference_id, status, note)
			VALUES ($1, $2, $3, $4, NULL, $5, $6)
		`, userID, txType, formatMoney(amount), formatMoney(w.balance), statusCompleted, trimmedNote); err != nil {
			return fmt.Errorf("insert admin balance transaction: %w", err)
		}

		result = AdminBalanceResult{
			UserID:         userID,
			Balance:        formatMoney(w.balance),
			LockedBalance:  formatMoney(w.lockedBalance),
			WagerRemaining: formatMoney(w.wagerRemaining),
		}
		return nil
	})
	if err != nil {
		return AdminBalanceResult{}, err
	}
	return result, nil
}

func creditBalanceTx(ctx context.Context, tx pgx.Tx, userID int64, amount decimal.Decimal, txType string, referenceID int64, addWager bool, idempotencyKey string) error {
	if err := validatePositiveAmount(amount); err != nil {
		return err
	}
	trimmedType := strings.TrimSpace(txType)
	if trimmedType == "" || len(trimmedType) > 32 {
		return ErrInvalidTxType
	}
	if len(idempotencyKey) > maxIdempotencyKeyLen {
		return ErrInvalidIdempotencyKey
	}

	w, err := lockWallet(ctx, tx, userID)
	if err != nil {
		return err
	}

	w.balance = w.balance.Add(amount)
	if addWager {
		w.wagerRemaining = w.wagerRemaining.Add(amount)
	}

	inserted, err := insertTransaction(ctx, tx, userID, trimmedType, amount, w.balance, nullableRefID(referenceID), statusCompleted, idempotencyKey)
	if err != nil || !inserted {
		return err
	}
	return updateWallet(ctx, tx, w)
}

func (s *Service) LockStake(ctx context.Context, userID int64, amount decimal.Decimal, matchID int64) error {
	return s.runInTx(ctx, func(tx pgx.Tx) error {
		return s.LockStakeTx(ctx, tx, userID, amount, matchID)
	})
}

func (s *Service) LockStakeTx(ctx context.Context, tx pgx.Tx, userID int64, amount decimal.Decimal, matchID int64) error {
	if err := validatePositiveAmount(amount); err != nil {
		return err
	}

	w, err := lockWallet(ctx, tx, userID)
	if err != nil {
		return err
	}
	if w.balance.LessThan(amount) {
		return ErrInsufficientBalance
	}

	w.balance = w.balance.Sub(amount)
	w.lockedBalance = w.lockedBalance.Add(amount)

	if err := updateWallet(ctx, tx, w); err != nil {
		return err
	}
	_, err = insertTransaction(ctx, tx, userID, txTypeStakeLock, amount.Neg(), w.balance, nullableRefID(matchID), statusCompleted, "")
	return err
}

func (s *Service) RefundStake(ctx context.Context, userID int64, amount decimal.Decimal, matchID int64) error {
	return s.runInTx(ctx, func(tx pgx.Tx) error {
		return s.RefundStakeTx(ctx, tx, userID, amount, matchID)
	})
}

func (s *Service) RefundStakeTx(ctx context.Context, tx pgx.Tx, userID int64, amount decimal.Decimal, matchID int64) error {
	if err := validatePositiveAmount(amount); err != nil {
		return err
	}

	w, err := lockWallet(ctx, tx, userID)
	if err != nil {
		return err
	}
	if w.lockedBalance.LessThan(amount) {
		return ErrInsufficientLockedBalance
	}

	w.lockedBalance = w.lockedBalance.Sub(amount)
	w.balance = w.balance.Add(amount)

	if err := updateWallet(ctx, tx, w); err != nil {
		return err
	}
	_, err = insertTransaction(ctx, tx, userID, txTypeStakeRefund, amount, w.balance, nullableRefID(matchID), statusCompleted, "")
	return err
}

func (s *Service) ConsumeLockedTx(ctx context.Context, tx pgx.Tx, userID int64, amount decimal.Decimal, txType string, referenceID int64) error {
	if err := validatePositiveAmount(amount); err != nil {
		return err
	}
	trimmedType := strings.TrimSpace(txType)
	if trimmedType == "" || len(trimmedType) > 32 {
		return ErrInvalidTxType
	}

	w, err := lockWallet(ctx, tx, userID)
	if err != nil {
		return err
	}
	if w.lockedBalance.LessThan(amount) {
		return ErrInsufficientLockedBalance
	}

	w.lockedBalance = w.lockedBalance.Sub(amount)

	if err := updateWallet(ctx, tx, w); err != nil {
		return err
	}
	_, err = insertTransaction(ctx, tx, userID, trimmedType, amount.Neg(), w.balance, nullableRefID(referenceID), statusCompleted, "")
	return err
}

func (s *Service) ReleasePokerStack(ctx context.Context, userID int64, originalLocked decimal.Decimal, finalStack decimal.Decimal, tableID int64) error {
	return s.runInTx(ctx, func(tx pgx.Tx) error {
		return s.ReleasePokerStackTx(ctx, tx, userID, originalLocked, finalStack, tableID)
	})
}

func (s *Service) ReleasePokerStackTx(ctx context.Context, tx pgx.Tx, userID int64, originalLocked decimal.Decimal, finalStack decimal.Decimal, tableID int64) error {
	if err := validatePositiveAmount(originalLocked); err != nil {
		return err
	}
	if err := validateNonNegativeAmount(finalStack); err != nil {
		return err
	}

	w, err := lockWallet(ctx, tx, userID)
	if err != nil {
		return err
	}
	if w.lockedBalance.LessThan(originalLocked) {
		return ErrInsufficientLockedBalance
	}

	w.lockedBalance = w.lockedBalance.Sub(originalLocked)
	w.balance = w.balance.Add(finalStack)

	if err := updateWallet(ctx, tx, w); err != nil {
		return err
	}
	_, err = insertTransaction(ctx, tx, userID, txTypePokerCashOut, finalStack, w.balance, nullableRefID(tableID), statusCompleted, "")
	return err
}

func (s *Service) ReduceWager(ctx context.Context, userID int64, wageredAmount decimal.Decimal) error {
	return s.runInTx(ctx, func(tx pgx.Tx) error {
		return s.ReduceWagerTx(ctx, tx, userID, wageredAmount)
	})
}

func (s *Service) ReduceWagerTx(ctx context.Context, tx pgx.Tx, userID int64, wageredAmount decimal.Decimal) error {
	if err := validatePositiveAmount(wageredAmount); err != nil {
		return err
	}

	if _, err := lockWallet(ctx, tx, userID); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE wallets
		SET wager_remaining = GREATEST(0, wager_remaining - $1), updated_at = NOW()
		WHERE user_id = $2
	`, formatMoney(wageredAmount), userID); err != nil {
		return fmt.Errorf("reduce wager: %w", err)
	}
	return nil
}

func (s *Service) SettleMatch(ctx context.Context, matchID int64, winnerID int64, loserID int64, stake decimal.Decimal, commissionPct decimal.Decimal, countWager bool) (SettlementResult, error) {
	if winnerID <= 0 || loserID <= 0 || winnerID == loserID {
		return SettlementResult{}, ErrInvalidMatchPlayers
	}
	if err := validatePositiveAmount(stake); err != nil {
		return SettlementResult{}, err
	}

	pot, commission, winnerPayout, err := calculateSettlement(stake, commissionPct)
	if err != nil {
		return SettlementResult{}, err
	}

	result := SettlementResult{
		Pot:          pot,
		Commission:   commission,
		WinnerPayout: winnerPayout,
	}

	err = s.runInTx(ctx, func(tx pgx.Tx) error {
		wallets, err := lockWallets(ctx, tx, winnerID, loserID)
		if err != nil {
			return err
		}

		winnerWallet := wallets[winnerID]
		loserWallet := wallets[loserID]

		if winnerWallet.lockedBalance.LessThan(stake) || loserWallet.lockedBalance.LessThan(stake) {
			return ErrInsufficientLockedBalance
		}

		winnerWallet.lockedBalance = winnerWallet.lockedBalance.Sub(stake)
		loserWallet.lockedBalance = loserWallet.lockedBalance.Sub(stake)

		winnerBalanceBeforePayout := winnerWallet.balance
		winnerWallet.balance = winnerWallet.balance.Add(winnerPayout)

		if countWager {
			winnerWallet.wagerRemaining = maxZero(winnerWallet.wagerRemaining.Sub(stake))
			loserWallet.wagerRemaining = maxZero(loserWallet.wagerRemaining.Sub(stake))
		}

		if err := updateWallet(ctx, tx, winnerWallet); err != nil {
			return err
		}
		if err := updateWallet(ctx, tx, loserWallet); err != nil {
			return err
		}

		refID := nullableRefID(matchID)
		if _, err := insertTransaction(ctx, tx, winnerID, txTypeBet, stake.Neg(), winnerBalanceBeforePayout, refID, statusCompleted, ""); err != nil {
			return err
		}
		if _, err := insertTransaction(ctx, tx, loserID, txTypeBet, stake.Neg(), loserWallet.balance, refID, statusCompleted, ""); err != nil {
			return err
		}
		if _, err := insertTransaction(ctx, tx, winnerID, txTypeWin, winnerPayout, winnerWallet.balance, refID, statusCompleted, ""); err != nil {
			return err
		}
		_, err = insertTransaction(ctx, tx, winnerID, txTypeCommission, commission, winnerWallet.balance, refID, statusCompleted, "")
		return err
	})
	if err != nil {
		return SettlementResult{}, err
	}

	return result, nil
}

func (s *Service) SettleDraw(ctx context.Context, matchID int64, playerIDs []int64, stake decimal.Decimal) error {
	return s.runInTx(ctx, func(tx pgx.Tx) error {
		return s.SettleDrawTx(ctx, tx, matchID, playerIDs, stake)
	})
}

func (s *Service) SettleDrawTx(ctx context.Context, tx pgx.Tx, matchID int64, playerIDs []int64, stake decimal.Decimal) error {
	if len(playerIDs) < 2 {
		return ErrInvalidMatchPlayers
	}
	if err := validatePositiveAmount(stake); err != nil {
		return err
	}

	sorted, err := normalizeDistinctPositiveIDs(playerIDs)
	if err != nil {
		return err
	}

	wallets, err := lockWallets(ctx, tx, sorted...)
	if err != nil {
		return err
	}

	refID := nullableRefID(matchID)
	toRefund := make([]int64, 0, len(sorted))
	for _, uid := range sorted {
		key := formatDrawRefundIdempotencyKey(matchID, uid)
		if key != "" {
			exists, err := transactionIdempotencyExists(ctx, tx, key)
			if err != nil {
				return err
			}
			if exists {
				continue
			}
		}
		if wallets[uid].lockedBalance.LessThan(stake) {
			return ErrInsufficientLockedBalance
		}
		toRefund = append(toRefund, uid)
	}

	for _, uid := range toRefund {
		w := wallets[uid]
		w.lockedBalance = w.lockedBalance.Sub(stake)
		w.balance = w.balance.Add(stake)

		inserted, err := insertTransaction(ctx, tx, uid, txTypeStakeRefund, stake, w.balance, refID, statusCompleted, formatDrawRefundIdempotencyKey(matchID, uid))
		if err != nil {
			return err
		}
		if !inserted {
			continue
		}
		if err := updateWallet(ctx, tx, w); err != nil {
			return err
		}
	}

	return nil
}

func (s *Service) RequestWithdraw(ctx context.Context, userID int64, amount decimal.Decimal, destinationAddress string) (Transfer, error) {
	if err := validatePositiveAmount(amount); err != nil {
		return Transfer{}, err
	}

	address := strings.TrimSpace(destinationAddress)
	if address == "" || len(address) > 128 {
		return Transfer{}, ErrInvalidDestinationAddress
	}

	var transfer Transfer
	err := s.runInTx(ctx, func(tx pgx.Tx) error {
		minWithdraw, err := readDecimalSetting(ctx, tx, settingMinWithdraw)
		if err != nil {
			return err
		}
		autoWithdrawLimit, err := readDecimalSetting(ctx, tx, settingAutoWithdrawLimit)
		if err != nil {
			return err
		}

		w, err := lockWallet(ctx, tx, userID)
		if err != nil {
			return err
		}
		if w.wagerRemaining.GreaterThan(decimal.Zero) {
			return ErrWagerNotCompleted
		}
		if amount.LessThan(minWithdraw) {
			return ErrBelowMinWithdraw
		}
		if w.balance.LessThan(amount) {
			return ErrInsufficientBalance
		}

		withdrawStatus := statusManualReview
		if amount.LessThanOrEqual(autoWithdrawLimit) {
			withdrawStatus = statusQueued
		}

		w.balance = w.balance.Sub(amount)
		w.lockedBalance = w.lockedBalance.Add(amount)

		if err := updateWallet(ctx, tx, w); err != nil {
			return err
		}

		var amountStr string
		if err := tx.QueryRow(ctx, `
			INSERT INTO crypto_transfers (user_id, direction, wallet_address, amount, status)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING id, user_id, direction, wallet_address, amount::text, status, created_at
		`, userID, directionWithdraw, address, formatMoney(amount), withdrawStatus).Scan(
			&transfer.ID,
			&transfer.UserID,
			&transfer.Direction,
			&transfer.WalletAddress,
			&amountStr,
			&transfer.Status,
			&transfer.CreatedAt,
		); err != nil {
			return fmt.Errorf("insert withdraw transfer: %w", err)
		}

		transferAmount, err := decimal.NewFromString(amountStr)
		if err != nil {
			return fmt.Errorf("parse transfer amount: %w", err)
		}
		transfer.Amount = formatMoney(transferAmount)

		_, err = insertTransaction(ctx, tx, userID, txTypeWithdrawLock, amount.Neg(), w.balance, nullableRefID(transfer.ID), statusPending, "")
		return err
	})
	if err != nil {
		return Transfer{}, err
	}

	return transfer, nil
}

func (s *Service) FinalizeWithdraw(ctx context.Context, transferID int64, txHash string) error {
	trimmedHash := strings.TrimSpace(txHash)
	if trimmedHash == "" || len(trimmedHash) > 128 {
		return ErrInvalidTxHash
	}

	return s.runInTx(ctx, func(tx pgx.Tx) error {
		tr, err := lockPendingWithdraw(ctx, tx, transferID)
		if err != nil {
			return err
		}

		w, err := lockWallet(ctx, tx, tr.userID)
		if err != nil {
			return err
		}
		if w.lockedBalance.LessThan(tr.amount) {
			return ErrInsufficientLockedBalance
		}

		w.lockedBalance = w.lockedBalance.Sub(tr.amount)

		if _, err := tx.Exec(ctx, `
			UPDATE crypto_transfers
			SET status = $1, tx_hash = $2, error_message = NULL, updated_at = NOW()
			WHERE id = $3
		`, statusCompleted, trimmedHash, tr.id); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return ErrDuplicateTxHash
			}
			return fmt.Errorf("finalize withdraw transfer: %w", err)
		}

		if err := updateWallet(ctx, tx, w); err != nil {
			return err
		}
		_, err = insertTransaction(ctx, tx, tr.userID, txTypeWithdraw, tr.amount.Neg(), w.balance, nullableRefID(tr.id), statusCompleted, "")
		return err
	})
}

func (s *Service) RejectWithdraw(ctx context.Context, transferID int64) error {
	return s.RejectWithdrawWithReason(ctx, transferID, "")
}

func (s *Service) RejectWithdrawWithReason(ctx context.Context, transferID int64, reason string) error {
	safeReason := truncateReason(reason)
	return s.runInTx(ctx, func(tx pgx.Tx) error {
		tr, err := lockPendingWithdraw(ctx, tx, transferID)
		if err != nil {
			return err
		}

		w, err := lockWallet(ctx, tx, tr.userID)
		if err != nil {
			return err
		}
		if w.lockedBalance.LessThan(tr.amount) {
			return ErrInsufficientLockedBalance
		}

		w.lockedBalance = w.lockedBalance.Sub(tr.amount)
		w.balance = w.balance.Add(tr.amount)

		if _, err := tx.Exec(ctx, `
			UPDATE crypto_transfers
			SET status = $1,
			    rejection_reason = CASE WHEN $2 <> '' THEN $2 ELSE rejection_reason END,
			    error_message = COALESCE(NULLIF($2, ''), error_message),
			    updated_at = NOW()
			WHERE id = $3
		`, statusRejected, safeReason, tr.id); err != nil {
			return fmt.Errorf("reject withdraw transfer: %w", err)
		}

		if err := updateWallet(ctx, tx, w); err != nil {
			return err
		}
		_, err = insertTransaction(ctx, tx, tr.userID, txTypeWithdrawRefund, tr.amount, w.balance, nullableRefID(tr.id), statusCompleted, "")
		return err
	})
}

func (s *Service) runInTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin wallet transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if err := fn(tx); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit wallet transaction: %w", err)
	}
	return nil
}

func lockWallet(ctx context.Context, tx pgx.Tx, userID int64) (walletState, error) {
	row := tx.QueryRow(ctx, `
		SELECT user_id, currency, balance::text, locked_balance::text, wager_remaining::text
		FROM wallets
		WHERE user_id = $1
		FOR UPDATE
	`, userID)
	w, err := scanWalletState(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return walletState{}, ErrWalletNotFound
	}
	if err != nil {
		return walletState{}, err
	}
	return w, nil
}

func lockWallets(ctx context.Context, tx pgx.Tx, userIDs ...int64) (map[int64]walletState, error) {
	sorted, err := normalizeDistinctPositiveIDs(userIDs)
	if err != nil {
		return nil, err
	}

	rows, err := tx.Query(ctx, `
		SELECT user_id, currency, balance::text, locked_balance::text, wager_remaining::text
		FROM wallets
		WHERE user_id = ANY($1)
		ORDER BY user_id ASC
		FOR UPDATE
	`, sorted)
	if err != nil {
		return nil, fmt.Errorf("lock wallets: %w", err)
	}
	defer rows.Close()

	result := make(map[int64]walletState, len(sorted))
	for rows.Next() {
		w, err := scanWalletState(rows)
		if err != nil {
			return nil, err
		}
		result[w.userID] = w
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate locked wallets: %w", err)
	}
	if len(result) != len(sorted) {
		return nil, ErrWalletNotFound
	}
	return result, nil
}

func scanWalletState(scanner interface{ Scan(dest ...any) error }) (walletState, error) {
	var (
		w          walletState
		balanceStr string
		lockedStr  string
		wagerStr   string
	)
	if err := scanner.Scan(&w.userID, &w.currency, &balanceStr, &lockedStr, &wagerStr); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return walletState{}, err
		}
		return walletState{}, fmt.Errorf("lock wallet: %w", err)
	}

	var err error
	w.balance, err = decimal.NewFromString(balanceStr)
	if err != nil {
		return walletState{}, fmt.Errorf("parse balance: %w", err)
	}
	w.lockedBalance, err = decimal.NewFromString(lockedStr)
	if err != nil {
		return walletState{}, fmt.Errorf("parse locked balance: %w", err)
	}
	w.wagerRemaining, err = decimal.NewFromString(wagerStr)
	if err != nil {
		return walletState{}, fmt.Errorf("parse wager remaining: %w", err)
	}

	return w, nil
}

func lockPendingWithdraw(ctx context.Context, tx pgx.Tx, transferID int64) (lockedTransfer, error) {
	var (
		tr        lockedTransfer
		direction string
		amountStr string
		status    string
	)
	err := tx.QueryRow(ctx, `
		SELECT id, user_id, direction, amount::text, status
		FROM crypto_transfers
		WHERE id = $1
		FOR UPDATE
	`, transferID).Scan(&tr.id, &tr.userID, &direction, &amountStr, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return lockedTransfer{}, ErrTransferNotFound
	}
	if err != nil {
		return lockedTransfer{}, fmt.Errorf("lock transfer: %w", err)
	}

	if direction != directionWithdraw || !isOpenWithdrawStatus(status) {
		return lockedTransfer{}, ErrTransferNotPending
	}

	tr.amount, err = decimal.NewFromString(amountStr)
	if err != nil {
		return lockedTransfer{}, fmt.Errorf("parse transfer amount: %w", err)
	}

	return tr, nil
}

func updateWallet(ctx context.Context, tx pgx.Tx, w walletState) error {
	if _, err := tx.Exec(ctx, `
		UPDATE wallets
		SET balance = $1, locked_balance = $2, wager_remaining = $3, updated_at = NOW()
		WHERE user_id = $4
	`, formatMoney(w.balance), formatMoney(w.lockedBalance), formatMoney(w.wagerRemaining), w.userID); err != nil {
		return fmt.Errorf("update wallet: %w", err)
	}
	return nil
}

func insertTransaction(ctx context.Context, tx pgx.Tx, userID int64, txType string, amount decimal.Decimal, balanceAfter decimal.Decimal, referenceID *int64, status string, idempotencyKey string) (bool, error) {
	if idempotencyKey == "" {
		if _, err := tx.Exec(ctx, `
			INSERT INTO transactions (user_id, type, amount, balance_after, reference_id, status, idempotency_key)
			VALUES ($1, $2, $3, $4, $5, $6, NULL)
		`, userID, txType, formatMoney(amount), formatMoney(balanceAfter), referenceID, status); err != nil {
			return false, fmt.Errorf("insert transaction: %w", err)
		}
		return true, nil
	}

	var id int64
	err := tx.QueryRow(ctx, `
		INSERT INTO transactions (user_id, type, amount, balance_after, reference_id, status, idempotency_key)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (idempotency_key) WHERE idempotency_key IS NOT NULL DO NOTHING
		RETURNING id
	`, userID, txType, formatMoney(amount), formatMoney(balanceAfter), referenceID, status, idempotencyKey).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("insert idempotent transaction: %w", err)
	}
	return true, nil
}

func transactionIdempotencyExists(ctx context.Context, tx pgx.Tx, idempotencyKey string) (bool, error) {
	var exists bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM transactions WHERE idempotency_key = $1)
	`, idempotencyKey).Scan(&exists); err != nil {
		return false, fmt.Errorf("check transaction idempotency: %w", err)
	}
	return exists, nil
}

func readDecimalSetting(ctx context.Context, q rowQuerier, key string) (decimal.Decimal, error) {
	var raw string
	if err := q.QueryRow(ctx, "SELECT value FROM system_settings WHERE key = $1", key).Scan(&raw); err != nil {
		return decimal.Zero, fmt.Errorf("read %s setting: %w", key, err)
	}
	value, err := decimal.NewFromString(strings.TrimSpace(raw))
	if err != nil || value.IsNegative() {
		return decimal.Zero, fmt.Errorf("invalid %s setting %q", key, raw)
	}
	return value, nil
}

func calculateSettlement(stake decimal.Decimal, commissionPct decimal.Decimal) (decimal.Decimal, decimal.Decimal, decimal.Decimal, error) {
	if commissionPct.IsNegative() || commissionPct.GreaterThan(decimalHundred) {
		return decimal.Zero, decimal.Zero, decimal.Zero, ErrInvalidCommission
	}
	pot := stake.Mul(decimalTwo)
	commission := pot.Mul(commissionPct).Shift(-2).Round(moneyScale)
	winnerPayout := pot.Sub(commission)
	return pot, commission, winnerPayout, nil
}

func validatePositiveAmount(amount decimal.Decimal) error {
	if amount.LessThanOrEqual(decimal.Zero) || amount.GreaterThan(maxMoneyAmount) || !amount.Equal(amount.Round(moneyScale)) {
		return ErrInvalidAmount
	}
	return nil
}

func validateNonNegativeAmount(amount decimal.Decimal) error {
	if amount.IsNegative() || amount.GreaterThan(maxMoneyAmount) || !amount.Equal(amount.Round(moneyScale)) {
		return ErrInvalidAmount
	}
	return nil
}

func normalizeDistinctPositiveIDs(userIDs []int64) ([]int64, error) {
	if len(userIDs) == 0 {
		return nil, ErrInvalidMatchPlayers
	}
	sorted := make([]int64, len(userIDs))
	copy(sorted, userIDs)
	slices.Sort(sorted)
	for i, uid := range sorted {
		if uid <= 0 {
			return nil, ErrInvalidMatchPlayers
		}
		if i > 0 && uid == sorted[i-1] {
			return nil, ErrInvalidMatchPlayers
		}
	}
	return sorted, nil
}

func formatDepositIdempotencyKey(cryptoTxID int64) string {
	if cryptoTxID <= 0 {
		return ""
	}
	return fmt.Sprintf("dep_%d", cryptoTxID)
}

func formatBonusIdempotencyKey(txType string, referenceID int64, userID int64) string {
	trimmedType := strings.TrimSpace(txType)
	if trimmedType == "" || referenceID <= 0 || userID <= 0 {
		return ""
	}
	return fmt.Sprintf("%s_%d_%d", trimmedType, referenceID, userID)
}

func formatDrawRefundIdempotencyKey(matchID int64, userID int64) string {
	if matchID <= 0 || userID <= 0 {
		return ""
	}
	return fmt.Sprintf("draw_refund_%d_%d", matchID, userID)
}

func maxZero(value decimal.Decimal) decimal.Decimal {
	if value.IsNegative() {
		return decimal.Zero
	}
	return value
}

func formatMoney(value decimal.Decimal) string {
	return value.StringFixed(moneyScale)
}

func isOpenWithdrawStatus(status string) bool {
	return status == statusPending || status == statusQueued || status == statusSending || status == statusManualReview
}

func nullableRefID(id int64) *int64 {
	if id <= 0 {
		return nil
	}
	return &id
}

func truncateReason(reason string) string {
	trimmed := strings.TrimSpace(reason)
	runes := []rune(trimmed)
	if len(runes) <= 500 {
		return trimmed
	}
	return string(runes[:500])
}
