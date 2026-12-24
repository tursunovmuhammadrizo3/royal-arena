package admin

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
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
	BotsEnabled               bool   `json:"bots_enabled"`
	BotsTargetOnline          int    `json:"bots_target_online"`
	BotsGivebackSharePct      string `json:"bots_giveback_share_pct"`
	BotsMaxSingleGivebackPct  string `json:"bots_max_single_giveback_share_pct"`
	BotsMaxGivebackPerUser24h int    `json:"bots_max_giveback_per_user_24h"`
	BotsBootstrapMaxStake     string `json:"bots_bootstrap_max_stake"`
	BotsMax1v1Stake           string `json:"bots_max_1v1_stake"`
	BotsMaxPokerBB            string `json:"bots_max_poker_bb"`
	BotsAmbientLiveMatches    int    `json:"bots_ambient_live_matches"`
}

type BotConfigUpdateInput struct {
	BotsEnabled               *bool            `json:"bots_enabled"`
	BotsTargetOnline          *int             `json:"bots_target_online"`
	BotsGivebackSharePct      *decimal.Decimal `json:"bots_giveback_share_pct"`
	BotsMaxSingleGivebackPct  *decimal.Decimal `json:"bots_max_single_giveback_share_pct"`
	BotsMaxGivebackPerUser24h *int             `json:"bots_max_giveback_per_user_24h"`
	BotsBootstrapMaxStake     *decimal.Decimal `json:"bots_bootstrap_max_stake"`
	BotsMax1v1Stake           *decimal.Decimal `json:"bots_max_1v1_stake"`
	BotsMaxPokerBB            *decimal.Decimal `json:"bots_max_poker_bb"`
	BotsAmbientLiveMatches    *int             `json:"bots_ambient_live_matches"`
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
	Config                  BotConfigPayload   `json:"config"`
	RecentLedger            []BotLedgerRow     `json:"recent_ledger"`
	SharkBlockedUsers       []SharkBlockedUser `json:"shark_blocked_users"`
}

type unblockSharkResponse struct {
	UserID    int64 `json:"user_id"`
	Unblocked bool  `json:"unblocked"`
}

func defaultBotConfigPayload() BotConfigPayload {
	return BotConfigPayload{
		BotsEnabled:               true,
		BotsTargetOnline:          18,
		BotsGivebackSharePct:      "80.00",
		BotsMaxSingleGivebackPct:  "25.00",
		BotsMaxGivebackPerUser24h: 2,
		BotsBootstrapMaxStake:     "0.250000000",
		BotsMax1v1Stake:           "5.000000000",
		BotsMaxPokerBB:            "0.200000000",
		BotsAmbientLiveMatches:    3,
	}
}

func (s *Service) loadBotConfig(ctx context.Context) (BotConfigPayload, error) {
	cfg := defaultBotConfigPayload()
	rows, err := s.pool.Query(ctx, `SELECT key, value FROM system_settings WHERE key LIKE 'bots_%'`)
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
		}
	}
	if err := rows.Err(); err != nil {
		return cfg, fmt.Errorf("iterate bot settings: %w", err)
	}
	return cfg, nil
}

