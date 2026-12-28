package retention

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/wallet"
)

const (
	moneyScale int32 = 9

	periodWeekly  = "weekly"
	periodMonthly = "monthly"

	defaultTickerLimit = 15
	maxTickerLimit     = 50
	leaderboardLimit   = 50

	questPlayThreeMatches = "play_3_matches"
	questWinOneMatch      = "win_1_match"
	questPlayFivePoker    = "play_5_poker_hands"

	txTypeQuestReward = "quest_reward"
)

var (
	ErrInvalidPeriod       = errors.New("period must be weekly or monthly")
	ErrQuestNotFound       = errors.New("quest not found")
	ErrQuestNotCompleted   = errors.New("quest is not completed yet")
	ErrQuestAlreadyClaimed = errors.New("quest reward already claimed")

	dailyQuestSpecs = []questSpec{
		{
			code:   questPlayThreeMatches,
			title:  "3 ta o'yin o'ynang",
			target: 3,
			reward: decimal.RequireFromString("0.050000000"),
		},
		{
			code:   questWinOneMatch,
			title:  "1 ta g'alaba qozoning",
			target: 1,
			reward: decimal.RequireFromString("0.100000000"),
		},
		{
			code:   questPlayFivePoker,
			title:  "5 ta poker qo'li o'ynang",
			target: 5,
			reward: decimal.RequireFromString("0.050000000"),
		},
	}
)

type questSpec struct {
	code   string
	title  string
	target int
	reward decimal.Decimal
}

type TickerItem struct {
	ID           int64     `json:"id"`
	Source       string    `json:"source"`
	GameCode     string    `json:"game_code"`
	GameName     string    `json:"game_name"`
	Username     string    `json:"username"`
	PayoutAmount string    `json:"payout_amount"`
	FinishedAt   time.Time `json:"finished_at"`
}

type LeaderboardEntry struct {
	Rank          int    `json:"rank"`
	UserID        int64  `json:"user_id"`
	Username      string `json:"username"`
	DisplayName   string `json:"display_name"`
	ELORating     int    `json:"elo_rating"`
	MatchesPlayed int    `json:"matches_played"`
	Wins          int    `json:"wins"`
	NetProfit     string `json:"net_profit"`
}

type LeaderboardResponse struct {
	Period      string             `json:"period"`
	PeriodStart time.Time          `json:"period_start"`
	Entries     []LeaderboardEntry `json:"entries"`
	MyRank      *LeaderboardEntry  `json:"my_rank"`
}

type QuestItem struct {
	ID        int64  `json:"id"`
	QuestCode string `json:"quest_code"`
	Title     string `json:"title"`
	Progress  int    `json:"progress"`
	Target    int    `json:"target"`
	RewardTON string `json:"reward_ton"`
	Completed bool   `json:"completed"`
	Claimed   bool   `json:"claimed"`
}

