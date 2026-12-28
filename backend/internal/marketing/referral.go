package marketing

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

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

type ReferralInvite struct {
	DisplayName  string    `json:"display_name"`
	Username     string    `json:"username"`
	JoinedAt     time.Time `json:"joined_at"`
	HasDeposited bool      `json:"has_deposited"`
}

type ReferralInvitesResponse struct {
	Items  []ReferralInvite `json:"items"`
	Total  int64            `json:"total"`
	Limit  int              `json:"limit"`
	Offset int              `json:"offset"`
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

	var (
		referrerID *int64
		isTest     bool
	)
	err = tx.QueryRow(ctx, "SELECT referrer_id, is_test FROM users WHERE id = $1", depositorID).Scan(&referrerID, &isTest)
	if errors.Is(err, pgx.ErrNoRows) || isTest || referrerID == nil || *referrerID == depositorID {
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
			(SELECT COUNT(*) FROM users WHERE referrer_id = $1 AND is_bot = FALSE AND is_test = FALSE),
			(SELECT COUNT(DISTINCT ct.user_id)
			 FROM crypto_transfers ct
			 JOIN users u ON u.id = ct.user_id
			 WHERE u.referrer_id = $1
			   AND u.is_bot = FALSE
			   AND u.is_test = FALSE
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

func (s *Service) ListReferralInvites(ctx context.Context, userID int64, limit int, offset int) (ReferralInvitesResponse, error) {
	if userID <= 0 || limit < 1 || limit > maxHistoryLimit || offset < 0 {
		return ReferralInvitesResponse{}, errors.New("invalid referral invite pagination")
	}

	var total int64
	if err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM users
		WHERE referrer_id = $1 AND is_bot = FALSE
	`, userID).Scan(&total); err != nil {
		return ReferralInvitesResponse{}, fmt.Errorf("count referral invites: %w", err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT
			COALESCE(u.display_name, ''),
			COALESCE(u.username, ''),
			u.created_at,
			EXISTS(
				SELECT 1
				FROM crypto_transfers ct
				WHERE ct.user_id = u.id
				  AND ct.direction = $2
				  AND ct.status = $3
			)
		FROM users u
		WHERE u.referrer_id = $1
		  AND u.is_bot = FALSE
		ORDER BY u.created_at DESC, u.id DESC
		LIMIT $4 OFFSET $5
	`, userID, directionIn, statusConfirmed, limit, offset)
	if err != nil {
		return ReferralInvitesResponse{}, fmt.Errorf("query referral invites: %w", err)
	}
	defer rows.Close()

	items := make([]ReferralInvite, 0, limit)
	for rows.Next() {
		var invite ReferralInvite
		if err := rows.Scan(&invite.DisplayName, &invite.Username, &invite.JoinedAt, &invite.HasDeposited); err != nil {
			return ReferralInvitesResponse{}, fmt.Errorf("scan referral invite: %w", err)
		}
		items = append(items, invite)
	}
	if err := rows.Err(); err != nil {
		return ReferralInvitesResponse{}, fmt.Errorf("iterate referral invites: %w", err)
	}

	return ReferralInvitesResponse{
		Items:  items,
		Total:  total,
		Limit:  limit,
		Offset: offset,
	}, nil
}

func formatReferralIdempotencyKey(cryptoTxID int64) string {
	if cryptoTxID <= 0 {
		return ""
	}
	return "ref_" + strconv.FormatInt(cryptoTxID, 10)
}
