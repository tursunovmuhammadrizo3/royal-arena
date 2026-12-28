package marketing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/robfig/cron/v3"
	"github.com/shopspring/decimal"
)

const combinedNetResultsCTE = `
	WITH combined AS (
		SELECT mp.user_id, (mp.payout_amount - mp.bet_amount) AS net_delta
		FROM match_players mp
		JOIN matches m ON m.id = mp.match_id
		WHERE m.status = $1
		  AND m.is_free_game = FALSE
		  AND m.is_test_match = FALSE
		  AND m.finished_at >= $2
		  AND m.finished_at < $3
		UNION ALL
		SELECT php.user_id, (php.payout_amount - php.bet_amount) AS net_delta
		FROM poker_hand_players php
		JOIN poker_hands ph ON ph.id = php.hand_id
		WHERE ph.is_free_hand = FALSE
		  AND ph.is_test_hand = FALSE
		  AND ph.finished_at >= $2
		  AND ph.finished_at < $3
	)
`

type CashbackEntry struct {
	ID             int64     `json:"id"`
	WeekStart      string    `json:"week_start"`
	NetResult      string    `json:"net_result"`
	CashbackAmount string    `json:"cashback_amount"`
	CreatedAt      time.Time `json:"created_at"`
}

type CashbackHistory struct {
	CashbackPct    string          `json:"cashback_pct"`
	CurrentWeekNet string          `json:"current_week_net"`
	NextPayoutUTC  string          `json:"next_payout_utc"`
	Logs           []CashbackEntry `json:"logs"`
	Items          []CashbackEntry `json:"items"`
	Limit          int             `json:"limit"`
	Offset         int             `json:"offset"`
}

type weeklyNetRow struct {
	userID    int64
	netResult decimal.Decimal
}

func (s *Service) StartCron(ctx context.Context) (*cron.Cron, error) {
	scheduler := cron.New(cron.WithLocation(time.UTC))
	_, err := scheduler.AddFunc("0 0 * * 1", func() {
		jobCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
		defer cancel()
		if _, jobErr := s.ProcessWeeklyCashback(jobCtx, s.now()); jobErr != nil {
			s.logger.Error("weekly_cashback_job_failed", "error", jobErr)
		}
	})
	if err != nil {
		return nil, fmt.Errorf("register weekly cashback cron: %w", err)
	}

	scheduler.Start()
	s.logger.Info("weekly_cashback_cron_started", "schedule", "0 0 * * 1 UTC")
	return scheduler, nil
}

func (s *Service) ProcessWeeklyCashback(ctx context.Context, now time.Time) (int, error) {
	weekStart, weekEnd := completedWeekBounds(now)
	cashbackPct, err := readPctSetting(ctx, s.pool, settingCashbackPct, defaultCashbackPct)
	if err != nil {
		return 0, err
	}
	if cashbackPct.LessThanOrEqual(decimal.Zero) {
		return 0, nil
	}

	results, err := s.aggregateWeeklyNetResults(ctx, weekStart, weekEnd)
	if err != nil {
		return 0, err
	}

	weekKey := weekStart.Format("2006-01-02")
	paidCount := 0
	for _, row := range results {
		cashbackAmount := calculateCashback(row.netResult, cashbackPct)
		if cashbackAmount.LessThanOrEqual(decimal.Zero) {
			continue
		}

		paid, err := s.creditWeeklyCashback(ctx, row.userID, weekKey, row.netResult, cashbackAmount)
		if err != nil {
			s.logger.Error("weekly_cashback_user_failed", "user_id", row.userID, "week_start", weekKey, "error", err)
			continue
		}
		if paid {
			paidCount++
		}
	}

	s.logger.Info("weekly_cashback_processed", "week_start", weekKey, "paid_count", paidCount)
	return paidCount, nil
}

func (s *Service) aggregateWeeklyNetResults(ctx context.Context, weekStart time.Time, weekEnd time.Time) ([]weeklyNetRow, error) {
	rows, err := s.pool.Query(ctx, combinedNetResultsCTE+`
		SELECT combined.user_id, COALESCE(SUM(combined.net_delta), 0)::text
		FROM combined
		JOIN users u ON u.id = combined.user_id
		WHERE u.is_bot = FALSE AND u.is_test = FALSE
		GROUP BY combined.user_id
	`, matchFinished, weekStart, weekEnd)
	if err != nil {
		return nil, fmt.Errorf("aggregate weekly net results: %w", err)
	}
	defer rows.Close()

	results := make([]weeklyNetRow, 0)
	for rows.Next() {
		var (
			userID       int64
			netResultStr string
		)
		if err := rows.Scan(&userID, &netResultStr); err != nil {
			return nil, fmt.Errorf("scan weekly net result: %w", err)
		}
		netResult, err := decimal.NewFromString(netResultStr)
		if err != nil {
			return nil, fmt.Errorf("parse weekly net result: %w", err)
		}
		results = append(results, weeklyNetRow{userID: userID, netResult: netResult})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate weekly net results: %w", err)
	}
	return results, nil
}

