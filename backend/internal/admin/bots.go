package admin

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/db"
)

type BotLedgerRow struct {
	ID                  int64     `json:"id"`
	GameCode            string    `json:"game_code"`
	ReferenceType       string    `json:"reference_type"`
	ReferenceID         int64     `json:"reference_id"`
	HumanUserID         int64     `json:"human_user_id"`
	HumanUsername       string    `json:"human_username"`
	BotUserID           int64     `json:"bot_user_id"`
	BotUsername         string    `json:"bot_username"`
	HumanBet            string    `json:"human_bet"`
	HumanPayout         string    `json:"human_payout"`
	HouseNetDelta       string    `json:"house_net_delta"`
	LockedProfitDelta   string    `json:"locked_profit_delta"`
	GivebackPoolDelta   string    `json:"giveback_pool_delta"`
	SkillModeUsed       string    `json:"skill_mode_used"`
	WasReservedGiveback bool      `json:"was_reserved_giveback"`
	CreatedAt           time.Time `json:"created_at"`
}

type SharkBlockedUser struct {
	UserID              int64     `json:"user_id"`
	Username            string    `json:"username"`
	MatchesVsBots       int       `json:"matches_vs_bots"`
	WinsVsBots          int       `json:"wins_vs_bots"`
	ConsecutiveWinsApex int       `json:"consecutive_wins_vs_apex"`
	NetProfitVsBots     string    `json:"net_profit_vs_bots"`
	SharkBlockedUntil   time.Time `json:"shark_blocked_until"`
}

type BotConfigPayload struct {
	BotsEnabled                bool   `json:"bots_enabled"`
	BotsTargetOnline           int    `json:"bots_target_online"`
	BotsMinOnlineNight         int    `json:"bots_min_online_night"`
	BotsMaxOnlinePeak          int    `json:"bots_max_online_peak"`
	BotsGivebackSharePct       string `json:"bots_giveback_share_pct"`
	BotsMaxSingleGivebackPct   string `json:"bots_max_single_giveback_share_pct"`
	BotsMaxGivebackPerUser24h  int    `json:"bots_max_giveback_per_user_24h"`
	BotsBootstrapMaxStake      string `json:"bots_bootstrap_max_stake"`
	BotsMax1v1Stake            string `json:"bots_max_1v1_stake"`
	BotsMaxPokerBB             string `json:"bots_max_poker_bb"`
	BotsAmbientLiveMatches     int    `json:"bots_ambient_live_matches"`
	BotsSharkMaxApexWins       int    `json:"bots_shark_max_apex_wins"`
	BotsSharkMaxNetProfit      string `json:"bots_shark_max_net_profit"`
	MinStakeTON                string `json:"min_stake_ton"`
	HumanMatchmakingWaitMinSec int    `json:"human_matchmaking_wait_min_sec"`
	HumanMatchmakingWaitMaxSec int    `json:"human_matchmaking_wait_max_sec"`
	FreeDailyGamesLimit        int    `json:"free_daily_games_limit"`
	StoryShareMinPokerWinTON   string `json:"story_share_min_poker_win_ton"`
}

type BotConfigUpdateInput struct {
	BotsEnabled                *bool            `json:"bots_enabled"`
	BotsTargetOnline           *int             `json:"bots_target_online"`
	BotsMinOnlineNight         *int             `json:"bots_min_online_night"`
	BotsMaxOnlinePeak          *int             `json:"bots_max_online_peak"`
	BotsGivebackSharePct       *decimal.Decimal `json:"bots_giveback_share_pct"`
	BotsMaxSingleGivebackPct   *decimal.Decimal `json:"bots_max_single_giveback_share_pct"`
	BotsMaxGivebackPerUser24h  *int             `json:"bots_max_giveback_per_user_24h"`
	BotsBootstrapMaxStake      *decimal.Decimal `json:"bots_bootstrap_max_stake"`
	BotsMax1v1Stake            *decimal.Decimal `json:"bots_max_1v1_stake"`
	BotsMaxPokerBB             *decimal.Decimal `json:"bots_max_poker_bb"`
	BotsAmbientLiveMatches     *int             `json:"bots_ambient_live_matches"`
	BotsSharkMaxApexWins       *int             `json:"bots_shark_max_apex_wins"`
	BotsSharkMaxNetProfit      *decimal.Decimal `json:"bots_shark_max_net_profit"`
	MinStakeTON                *decimal.Decimal `json:"min_stake_ton"`
	HumanMatchmakingWaitMinSec *int             `json:"human_matchmaking_wait_min_sec"`
	HumanMatchmakingWaitMaxSec *int             `json:"human_matchmaking_wait_max_sec"`
	FreeDailyGamesLimit        *int             `json:"free_daily_games_limit"`
	StoryShareMinPokerWinTON   *decimal.Decimal `json:"story_share_min_poker_win_ton"`
}