type QuestsResponse struct {
	Date  string      `json:"date"`
	Items []QuestItem `json:"items"`
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type Service struct {
	pool          *pgxpool.Pool
	walletService *wallet.Service
	now           func() time.Time
}

func NewService(pool *pgxpool.Pool, walletService *wallet.Service) *Service {
	return &Service{
		pool:          pool,
		walletService: walletService,
		now:           time.Now,
	}
}

func (s *Service) GetActivityTicker(ctx context.Context, limit int) ([]TickerItem, error) {
	if limit <= 0 {
		limit = defaultTickerLimit
	}
	if limit > maxTickerLimit {
		limit = maxTickerLimit
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, source, game_code, game_name, username, payout_amount::text, finished_at
		FROM (
			SELECT m.id AS id,
			       'match' AS source,
			       g.code AS game_code,
			       g.name AS game_name,
			       COALESCE(NULLIF(u.username, ''), NULLIF(u.display_name, ''), 'Player') AS username,
			       mp.payout_amount AS payout_amount,
			       m.finished_at AS finished_at
			FROM matches m
			JOIN games g ON g.id = m.game_id
			JOIN users u ON u.id = m.winner_id
			JOIN match_players mp ON mp.match_id = m.id AND mp.user_id = m.winner_id
			WHERE m.status = 'finished'
			  AND m.is_draw = FALSE
			  AND m.is_free_game = FALSE
			  AND m.is_test_match = FALSE
			  AND u.is_test = FALSE
			  AND m.winner_id IS NOT NULL
			  AND m.finished_at IS NOT NULL
			  AND mp.payout_amount >= 0.10
			UNION ALL
			SELECT ph.id AS id,
			       'poker' AS source,
			       'poker' AS game_code,
			       pt.name AS game_name,
			       COALESCE(NULLIF(u.username, ''), NULLIF(u.display_name, ''), 'Player') AS username,
			       (php.payout_amount - php.bet_amount) AS payout_amount,
			       ph.finished_at AS finished_at
			FROM poker_hands ph
			JOIN poker_tables pt ON pt.id = ph.table_id
			JOIN poker_hand_players php ON php.hand_id = ph.id
			JOIN users u ON u.id = php.user_id
			WHERE ph.is_test_hand = FALSE
			  AND ph.is_free_hand = FALSE
			  AND u.is_test = FALSE
			  AND (php.payout_amount - php.bet_amount) >= 0.10
		) events
		ORDER BY finished_at DESC, id DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("query activity ticker: %w", err)
	}
	defer rows.Close()

	items := make([]TickerItem, 0)
	for rows.Next() {
		var (
			item      TickerItem
			payoutStr string
		)
		if err := rows.Scan(
			&item.ID,
			&item.Source,
			&item.GameCode,
			&item.GameName,
			&item.Username,
			&payoutStr,
			&item.FinishedAt,
		); err != nil {
			return nil, fmt.Errorf("scan ticker item: %w", err)
		}
		payout, err := decimal.NewFromString(payoutStr)
		if err != nil {
			return nil, fmt.Errorf("parse ticker payout: %w", err)
		}
		item.PayoutAmount = payout.StringFixed(moneyScale)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate ticker items: %w", err)
	}

	return items, nil
}

func (s *Service) GetLeaderboard(ctx context.Context, userID int64, rawPeriod string) (LeaderboardResponse, error) {
	period, err := normalizePeriod(rawPeriod)
	if err != nil {
		return LeaderboardResponse{}, err
	}

	periodStart := periodStartUTC(s.now(), period)
	rows, err := s.pool.Query(ctx, `
		WITH combined AS (
			SELECT mp.user_id,
			       (mp.payout_amount - mp.bet_amount) AS net_delta,
			       CASE WHEN m.winner_id = mp.user_id THEN 1 ELSE 0 END AS win_count,
			       1 AS game_count
			FROM match_players mp
			JOIN matches m ON m.id = mp.match_id
			WHERE m.status = 'finished' AND m.is_free_game = FALSE AND m.is_test_match = FALSE AND m.finished_at >= $1
			UNION ALL
			SELECT php.user_id,
			       (php.payout_amount - php.bet_amount) AS net_delta,
			       CASE WHEN php.payout_amount > php.bet_amount THEN 1 ELSE 0 END AS win_count,
			       1 AS game_count
			FROM poker_hand_players php
			JOIN poker_hands ph ON ph.id = php.hand_id
			WHERE ph.is_free_hand = FALSE AND ph.is_test_hand = FALSE AND ph.finished_at >= $1
		),
		ranked AS (
			SELECT ROW_NUMBER() OVER (
			           ORDER BY COALESCE(SUM(c.net_delta), 0) DESC,
			                    COALESCE(SUM(c.win_count), 0) DESC,
			                    u.elo_rating DESC,
			                    u.id ASC
			       )::int AS rank,
			       u.id AS user_id,
			       COALESCE(u.username, '') AS username,
			       COALESCE(u.display_name, '') AS display_name,
			       u.elo_rating,
			       COALESCE(SUM(c.game_count), 0)::int AS matches_played,
			       COALESCE(SUM(c.win_count), 0)::int AS wins,
			       COALESCE(SUM(c.net_delta), 0)::text AS net_profit
			FROM combined c
			JOIN users u ON u.id = c.user_id
			WHERE u.is_test = FALSE
			GROUP BY u.id, u.username, u.display_name, u.elo_rating
		)
		SELECT rank, user_id, username, display_name, elo_rating, matches_played, wins, net_profit
		FROM ranked
		WHERE rank <= $2 OR user_id = $3
		ORDER BY rank ASC
	`, periodStart, leaderboardLimit, userID)
	if err != nil {
		return LeaderboardResponse{}, fmt.Errorf("query leaderboard: %w", err)
	}
	defer rows.Close()

	entries := make([]LeaderboardEntry, 0)
	var myRank *LeaderboardEntry
	for rows.Next() {
		var (
			entry     LeaderboardEntry
			profitStr string
		)
		if err := rows.Scan(
			&entry.Rank,
			&entry.UserID,
			&entry.Username,
			&entry.DisplayName,
			&entry.ELORating,
			&entry.MatchesPlayed,
			&entry.Wins,
			&profitStr,
		); err != nil {
			return LeaderboardResponse{}, fmt.Errorf("scan leaderboard entry: %w", err)
		}
		profit, err := decimal.NewFromString(profitStr)
		if err != nil {
			return LeaderboardResponse{}, fmt.Errorf("parse leaderboard net_profit: %w", err)
		}
		entry.NetProfit = profit.StringFixed(moneyScale)
		if entry.Rank <= leaderboardLimit {
			entries = append(entries, entry)
		}
		if entry.UserID == userID {
			copyEntry := entry
			myRank = &copyEntry
		}
	}
	if err := rows.Err(); err != nil {
		return LeaderboardResponse{}, fmt.Errorf("iterate leaderboard entries: %w", err)
	}

	return LeaderboardResponse{
		Period:      period,
		PeriodStart: periodStart,
		Entries:     entries,
		MyRank:      myRank,
	}, nil
}

func (s *Service) ListQuests(ctx context.Context, userID int64) (QuestsResponse, error) {
	dayStart := startOfUTCDay(s.now())
	questDate := dayStart.Format("2006-01-02")

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return QuestsResponse{}, fmt.Errorf("begin list quests tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	counts, err := computeQuestCounts(ctx, tx, userID, dayStart)
	if err != nil {
		return QuestsResponse{}, err
	}

	items := make([]QuestItem, 0, len(dailyQuestSpecs))
	for _, spec := range dailyQuestSpecs {
		rawProgress := counts[spec.code]
		if rawProgress > spec.target {
			rawProgress = spec.target
		}

		var (
			id        int64
			progress  int
			target    int
			rewardStr string
			claimed   bool
		)
		if err := tx.QueryRow(ctx, `
			INSERT INTO daily_quests (user_id, quest_date, quest_code, progress, target, reward_ton, claimed)
			VALUES ($1, $2::date, $3, $4, $5, $6, FALSE)
			ON CONFLICT (user_id, quest_date, quest_code) DO UPDATE
			SET progress = CASE
				WHEN daily_quests.claimed THEN daily_quests.progress
				ELSE LEAST(EXCLUDED.progress, daily_quests.target)
			END
			RETURNING id, progress, target, reward_ton::text, claimed
		`, userID, questDate, spec.code, rawProgress, spec.target, spec.reward.StringFixed(moneyScale)).Scan(
			&id,
			&progress,
			&target,
			&rewardStr,
			&claimed,
		); err != nil {
			return QuestsResponse{}, fmt.Errorf("upsert daily quest %s: %w", spec.code, err)
		}

		reward, err := decimal.NewFromString(rewardStr)
		if err != nil {
			return QuestsResponse{}, fmt.Errorf("parse quest reward: %w", err)
		}

		items = append(items, QuestItem{
			ID:        id,
			QuestCode: spec.code,
			Title:     spec.title,
			Progress:  progress,
			Target:    target,
			RewardTON: reward.StringFixed(moneyScale),
			Completed: progress >= target,
			Claimed:   claimed,
		})
	}

	if err := tx.Commit(ctx); err != nil {
		return QuestsResponse{}, fmt.Errorf("commit list quests tx: %w", err)
	}

	return QuestsResponse{
		Date:  questDate,
		Items: items,
	}, nil
}

func (s *Service) ClaimQuest(ctx context.Context, userID int64, questID int64) (QuestItem, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return QuestItem{}, fmt.Errorf("begin claim quest tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		id        int64
		questDate time.Time
		questCode string
		target    int
		rewardStr string
		claimed   bool
	)
	err = tx.QueryRow(ctx, `
		SELECT id, quest_date, quest_code, target, reward_ton::text, claimed
		FROM daily_quests
		WHERE id = $1 AND user_id = $2
		FOR UPDATE
	`, questID, userID).Scan(&id, &questDate, &questCode, &target, &rewardStr, &claimed)
	if errors.Is(err, pgx.ErrNoRows) {
		return QuestItem{}, ErrQuestNotFound
	}
	if err != nil {
		return QuestItem{}, fmt.Errorf("lock daily quest: %w", err)
	}
	if claimed {
		return QuestItem{}, ErrQuestAlreadyClaimed
	}

	dayStart := startOfUTCDay(questDate)
	counts, err := computeQuestCounts(ctx, tx, userID, dayStart)
	if err != nil {
		return QuestItem{}, err
	}
	progress := counts[questCode]
	if progress > target {
		progress = target
	}
	if progress < target {
		return QuestItem{}, ErrQuestNotCompleted
	}

	reward, err := decimal.NewFromString(rewardStr)
	if err != nil {
		return QuestItem{}, fmt.Errorf("parse quest reward: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE daily_quests
		SET progress = $1, claimed = TRUE
		WHERE id = $2
	`, progress, id); err != nil {
		return QuestItem{}, fmt.Errorf("mark quest claimed: %w", err)
	}

	idempotencyKey := fmt.Sprintf("quest_reward:%d:%d", id, userID)
	if err := s.walletService.CreditBonusTxWithKey(ctx, tx, userID, reward, txTypeQuestReward, id, idempotencyKey); err != nil {
		return QuestItem{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return QuestItem{}, fmt.Errorf("commit claim quest tx: %w", err)
	}

	return QuestItem{
		ID:        id,
		QuestCode: questCode,
		Title:     questTitleByCode(questCode),
		Progress:  progress,
		Target:    target,
		RewardTON: reward.StringFixed(moneyScale),
		Completed: true,
		Claimed:   true,
	}, nil
}

func computeQuestCounts(ctx context.Context, q rowQuerier, userID int64, dayStart time.Time) (map[string]int, error) {
	dayEnd := dayStart.Add(24 * time.Hour)

	var (
		matchesPlayed int
		matchesWon    int
		pokerHands    int
	)
	if err := q.QueryRow(ctx, `
		SELECT COUNT(*)::int,
		       COALESCE(SUM(CASE WHEN m.winner_id = $1 THEN 1 ELSE 0 END), 0)::int
		FROM match_players mp
		JOIN matches m ON m.id = mp.match_id
		WHERE mp.user_id = $1
		  AND m.status = 'finished'
		  AND m.is_free_game = FALSE
		  AND m.finished_at >= $2
		  AND m.finished_at < $3
	`, userID, dayStart, dayEnd).Scan(&matchesPlayed, &matchesWon); err != nil {
		return nil, fmt.Errorf("count daily matches: %w", err)
	}

	if err := q.QueryRow(ctx, `
		SELECT COUNT(*)::int
		FROM poker_hand_players php
		JOIN poker_hands ph ON ph.id = php.hand_id
		WHERE php.user_id = $1
		  AND ph.is_free_hand = FALSE
		  AND ph.finished_at >= $2
		  AND ph.finished_at < $3
	`, userID, dayStart, dayEnd).Scan(&pokerHands); err != nil {
		return nil, fmt.Errorf("count daily poker hands: %w", err)
	}

	return map[string]int{
		questPlayThreeMatches: matchesPlayed,
		questWinOneMatch:      matchesWon,
		questPlayFivePoker:    pokerHands,
	}, nil
}

func normalizePeriod(raw string) (string, error) {
	period := strings.ToLower(strings.TrimSpace(raw))
	if period == "" {
		return periodWeekly, nil
	}
	if period != periodWeekly && period != periodMonthly {
		return "", ErrInvalidPeriod
	}
	return period, nil
}

func startOfUTCDay(t time.Time) time.Time {
	utc := t.UTC()
	return time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
}

func periodStartUTC(t time.Time, period string) time.Time {
	utc := t.UTC()
	if period == periodMonthly {
		return time.Date(utc.Year(), utc.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	dayStart := startOfUTCDay(utc)
	offset := int(dayStart.Weekday()) - int(time.Monday)
	if offset < 0 {
		offset += 7
	}
	return dayStart.AddDate(0, 0, -offset)
}

func questTitleByCode(code string) string {
	for _, spec := range dailyQuestSpecs {
		if spec.code == code {
			return spec.title
		}
	}
	return code
}