func (s *Service) GetBotStats(ctx context.Context) (BotStatsResponse, error) {
	cfg, err := s.loadBotConfig(ctx)
	if err != nil {
		return BotStatsResponse{}, err
	}

	out := BotStatsResponse{
		BotsEnabled:           cfg.BotsEnabled,
		GivebackSharePct:      cfg.BotsGivebackSharePct,
		Config:                cfg,
		TotalBotWins:          "0.000000000",
		TotalBotLosses:        "0.000000000",
		LockedHouseProfit:     "0.000000000",
		AvailableGivebackPool: "0.000000000",
		ReservedGivebackPool:  "0.000000000",
		RecoveryDebt:          "0.000000000",
		RecentLedger:          make([]BotLedgerRow, 0),
		SharkBlockedUsers:     make([]SharkBlockedUser, 0),
	}

	var activeBotsCount int
	err = s.pool.QueryRow(ctx, `
		SELECT
			(SELECT COUNT(*) FROM users WHERE is_bot = TRUE),
			(SELECT COUNT(*) FROM poker_table_seats pts JOIN users u ON u.id = pts.user_id WHERE u.is_bot = TRUE),
			(SELECT COUNT(*) FROM matches m WHERE m.status = 'active' AND m.is_bot_only = FALSE
				AND EXISTS (SELECT 1 FROM match_participants mp JOIN users u ON u.id = mp.user_id WHERE mp.match_id = m.id AND u.is_bot = TRUE)),
			(SELECT COUNT(*) FROM matches WHERE status = 'active' AND is_bot_only = TRUE),
			(SELECT COUNT(DISTINCT u.id) FROM users u WHERE u.is_bot = TRUE AND (
				EXISTS (SELECT 1 FROM poker_table_seats pts WHERE pts.user_id = u.id)
				OR EXISTS (SELECT 1 FROM match_participants mp JOIN matches m ON m.id = mp.match_id WHERE mp.user_id = u.id AND m.status = 'active')
			))
	`).Scan(
		&out.TotalBots,
		&out.ActiveBotPokerSeats,
		&out.ActiveBotVsHumanMatches,
		&out.ActiveAmbientMatches,
		&activeBotsCount,
	)
	if err != nil {
		return BotStatsResponse{}, fmt.Errorf("query bot runtime counts: %w", err)
	}
	if cfg.BotsEnabled {
		out.CurrentlyOnlineBots = activeBotsCount
	}

	var winsStr, lossesStr, lockedStr, availStr, reservedStr, debtStr string
	err = s.pool.QueryRow(ctx, `
		SELECT total_bot_wins::text, total_bot_losses::text, locked_house_profit::text,
		       available_giveback_pool::text, reserved_giveback_pool::text, recovery_debt::text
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
	}

	ledgerRows, err := s.pool.Query(ctx, `
		SELECT l.id, l.game_code, l.reference_type, l.reference_id,
		       l.human_user_id, COALESCE(NULLIF(h.username, ''), NULLIF(h.display_name, ''), '#' || l.human_user_id::text),
		       l.bot_user_id, COALESCE(NULLIF(b.username, ''), NULLIF(b.display_name, ''), '#' || l.bot_user_id::text),
		       l.human_bet::text, l.human_payout::text, l.house_net_delta::text,
		       l.locked_profit_delta::text, l.giveback_pool_delta::text,
		       l.skill_mode_used, l.was_reserved_giveback, l.created_at
		FROM bot_house_ledger l
		JOIN users h ON h.id = l.human_user_id
		JOIN users b ON b.id = l.bot_user_id
		ORDER BY l.created_at DESC, l.id DESC
		LIMIT 50
	`)
	if err != nil {
		return BotStatsResponse{}, fmt.Errorf("query bot ledger: %w", err)
	}
	defer ledgerRows.Close()

	for ledgerRows.Next() {
		var row BotLedgerRow
		if err := ledgerRows.Scan(
			&row.ID, &row.GameCode, &row.ReferenceType, &row.ReferenceID,
			&row.HumanUserID, &row.HumanUsername,
			&row.BotUserID, &row.BotUsername,
			&row.HumanBet, &row.HumanPayout, &row.HouseNetDelta,
			&row.LockedProfitDelta, &row.GivebackPoolDelta,
			&row.SkillModeUsed, &row.WasReservedGiveback, &row.CreatedAt,
		); err != nil {
			return BotStatsResponse{}, fmt.Errorf("scan bot ledger: %w", err)
		}
		out.RecentLedger = append(out.RecentLedger, row)
	}
	if err := ledgerRows.Err(); err != nil {
		return BotStatsResponse{}, fmt.Errorf("iterate bot ledger: %w", err)
	}

	sharkRows, err := s.pool.Query(ctx, `
		SELECT hp.user_id, COALESCE(NULLIF(u.username, ''), NULLIF(u.display_name, ''), '#' || hp.user_id::text),
		       hp.matches_vs_bots, hp.wins_vs_bots, hp.consecutive_wins_vs_apex,
		       hp.net_profit_vs_bots::text, hp.shark_blocked_until
		FROM human_bot_profile hp
		JOIN users u ON u.id = hp.user_id
		WHERE hp.shark_blocked_until IS NOT NULL AND hp.shark_blocked_until > NOW()
		ORDER BY hp.shark_blocked_until DESC
	`)
	if err != nil {
		return BotStatsResponse{}, fmt.Errorf("query shark blocked users: %w", err)
	}
	defer sharkRows.Close()

	for sharkRows.Next() {
		var row SharkBlockedUser
		if err := sharkRows.Scan(
			&row.UserID, &row.Username, &row.MatchesVsBots, &row.WinsVsBots,
			&row.ConsecutiveWinsApex, &row.NetProfitVsBots, &row.SharkBlockedUntil,
		); err != nil {
			return BotStatsResponse{}, fmt.Errorf("scan shark blocked user: %w", err)
		}
		out.SharkBlockedUsers = append(out.SharkBlockedUsers, row)
	}
	if err := sharkRows.Err(); err != nil {
		return BotStatsResponse{}, fmt.Errorf("iterate shark blocked users: %w", err)
	}

	return out, nil
}

func (s *Service) UpdateBotConfig(ctx context.Context, input BotConfigUpdateInput) (BotConfigPayload, error) {
	updates := make(map[string]string, 9)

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