type BotStatsResponse struct {
	BotsEnabled             bool               `json:"bots_enabled"`
	TotalBots               int                `json:"total_bots"`
	CurrentlyOnlineBots     int                `json:"currently_online_bots"`
	ActiveBotPokerSeats     int                `json:"active_bot_poker_seats"`
	ActiveBotVsHumanMatches int                `json:"active_bot_vs_human_matches"`
	ActiveAmbientMatches    int                `json:"active_ambient_matches"`
	TotalBotWins            string             `json:"total_bot_wins"`
	TotalBotLosses          string             `json:"total_bot_losses"`
	LockedHouseProfit       string             `json:"locked_house_profit"`
	AvailableGivebackPool   string             `json:"available_giveback_pool"`
	ReservedGivebackPool    string             `json:"reserved_giveback_pool"`
	RecoveryDebt            string             `json:"recovery_debt"`
	GivebackSharePct        string             `json:"giveback_share_pct"`
	SchedulerAlive          bool               `json:"scheduler_alive"`
	LastSchedulerTickAt     *time.Time         `json:"last_scheduler_tick_at,omitempty"`
	LastBotMoveAt           *time.Time         `json:"last_bot_move_at,omitempty"`
	MovesLast5m             int                `json:"moves_last_5m"`
	WatchdogRecoveriesToday int                `json:"watchdog_recoveries_today"`
	Config                  BotConfigPayload   `json:"config"`
	RecentLedger            []BotLedgerRow     `json:"recent_ledger"`
	SharkBlockedUsers       []SharkBlockedUser `json:"shark_blocked_users"`
}

type unblockSharkResponse struct {
	UserID    int64 `json:"user_id"`
	Unblocked bool  `json:"unblocked"`
}

type BotListRow struct {
	UserID            int64    `json:"user_id"`
	Username          string   `json:"username"`
	FirstName         string   `json:"first_name"`
	Elo               int      `json:"elo"`
	PersonaTier       string   `json:"persona_tier"`
	PreferredGames    []string `json:"preferred_games"`
	ActiveHourStart   int      `json:"active_hour_start"`
	ActiveHourEnd     int      `json:"active_hour_end"`
	IsCurrentlyOnline bool     `json:"is_currently_online"`
	CurrentActivity   string   `json:"current_activity"`
	MatchesToday      int      `json:"matches_today"`
	WinsVsHumans      int      `json:"wins_vs_humans"`
	LossesVsHumans    int      `json:"losses_vs_humans"`
}

type BotListPage struct {
	Items  []BotListRow `json:"items"`
	Total  int64        `json:"total"`
	Limit  int          `json:"limit"`
	Offset int          `json:"offset"`
}

type BotSyncResponse struct {
	Synced int `json:"synced"`
}

func defaultBotConfigPayload() BotConfigPayload {
	return BotConfigPayload{
		BotsEnabled:                true,
		BotsTargetOnline:           18,
		BotsMinOnlineNight:         12,
		BotsMaxOnlinePeak:          46,
		BotsGivebackSharePct:       "80.00",
		BotsMaxSingleGivebackPct:   "25.00",
		BotsMaxGivebackPerUser24h:  2,
		BotsBootstrapMaxStake:      "0.250000000",
		BotsMax1v1Stake:            "5.000000000",
		BotsMaxPokerBB:             "0.200000000",
		BotsAmbientLiveMatches:     3,
		BotsSharkMaxApexWins:       2,
		BotsSharkMaxNetProfit:      "1.000000000",
		MinStakeTON:                "0.100000000",
		HumanMatchmakingWaitMinSec: 8,
		HumanMatchmakingWaitMaxSec: 18,
		FreeDailyGamesLimit:        3,
		StoryShareMinPokerWinTON:   "0.500000000",
	}
}

