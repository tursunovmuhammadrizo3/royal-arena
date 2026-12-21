package marketing

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/auth"
)

type ReferralStats struct {
	ReferralLink     string `json:"referral_link"`
	ReferralPct      string `json:"referral_pct"`
	InvitedCount     int64  `json:"invited_count"`
	ActiveDepositors int64  `json:"active_depositors"`
	TotalEarned      string `json:"total_earned"`
}

func (s *Service) OnDepositConfirmed(ctx context.Context, userID int64, amount decimal.Decimal, cryptoTxID int64) {
	if err := s.ProcessDepositReferral(ctx, userID, amount, cryptoTxID); err != nil {
		s.logger.Error("referral_reward_failed", "depositor_id", userID, "deposit_tx_id", cryptoTxID, "error", err)
	}
}

func (s *Service) ProcessDepositReferral(ctx context.Context, depositorID int64, depositAmount decimal.Decimal, depositTxID int64) error {
	if depositorID <= 0 || depositAmount.LessThanOrEqual(decimal.Zero) {
		return nil
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin referral transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	idempotencyKey := formatReferralIdempotencyKey(depositTxID)
	if idempotencyKey != "" {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", idempotencyKey); err != nil {
			return fmt.Errorf("acquire referral lock: %w", err)
		}
	}

	referralPct, err := readPctSetting(ctx, tx, settingReferralPct, defaultReferralPct)
	if err != nil {
		return err
	}

	reward := calculatePercentAmount(depositAmount, referralPct)
	if reward.LessThanOrEqual(decimal.Zero) {
		return nil
	}

	var referrerID *int64
	err = tx.QueryRow(ctx, "SELECT referrer_id FROM users WHERE id = $1", depositorID).Scan(&referrerID)
	if errors.Is(err, pgx.ErrNoRows) || referrerID == nil || *referrerID == depositorID {
		return nil
	}
	if err != nil {
		return fmt.Errorf("query referrer: %w", err)
	}

	if idempotencyKey != "" {
		var exists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM transactions
				WHERE idempotency_key = $1
				   OR (type = $2 AND reference_id = $3)
			)
		`, idempotencyKey, txTypeReferral, depositTxID).Scan(&exists); err != nil {
			return fmt.Errorf("check referral idempotency: %w", err)
		}
		if exists {
			return nil
		}
	}

	if err := s.walletService.CreditBonusTxWithKey(ctx, tx, *referrerID, reward, txTypeReferral, depositTxID, idempotencyKey); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit referral transaction: %w", err)
	}

	s.logger.Info("referral_reward_credited",
		"depositor_id", depositorID,
		"referrer_id", *referrerID,
		"deposit_tx_id", depositTxID,
		"amount", reward.StringFixed(moneyScale),
	)
	return nil
}

func (s *Service) GetReferralStats(ctx context.Context, userID int64) (ReferralStats, error) {
	referralPct, err := readPctSetting(ctx, s.pool, settingReferralPct, defaultReferralPct)
	if err != nil {
		return ReferralStats{}, err
	}

	var (
		invitedCount     int64
		activeDepositors int64
		earnedStr        string
		publicCode       string
	)
	if err := s.pool.QueryRow(ctx, `
		SELECT u.public_code,
			(SELECT COUNT(*) FROM users WHERE referrer_id = $1),
			(SELECT COUNT(DISTINCT ct.user_id)
			 FROM crypto_transfers ct
			 JOIN users u ON u.id = ct.user_id
			 WHERE u.referrer_id = $1
			   AND ct.direction = $2
			   AND ct.status = $3),
			(SELECT COALESCE(SUM(amount), 0)::text
			 FROM transactions
			 WHERE user_id = $1 AND type = $4 AND status = $5)
		FROM users u
		WHERE u.id = $1
	`, userID, directionIn, statusConfirmed, txTypeReferral, statusCompleted).Scan(&publicCode, &invitedCount, &activeDepositors, &earnedStr); err != nil {
		return ReferralStats{}, fmt.Errorf("query referral stats: %w", err)
	}

	earned, err := decimal.NewFromString(earnedStr)
	if err != nil {
		return ReferralStats{}, fmt.Errorf("parse referral earnings: %w", err)
	}

	return ReferralStats{
		ReferralLink:     auth.BuildReferralLink(s.botUsername, publicCode),
		ReferralPct:      referralPct.StringFixed(pctScale),
		InvitedCount:     invitedCount,
		ActiveDepositors: activeDepositors,
		TotalEarned:      earned.StringFixed(moneyScale),
	}, nil
}

func formatReferralIdempotencyKey(cryptoTxID int64) string {
	if cryptoTxID <= 0 {
		return ""
	}
	return "ref_" + strconv.FormatInt(cryptoTxID, 10)
}