func (s *Service) getUserNetResult(ctx context.Context, userID int64, weekStart time.Time, weekEnd time.Time) (decimal.Decimal, error) {
	var netResultStr string
	err := s.pool.QueryRow(ctx, combinedNetResultsCTE+`
		SELECT COALESCE(SUM(combined.net_delta), 0)::text
		FROM combined
		JOIN users u ON u.id = combined.user_id
		WHERE u.is_bot = FALSE AND u.is_test = FALSE AND combined.user_id = $4
	`, matchFinished, weekStart, weekEnd, userID).Scan(&netResultStr)
	if err != nil {
		return decimal.Zero, fmt.Errorf("query user net result: %w", err)
	}

	netResult, err := decimal.NewFromString(netResultStr)
	if err != nil {
		return decimal.Zero, fmt.Errorf("parse user net result: %w", err)
	}
	return netResult, nil
}

func (s *Service) creditWeeklyCashback(ctx context.Context, userID int64, weekStart string, netResult decimal.Decimal, cashbackAmount decimal.Decimal) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin cashback transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var logID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO cashback_logs (user_id, week_start, net_result, cashback_amount)
		VALUES ($1, $2::date, $3, $4)
		ON CONFLICT (user_id, week_start) DO NOTHING
		RETURNING id
	`, userID, weekStart, netResult.StringFixed(moneyScale), cashbackAmount.StringFixed(moneyScale)).Scan(&logID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("insert cashback log: %w", err)
	}

	if err := s.walletService.CreditBonusTx(ctx, tx, userID, cashbackAmount, txTypeCashback, logID); err != nil {
		return false, err
	}

	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit cashback transaction: %w", err)
	}

	return true, nil
}

func (s *Service) ListCashbackHistory(ctx context.Context, userID int64, limit int, offset int) (CashbackHistory, error) {
	cashbackPct, err := readPctSetting(ctx, s.pool, settingCashbackPct, defaultCashbackPct)
	if err != nil {
		return CashbackHistory{}, err
	}

	weekStart, nextPayout := currentWeekBounds(s.now())
	currentWeekNet, err := s.getUserNetResult(ctx, userID, weekStart, nextPayout)
	if err != nil {
		return CashbackHistory{}, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, week_start::text, net_result::text, cashback_amount::text, created_at
		FROM cashback_logs
		WHERE user_id = $1
		ORDER BY week_start DESC, id DESC
		LIMIT $2 OFFSET $3
	`, userID, limit, offset)
	if err != nil {
		return CashbackHistory{}, fmt.Errorf("query cashback history: %w", err)
	}
	defer rows.Close()

	logs := make([]CashbackEntry, 0)
	for rows.Next() {
		var (
			entry       CashbackEntry
			netStr      string
			cashbackStr string
		)
		if err := rows.Scan(&entry.ID, &entry.WeekStart, &netStr, &cashbackStr, &entry.CreatedAt); err != nil {
			return CashbackHistory{}, fmt.Errorf("scan cashback log: %w", err)
		}

		netResult, err := decimal.NewFromString(netStr)
		if err != nil {
			return CashbackHistory{}, fmt.Errorf("parse cashback net result: %w", err)
		}
		cashbackAmount, err := decimal.NewFromString(cashbackStr)
		if err != nil {
			return CashbackHistory{}, fmt.Errorf("parse cashback amount: %w", err)
		}

		entry.NetResult = netResult.StringFixed(moneyScale)
		entry.CashbackAmount = cashbackAmount.StringFixed(moneyScale)
		logs = append(logs, entry)
	}
	if err := rows.Err(); err != nil {
		return CashbackHistory{}, fmt.Errorf("iterate cashback logs: %w", err)
	}

	return CashbackHistory{
		CashbackPct:    cashbackPct.StringFixed(pctScale),
		CurrentWeekNet: currentWeekNet.StringFixed(moneyScale),
		NextPayoutUTC:  nextPayout.UTC().Format(time.RFC3339),
		Logs:           logs,
		Items:          logs,
		Limit:          limit,
		Offset:         offset,
	}, nil
}

func calculateCashback(netResult decimal.Decimal, cashbackPct decimal.Decimal) decimal.Decimal {
	if netResult.GreaterThanOrEqual(decimal.Zero) {
		return decimal.Zero
	}
	return calculatePercentAmount(netResult.Abs(), cashbackPct)
}

func weekStartUTC(now time.Time) time.Time {
	utcNow := now.UTC()
	daysSinceMonday := (int(utcNow.Weekday()) + 6) % 7
	return time.Date(utcNow.Year(), utcNow.Month(), utcNow.Day()-daysSinceMonday, 0, 0, 0, 0, time.UTC)
}

func completedWeekBounds(now time.Time) (time.Time, time.Time) {
	currentStart := weekStartUTC(now)
	return currentStart.AddDate(0, 0, -7), currentStart
}

func currentWeekBounds(now time.Time) (time.Time, time.Time) {
	currentStart := weekStartUTC(now)
	return currentStart, currentStart.AddDate(0, 0, 7)
}