func (s *Service) loadBotConfig(ctx context.Context) (BotConfigPayload, error) {
	cfg := defaultBotConfigPayload()
	rows, err := s.pool.Query(ctx, `
		SELECT key, value FROM system_settings
		WHERE key LIKE 'bots_%' OR key IN ('min_stake_ton', 'human_matchmaking_wait_min_sec', 'human_matchmaking_wait_max_sec', 'free_daily_games_limit', 'story_share_min_poker_win_ton')
	`)
	if err != nil {
		return cfg, fmt.Errorf("load bot settings: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var key, val string
		if err := rows.Scan(&key, &val); err != nil {
			return cfg, fmt.Errorf("scan bot setting: %w", err)
		}
		trimmed := strings.TrimSpace(val)
		switch key {
		case "bots_enabled":
			cfg.BotsEnabled = strings.EqualFold(trimmed, "true")
		case "bots_target_online":
			if v, err := strconv.Atoi(trimmed); err == nil && v >= 0 {
				cfg.BotsTargetOnline = v
			}
		case "bots_min_online_night":
			if v, err := strconv.Atoi(trimmed); err == nil && v >= 0 {
				cfg.BotsMinOnlineNight = v
			}
		case "bots_max_online_peak":
			if v, err := strconv.Atoi(trimmed); err == nil && v >= 0 {
				cfg.BotsMaxOnlinePeak = v
			}
		case "bots_giveback_share_pct":
			if d, err := decimal.NewFromString(trimmed); err == nil {
				cfg.BotsGivebackSharePct = d.StringFixed(pctScale)
			}
		case "bots_max_single_giveback_share_pct":
			if d, err := decimal.NewFromString(trimmed); err == nil {
				cfg.BotsMaxSingleGivebackPct = d.StringFixed(pctScale)
			}
		case "bots_max_giveback_per_user_24h":
			if v, err := strconv.Atoi(trimmed); err == nil && v >= 0 {
				cfg.BotsMaxGivebackPerUser24h = v
			}
		case "bots_bootstrap_max_stake":
			if formatted, err := parseAndFormatMoney(trimmed); err == nil {
				cfg.BotsBootstrapMaxStake = formatted
			}
		case "bots_max_1v1_stake":
			if formatted, err := parseAndFormatMoney(trimmed); err == nil {
				cfg.BotsMax1v1Stake = formatted
			}
		case "bots_max_poker_bb":
			if formatted, err := parseAndFormatMoney(trimmed); err == nil {
				cfg.BotsMaxPokerBB = formatted
			}
		case "bots_ambient_live_matches":
			if v, err := strconv.Atoi(trimmed); err == nil && v >= 0 {
				cfg.BotsAmbientLiveMatches = v
			}
		case "bots_shark_max_apex_wins":
			if v, err := strconv.Atoi(trimmed); err == nil && v > 0 {
				cfg.BotsSharkMaxApexWins = v
			}
		case "bots_shark_max_net_profit":
			if formatted, err := parseAndFormatMoney(trimmed); err == nil {
				cfg.BotsSharkMaxNetProfit = formatted
			}
		case "min_stake_ton":
			if formatted, err := parseAndFormatMoney(trimmed); err == nil {
				cfg.MinStakeTON = formatted
			}
		case "human_matchmaking_wait_min_sec":
			if v, err := strconv.Atoi(trimmed); err == nil && v >= 0 {
				cfg.HumanMatchmakingWaitMinSec = v
			}
		case "human_matchmaking_wait_max_sec":
			if v, err := strconv.Atoi(trimmed); err == nil && v >= 0 {
				cfg.HumanMatchmakingWaitMaxSec = v
			}
		case "free_daily_games_limit":
			if v, err := strconv.Atoi(trimmed); err == nil && v >= 0 {
				cfg.FreeDailyGamesLimit = v
			}
		case "story_share_min_poker_win_ton":
			if formatted, err := parseAndFormatMoney(trimmed); err == nil {
				cfg.StoryShareMinPokerWinTON = formatted
			}
		}
	}
	if err := rows.Err(); err != nil {
		return cfg, fmt.Errorf("iterate bot settings: %w", err)
	}
	return cfg, nil
}

func (s *Service) GetBotStats(ctx context.Context) (BotStatsResponse, error) {
	out := BotStatsResponse{
		Config:                defaultBotConfigPayload(),
		TotalBotWins:          "0.000000000",
		TotalBotLosses:        "0.000000000",
		LockedHouseProfit:     "0.000000000",
		AvailableGivebackPool: "0.000000000",
		ReservedGivebackPool:  "0.000000000",
		RecoveryDebt:          "0.000000000",
		GivebackSharePct:      defaultBotConfigPayload().BotsGivebackSharePct,
		RecentLedger:          make([]BotLedgerRow, 0),
		SharkBlockedUsers:     make([]SharkBlockedUser, 0),
	}
	if s == nil || s.pool == nil {
		if s != nil && s.botRuntime != nil {
			h := s.botRuntime.HealthSnapshot()
			out.SchedulerAlive = h.SchedulerAlive
			out.LastSchedulerTickAt = h.LastSchedulerTickAt
			out.LastBotMoveAt = h.LastBotMoveAt
			out.MovesLast5m = h.MovesLast5m
			out.WatchdogRecoveriesToday = h.WatchdogRecoveriesToday
		}
		return out, nil
	}
	if s.botRuntime != nil {
		h := s.botRuntime.HealthSnapshot()
		out.SchedulerAlive = h.SchedulerAlive
		out.LastSchedulerTickAt = h.LastSchedulerTickAt
		out.LastBotMoveAt = h.LastBotMoveAt
		out.MovesLast5m = h.MovesLast5m
		out.WatchdogRecoveriesToday = h.WatchdogRecoveriesToday
	}

	cfg, err := s.loadBotConfig(ctx)
	if err != nil {
		s.logger.Error("load_bot_config_failed", "error", err)
		return BotStatsResponse{}, err
	}
	out.BotsEnabled = cfg.BotsEnabled
	out.GivebackSharePct = cfg.BotsGivebackSharePct
	out.Config = cfg

	var activeBotsCount int
	err = s.pool.QueryRow(ctx, `
		SELECT
			COALESCE((SELECT COUNT(*) FROM users WHERE is_bot = TRUE), 0),
			COALESCE((SELECT COUNT(*) FROM poker_table_seats pts JOIN users u ON u.id = pts.user_id WHERE u.is_bot = TRUE), 0),
			COALESCE((SELECT COUNT(*) FROM matches m WHERE m.status = 'active' AND m.is_bot_only = FALSE AND m.is_test_match = FALSE
				AND EXISTS (SELECT 1 FROM match_players mp JOIN users u ON u.id = mp.user_id WHERE mp.match_id = m.id AND u.is_bot = TRUE)), 0),
			COALESCE((SELECT COUNT(*) FROM matches WHERE status = 'active' AND is_bot_only = TRUE), 0),
			COALESCE((SELECT COUNT(DISTINCT u.id) FROM users u WHERE u.is_bot = TRUE AND (
				EXISTS (SELECT 1 FROM poker_table_seats pts WHERE pts.user_id = u.id)
				OR EXISTS (SELECT 1 FROM match_players mp JOIN matches m ON m.id = mp.match_id WHERE mp.user_id = u.id AND m.status = 'active')
			)), 0)
	`).Scan(
		&out.TotalBots,
		&out.ActiveBotPokerSeats,
		&out.ActiveBotVsHumanMatches,
		&out.ActiveAmbientMatches,
		&activeBotsCount,
	)
	if err != nil {
		s.logger.Error("query_bot_runtime_counts_failed", "error", err)
		return BotStatsResponse{}, fmt.Errorf("query bot runtime counts: %w", err)
	}
	if cfg.BotsEnabled {
		out.CurrentlyOnlineBots = activeBotsCount
	}

	var winsStr, lossesStr, lockedStr, availStr, reservedStr, debtStr string
	err = s.pool.QueryRow(ctx, `
		SELECT COALESCE(total_bot_wins, 0)::text,
		       COALESCE(total_bot_losses, 0)::text,
		       COALESCE(locked_house_profit, 0)::text,
		       COALESCE(available_giveback_pool, 0)::text,
		       COALESCE(reserved_giveback_pool, 0)::text,
		       COALESCE(recovery_debt, 0)::text
		FROM bot_pool_state
		WHERE id = 1
	`).Scan(&winsStr, &lossesStr, &lockedStr, &availStr, &reservedStr, &debtStr)
	if err == nil {
		if v, e := parseAndFormatMoney(winsStr); e == nil {
			out.TotalBotWins = v
		}
		if v, e := parseAndFormatMoney(lossesStr); e == nil {
			out.TotalBotLosses = v
		}
		if v, e := parseAndFormatMoney(lockedStr); e == nil {
			out.LockedHouseProfit = v
		}
		if v, e := parseAndFormatMoney(availStr); e == nil {
			out.AvailableGivebackPool = v
		}
		if v, e := parseAndFormatMoney(reservedStr); e == nil {
			out.ReservedGivebackPool = v
		}
		if v, e := parseAndFormatMoney(debtStr); e == nil {
			out.RecoveryDebt = v
		}
	} else if !errors.Is(err, pgx.ErrNoRows) && !errors.Is(err, sql.ErrNoRows) {
		s.logger.Error("query_bot_pool_state_failed", "error", err)
		return BotStatsResponse{}, fmt.Errorf("query bot pool state: %w", err)
	}

	ledgerRows, err := s.pool.Query(ctx, `
		SELECT l.id, COALESCE(l.game_code, ''), COALESCE(l.reference_type, ''), l.reference_id,
		       l.human_user_id, COALESCE(NULLIF(h.username, ''), NULLIF(h.display_name, ''), '#' || l.human_user_id::text),
		       l.bot_user_id, COALESCE(NULLIF(b.username, ''), NULLIF(b.display_name, ''), '#' || l.bot_user_id::text),
		       COALESCE(l.human_bet, 0)::text, COALESCE(l.human_payout, 0)::text, COALESCE(l.house_net_delta, 0)::text,
		       COALESCE(l.locked_profit_delta, 0)::text, COALESCE(l.giveback_pool_delta, 0)::text,
		       COALESCE(l.skill_mode_used, 'apex'), COALESCE(l.was_reserved_giveback, FALSE), l.created_at
		FROM bot_house_ledger l
		JOIN users h ON h.id = l.human_user_id
		JOIN users b ON b.id = l.bot_user_id
		WHERE h.is_bot = FALSE AND h.is_test = FALSE
		ORDER BY l.created_at DESC, l.id DESC
		LIMIT 50
	`)
	if err != nil {
		s.logger.Error("query_bot_ledger_failed", "error", err)
		return BotStatsResponse{}, fmt.Errorf("query bot ledger: %w", err)
	}
	defer ledgerRows.Close()

	for ledgerRows.Next() {
		var row BotLedgerRow
		var createdAt sql.NullTime
		if err := ledgerRows.Scan(
			&row.ID, &row.GameCode, &row.ReferenceType, &row.ReferenceID,
			&row.HumanUserID, &row.HumanUsername,
			&row.BotUserID, &row.BotUsername,
			&row.HumanBet, &row.HumanPayout, &row.HouseNetDelta,
			&row.LockedProfitDelta, &row.GivebackPoolDelta,
			&row.SkillModeUsed, &row.WasReservedGiveback, &createdAt,
		); err != nil {
			s.logger.Error("scan_bot_ledger_failed", "error", err)
			return BotStatsResponse{}, fmt.Errorf("scan bot ledger: %w", err)
		}
		if createdAt.Valid {
			row.CreatedAt = createdAt.Time
		}
		out.RecentLedger = append(out.RecentLedger, row)
	}
	if err := ledgerRows.Err(); err != nil {
		s.logger.Error("iterate_bot_ledger_failed", "error", err)
		return BotStatsResponse{}, fmt.Errorf("iterate bot ledger: %w", err)
	}

	sharkRows, err := s.pool.Query(ctx, `
		SELECT hp.user_id, COALESCE(NULLIF(u.username, ''), NULLIF(u.display_name, ''), '#' || hp.user_id::text),
		       COALESCE(hp.matches_vs_bots, 0), COALESCE(hp.wins_vs_bots, 0), COALESCE(hp.consecutive_wins_vs_apex, 0),
		       COALESCE(hp.net_profit_vs_bots, 0)::text, hp.shark_blocked_until
		FROM human_bot_profile hp
		JOIN users u ON u.id = hp.user_id
		WHERE hp.shark_blocked_until IS NOT NULL AND hp.shark_blocked_until > NOW()
		  AND u.is_bot = FALSE AND u.is_test = FALSE
		ORDER BY hp.shark_blocked_until DESC
	`)
	if err != nil {
		s.logger.Error("query_shark_blocked_failed", "error", err)
		return BotStatsResponse{}, fmt.Errorf("query shark blocked users: %w", err)
	}
	defer sharkRows.Close()

	for sharkRows.Next() {
		var row SharkBlockedUser
		var blockedUntil sql.NullTime
		if err := sharkRows.Scan(
			&row.UserID, &row.Username, &row.MatchesVsBots, &row.WinsVsBots,
			&row.ConsecutiveWinsApex, &row.NetProfitVsBots, &blockedUntil,
		); err != nil {
			s.logger.Error("scan_shark_blocked_failed", "error", err)
			return BotStatsResponse{}, fmt.Errorf("scan shark blocked user: %w", err)
		}
		if blockedUntil.Valid {
			row.SharkBlockedUntil = blockedUntil.Time
		}
		out.SharkBlockedUsers = append(out.SharkBlockedUsers, row)
	}
	if err := sharkRows.Err(); err != nil {
		s.logger.Error("iterate_shark_blocked_failed", "error", err)
		return BotStatsResponse{}, fmt.Errorf("iterate shark blocked users: %w", err)
	}

	return out, nil
}

func (s *Service) UpdateBotConfig(ctx context.Context, input BotConfigUpdateInput) (BotConfigPayload, error) {
	updates := make(map[string]string, 16)

	if input.BotsEnabled != nil {
		if *input.BotsEnabled {
			updates["bots_enabled"] = "true"
		} else {
			updates["bots_enabled"] = "false"
		}
	}
	if input.BotsTargetOnline != nil {
		if *input.BotsTargetOnline < 0 || *input.BotsTargetOnline > 100 {
			return BotConfigPayload{}, ErrInvalidSetting
		}
		updates["bots_target_online"] = strconv.Itoa(*input.BotsTargetOnline)
	}
	if input.BotsMinOnlineNight != nil {
		if *input.BotsMinOnlineNight < 0 || *input.BotsMinOnlineNight > 100 {
			return BotConfigPayload{}, ErrInvalidSetting
		}
		updates["bots_min_online_night"] = strconv.Itoa(*input.BotsMinOnlineNight)
	}
	if input.BotsMaxOnlinePeak != nil {
		if *input.BotsMaxOnlinePeak < 0 || *input.BotsMaxOnlinePeak > 100 {
			return BotConfigPayload{}, ErrInvalidSetting
		}
		updates["bots_max_online_peak"] = strconv.Itoa(*input.BotsMaxOnlinePeak)
	}
	if input.BotsGivebackSharePct != nil {
		minPct := decimal.RequireFromString("50.0")
		maxPct := decimal.RequireFromString("95.0")
		if input.BotsGivebackSharePct.LessThan(minPct) || input.BotsGivebackSharePct.GreaterThan(maxPct) {
			return BotConfigPayload{}, ErrInvalidSetting
		}
		updates["bots_giveback_share_pct"] = input.BotsGivebackSharePct.StringFixed(pctScale)
	}
	if input.BotsMaxSingleGivebackPct != nil {
		minPct := decimal.RequireFromString("5.0")
		maxPct := decimal.RequireFromString("50.0")
		if input.BotsMaxSingleGivebackPct.LessThan(minPct) || input.BotsMaxSingleGivebackPct.GreaterThan(maxPct) {
			return BotConfigPayload{}, ErrInvalidSetting
		}
		updates["bots_max_single_giveback_share_pct"] = input.BotsMaxSingleGivebackPct.StringFixed(pctScale)
	}
	if input.BotsMaxGivebackPerUser24h != nil {
		if *input.BotsMaxGivebackPerUser24h < 0 || *input.BotsMaxGivebackPerUser24h > 100 {
			return BotConfigPayload{}, ErrInvalidSetting
		}
		updates["bots_max_giveback_per_user_24h"] = strconv.Itoa(*input.BotsMaxGivebackPerUser24h)
	}
	if input.BotsBootstrapMaxStake != nil {
		if !isNonNegativeMoney(*input.BotsBootstrapMaxStake) {
			return BotConfigPayload{}, ErrInvalidSetting
		}
		updates["bots_bootstrap_max_stake"] = input.BotsBootstrapMaxStake.StringFixed(moneyScale)
	}
	if input.BotsMax1v1Stake != nil {
		if !isNonNegativeMoney(*input.BotsMax1v1Stake) {
			return BotConfigPayload{}, ErrInvalidSetting
		}
		updates["bots_max_1v1_stake"] = input.BotsMax1v1Stake.StringFixed(moneyScale)
	}
	if input.BotsMaxPokerBB != nil {
		if !isNonNegativeMoney(*input.BotsMaxPokerBB) {
			return BotConfigPayload{}, ErrInvalidSetting
		}
		updates["bots_max_poker_bb"] = input.BotsMaxPokerBB.StringFixed(moneyScale)
	}
	if input.BotsAmbientLiveMatches != nil {
		if *input.BotsAmbientLiveMatches < 0 || *input.BotsAmbientLiveMatches > 50 {
			return BotConfigPayload{}, ErrInvalidSetting
		}
		updates["bots_ambient_live_matches"] = strconv.Itoa(*input.BotsAmbientLiveMatches)
	}
	if input.BotsSharkMaxApexWins != nil {
		if *input.BotsSharkMaxApexWins < 1 || *input.BotsSharkMaxApexWins > 100 {
			return BotConfigPayload{}, ErrInvalidSetting
		}
		updates["bots_shark_max_apex_wins"] = strconv.Itoa(*input.BotsSharkMaxApexWins)
	}
	if input.BotsSharkMaxNetProfit != nil {
		if !isNonNegativeMoney(*input.BotsSharkMaxNetProfit) {
			return BotConfigPayload{}, ErrInvalidSetting
		}
		updates["bots_shark_max_net_profit"] = input.BotsSharkMaxNetProfit.StringFixed(moneyScale)
	}
	if input.MinStakeTON != nil {
		if !isNonNegativeMoney(*input.MinStakeTON) {
			return BotConfigPayload{}, ErrInvalidSetting
		}
		if input.MinStakeTON.LessThan(db.HardMinStakeTON) {
			return BotConfigPayload{}, ErrMinStake
		}
		updates["min_stake_ton"] = input.MinStakeTON.StringFixed(moneyScale)
	}
	if input.HumanMatchmakingWaitMinSec != nil {
		if *input.HumanMatchmakingWaitMinSec < 0 || *input.HumanMatchmakingWaitMinSec > 300 {
			return BotConfigPayload{}, ErrInvalidSetting
		}
		updates["human_matchmaking_wait_min_sec"] = strconv.Itoa(*input.HumanMatchmakingWaitMinSec)
	}
	if input.HumanMatchmakingWaitMaxSec != nil {
		if *input.HumanMatchmakingWaitMaxSec < 0 || *input.HumanMatchmakingWaitMaxSec > 300 {
			return BotConfigPayload{}, ErrInvalidSetting
		}
		updates["human_matchmaking_wait_max_sec"] = strconv.Itoa(*input.HumanMatchmakingWaitMaxSec)
	}
	if input.FreeDailyGamesLimit != nil {
		if *input.FreeDailyGamesLimit < 0 || *input.FreeDailyGamesLimit > 1000 {
			return BotConfigPayload{}, ErrInvalidSetting
		}
		updates["free_daily_games_limit"] = strconv.Itoa(*input.FreeDailyGamesLimit)
	}
	if input.StoryShareMinPokerWinTON != nil {
		if !isNonNegativeMoney(*input.StoryShareMinPokerWinTON) {
			return BotConfigPayload{}, ErrInvalidSetting
		}
		updates["story_share_min_poker_win_ton"] = input.StoryShareMinPokerWinTON.StringFixed(moneyScale)
	}

	if len(updates) == 0 {
		return BotConfigPayload{}, ErrInvalidSetting
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return BotConfigPayload{}, fmt.Errorf("begin bot config update: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	for k, v := range updates {
		if _, err := tx.Exec(ctx, `
			INSERT INTO system_settings (key, value, updated_at)
			VALUES ($1, $2, NOW())
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()
		`, k, v); err != nil {
			return BotConfigPayload{}, fmt.Errorf("upsert bot setting %s: %w", k, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return BotConfigPayload{}, fmt.Errorf("commit bot config update: %w", err)
	}
	return s.loadBotConfig(ctx)
}

func (s *Service) UnblockSharkUser(ctx context.Context, userID int64) error {
	if userID <= 0 {
		return ErrUserNotFound
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE human_bot_profile
		SET shark_blocked_until = NULL,
		    consecutive_wins_vs_apex = 0,
		    updated_at = NOW()
		WHERE user_id = $1
	`, userID)
	if err != nil {
		return fmt.Errorf("unblock shark user: %w", err)
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)`, userID).Scan(&exists); err != nil {
			return fmt.Errorf("check user exists: %w", err)
		}
		if !exists {
			return ErrUserNotFound
		}
	}
	return nil
}

func (s *Service) ListBots(ctx context.Context, rawQuery string, limit int, offset int) (BotListPage, error) {
	out := BotListPage{
		Items:  make([]BotListRow, 0),
		Total:  0,
		Limit:  limit,
		Offset: offset,
	}
	if s == nil || s.pool == nil {
		return out, nil
	}

	cfg, err := s.loadBotConfig(ctx)
	if err != nil {
		s.logger.Error("load_bot_config_for_list_failed", "error", err)
		return BotListPage{}, err
	}

	query := strings.TrimSpace(rawQuery)
	likePattern := "%" + escapeLikePattern(query) + "%"

	if err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM users u
		WHERE u.is_bot = TRUE
		  AND (
			$1 = ''
			OR COALESCE(u.username, '') ILIKE $2 ESCAPE '\'
			OR COALESCE(u.display_name, '') ILIKE $2 ESCAPE '\'
			OR u.id::text = $1
		  )
	`, query, likePattern).Scan(&out.Total); err != nil {
		s.logger.Error("count_admin_bots_failed", "error", err)
		return BotListPage{}, fmt.Errorf("count admin bots: %w", err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT
			u.id,
			COALESCE(u.username, ''),
			COALESCE(NULLIF(u.display_name, ''), NULLIF(u.username, ''), '#' || u.id::text),
			COALESCE(u.elo_rating, 1000),
			COALESCE(bp.persona_tier, 'strong'),
			COALESCE(bp.preferred_games, ARRAY['poker','bura','chess','checkers']::TEXT[]),
			COALESCE(bp.active_hour_start, 8),
			COALESCE(bp.active_hour_end, 23),
			EXISTS(SELECT 1 FROM poker_table_seats pts WHERE pts.user_id = u.id) AS in_poker,
			EXISTS(
				SELECT 1 FROM match_players mp
				JOIN matches m ON m.id = mp.match_id
				WHERE mp.user_id = u.id AND m.status = 'active'
			) AS in_match,
			COALESCE((
				SELECT COUNT(*) FROM match_players mp
				JOIN matches m ON m.id = mp.match_id
				WHERE mp.user_id = u.id AND m.created_at >= CURRENT_DATE
			), 0) AS matches_today,
			COALESCE((
				SELECT COUNT(*) FROM bot_house_ledger l
				JOIN users h ON h.id = l.human_user_id
				WHERE l.bot_user_id = u.id AND h.is_bot = FALSE AND h.is_test = FALSE AND l.house_net_delta > 0
			), 0) AS wins_vs_humans,
			COALESCE((
				SELECT COUNT(*) FROM bot_house_ledger l
				JOIN users h ON h.id = l.human_user_id
				WHERE l.bot_user_id = u.id AND h.is_bot = FALSE AND h.is_test = FALSE AND l.house_net_delta < 0
			), 0) AS losses_vs_humans
		FROM users u
		LEFT JOIN bot_profiles bp ON bp.user_id = u.id
		WHERE u.is_bot = TRUE
		  AND (
			$1 = ''
			OR COALESCE(u.username, '') ILIKE $2 ESCAPE '\'
			OR COALESCE(u.display_name, '') ILIKE $2 ESCAPE '\'
			OR u.id::text = $1
		  )
		ORDER BY u.id ASC
		LIMIT $3 OFFSET $4
	`, query, likePattern, limit, offset)
	if err != nil {
		s.logger.Error("query_admin_bots_failed", "error", err)
		return BotListPage{}, fmt.Errorf("list admin bots: %w", err)
	}
	defer rows.Close()

	currentHour := time.Now().Hour()
	for rows.Next() {
		var (
			row     BotListRow
			inPoker bool
			inMatch bool
		)
		if err := rows.Scan(
			&row.UserID,
			&row.Username,
			&row.FirstName,
			&row.Elo,
			&row.PersonaTier,
			&row.PreferredGames,
			&row.ActiveHourStart,
			&row.ActiveHourEnd,
			&inPoker,
			&inMatch,
			&row.MatchesToday,
			&row.WinsVsHumans,
			&row.LossesVsHumans,
		); err != nil {
			s.logger.Error("scan_admin_bot_failed", "error", err)
			return BotListPage{}, fmt.Errorf("scan admin bot: %w", err)
		}
		if row.PreferredGames == nil {
			row.PreferredGames = make([]string, 0)
		}
		inActiveHours := isHourInWindow(currentHour, row.ActiveHourStart, row.ActiveHourEnd)
		switch {
		case !cfg.BotsEnabled:
			row.IsCurrentlyOnline = false
			row.CurrentActivity = "Oflayn"
		case inPoker:
			row.IsCurrentlyOnline = true
			row.CurrentActivity = "Pokerda"
		case inMatch:
			row.IsCurrentlyOnline = true
			row.CurrentActivity = "O'yinda"
		case inActiveHours:
			row.IsCurrentlyOnline = true
			row.CurrentActivity = "Lobbida"
		default:
			row.IsCurrentlyOnline = false
			row.CurrentActivity = "Oflayn"
		}
		out.Items = append(out.Items, row)
	}
	if err := rows.Err(); err != nil {
		s.logger.Error("iterate_admin_bots_failed", "error", err)
		return BotListPage{}, fmt.Errorf("iterate admin bots: %w", err)
	}
	return out, nil
}

func isHourInWindow(hour int, start int, end int) bool {
	if start <= end {
		return hour >= start && hour <= end
	}
	return hour >= start || hour <= end
}

func (s *Service) SyncBots(ctx context.Context) (BotSyncResponse, error) {
	if s == nil || s.botSyncer == nil {
		return BotSyncResponse{Synced: 0}, nil
	}
	count, err := s.botSyncer.SyncBots(ctx)
	if err != nil {
		s.logger.Error("sync_bots_failed", "error", err)
		return BotSyncResponse{}, fmt.Errorf("sync bots: %w", err)
	}
	return BotSyncResponse{Synced: count}, nil
}

func (s *Service) RecoverBots(ctx context.Context) (BotRecoveryResult, error) {
	if s == nil || s.botRuntime == nil {
		return BotRecoveryResult{}, nil
	}
	res, err := s.botRuntime.RecoverNow(ctx)
	if err != nil {
		s.logger.Error("recover_bots_failed", "error", err)
		return res, fmt.Errorf("recover bots: %w", err)
	}
	return res, nil
}
