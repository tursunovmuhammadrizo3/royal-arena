package bots

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/db"
)

type SkillMode string

const (
	SkillApex     SkillMode = "apex"
	SkillStrong   SkillMode = "strong"
	SkillGiveback SkillMode = "giveback"

	givebackCooldown   = 45 * time.Minute
	sharkBlockDuration = 24 * time.Hour
	moneyScale         = 9
)

var (
	decimalHundred = decimal.NewFromInt(100)
	microPokerBB   = decimal.RequireFromString("0.050000000")
)

type BotSettings struct {
	Enabled                   bool
	TargetOnline              int
	MinOnlineNight            int
	MaxOnlinePeak             int
	GivebackSharePct          decimal.Decimal
	MaxSingleGivebackSharePct decimal.Decimal
	MaxGivebackPerUser24h     int
	BootstrapMaxStake         decimal.Decimal
	Max1v1Stake               decimal.Decimal
	MaxPokerBB                decimal.Decimal
	AmbientLiveMatches        int
	MinStakeTON               decimal.Decimal
	HumanMatchmakingWaitMin   int
	HumanMatchmakingWaitMax   int
	SharkMaxApexWins          int
	SharkMaxNetProfit         decimal.Decimal
}

type PoolState struct {
	TotalBotWins          decimal.Decimal
	TotalBotLosses        decimal.Decimal
	LockedHouseProfit     decimal.Decimal
	AvailableGivebackPool decimal.Decimal
	ReservedGivebackPool  decimal.Decimal
	RecoveryDebt          decimal.Decimal
}

type HumanProfile struct {
	UserID                 int64
	MatchesVsBots          int
	WinsVsBots             int
	ConsecutiveWinsVsApex  int
	ConsecutiveLossesVsBot int
	NetProfitVsBots        decimal.Decimal
	GivebackReceived24h    decimal.Decimal
	GivebackCount24h       int
	LastGivebackAt         *time.Time
	SharkBlockedUntil      *time.Time
}

type SettlementInput struct {
	GameCode       string
	ReferenceType  string
	ReferenceID    int64
	HumanUserID    int64
	BotUserID      int64
	HumanBet       decimal.Decimal
	HumanPayout    decimal.Decimal
	SkillModeUsed  SkillMode
	ReservedAmount decimal.Decimal
}

type Governor struct {
	pool   *pgxpool.Pool
	rollFn func(max int64) (int64, error)
}

func NewGovernor(pool *pgxpool.Pool) *Governor {
	return &Governor{
		pool:   pool,
		rollFn: cryptoRoll,
	}
}

func defaultBotSettings() BotSettings {
	return BotSettings{
		Enabled:                   true,
		TargetOnline:              18,
		MinOnlineNight:            12,
		MaxOnlinePeak:             46,
		GivebackSharePct:          decimal.RequireFromString("80.0"),
		MaxSingleGivebackSharePct: decimal.RequireFromString("25.0"),
		MaxGivebackPerUser24h:     2,
		BootstrapMaxStake:         decimal.RequireFromString("0.25"),
		Max1v1Stake:               decimal.RequireFromString("5.0"),
		MaxPokerBB:                decimal.RequireFromString("0.20"),
		AmbientLiveMatches:        3,
		MinStakeTON:               db.HardMinStakeTON,
		HumanMatchmakingWaitMin:   8,
		HumanMatchmakingWaitMax:   18,
		SharkMaxApexWins:          2,
		SharkMaxNetProfit:         decimal.RequireFromString("1.0"),
	}
}

func (g *Governor) GetSettings(ctx context.Context) (BotSettings, error) {
	settings := defaultBotSettings()
	if g.pool == nil {
		return settings, nil
	}

	rows, err := g.pool.Query(ctx, `
		SELECT key, value FROM system_settings
		WHERE key LIKE 'bots_%' OR key IN ('min_stake_ton', 'human_matchmaking_wait_min_sec', 'human_matchmaking_wait_max_sec')
	`)
	if err != nil {
		return settings, fmt.Errorf("query bot settings: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var key, val string
		if err := rows.Scan(&key, &val); err != nil {
			return settings, fmt.Errorf("scan bot setting: %w", err)
		}
		trimmed := strings.TrimSpace(val)
		switch key {
		case "bots_enabled":
			settings.Enabled = strings.EqualFold(trimmed, "true")
		case "bots_target_online":
			if v, err := strconv.Atoi(trimmed); err == nil && v >= 0 {
				settings.TargetOnline = v
			}
		case "bots_min_online_night":
			if v, err := strconv.Atoi(trimmed); err == nil && v >= 1 && v <= 100 {
				settings.MinOnlineNight = v
			}
		case "bots_max_online_peak":
			if v, err := strconv.Atoi(trimmed); err == nil && v >= 1 && v <= 100 {
				settings.MaxOnlinePeak = v
			}
		case "bots_giveback_share_pct":
			if d, err := decimal.NewFromString(trimmed); err == nil && !d.IsNegative() && d.LessThanOrEqual(decimalHundred) {
				settings.GivebackSharePct = d
			}
		case "bots_max_single_giveback_share_pct":
			if d, err := decimal.NewFromString(trimmed); err == nil && d.GreaterThan(decimal.Zero) && d.LessThanOrEqual(decimalHundred) {
				settings.MaxSingleGivebackSharePct = d
			}
		case "bots_max_giveback_per_user_24h":
			if v, err := strconv.Atoi(trimmed); err == nil && v >= 0 {
				settings.MaxGivebackPerUser24h = v
			}
		case "bots_bootstrap_max_stake":
			if d, err := decimal.NewFromString(trimmed); err == nil && !d.IsNegative() {
				settings.BootstrapMaxStake = d
			}
		case "bots_max_1v1_stake":
			if d, err := decimal.NewFromString(trimmed); err == nil && !d.IsNegative() {
				settings.Max1v1Stake = d
			}
		case "bots_max_poker_bb":
			if d, err := decimal.NewFromString(trimmed); err == nil && !d.IsNegative() {
				settings.MaxPokerBB = d
			}
		case "bots_ambient_live_matches":
			if v, err := strconv.Atoi(trimmed); err == nil && v >= 0 {
				settings.AmbientLiveMatches = v
			}
		case "min_stake_ton":
			if d, err := decimal.NewFromString(trimmed); err == nil && d.GreaterThanOrEqual(db.HardMinStakeTON) {
				settings.MinStakeTON = d
			}
		case "human_matchmaking_wait_min_sec":
			if v, err := strconv.Atoi(trimmed); err == nil && v >= 0 && v <= 300 {
				settings.HumanMatchmakingWaitMin = v
			}
		case "human_matchmaking_wait_max_sec":
			if v, err := strconv.Atoi(trimmed); err == nil && v >= 0 && v <= 300 {
				settings.HumanMatchmakingWaitMax = v
			}
		case "bots_shark_max_apex_wins":
			if v, err := strconv.Atoi(trimmed); err == nil && v >= 1 && v <= 100 {
				settings.SharkMaxApexWins = v
			}
		case "bots_shark_max_net_profit":
			if d, err := decimal.NewFromString(trimmed); err == nil && d.GreaterThan(decimal.Zero) {
				settings.SharkMaxNetProfit = d
			}
		}
	}
	if err := rows.Err(); err != nil {
		return settings, fmt.Errorf("iterate bot settings: %w", err)
	}
	if settings.MinOnlineNight > settings.MaxOnlinePeak {
		settings.MinOnlineNight, settings.MaxOnlinePeak = settings.MaxOnlinePeak, settings.MinOnlineNight
	}
	if settings.HumanMatchmakingWaitMin > settings.HumanMatchmakingWaitMax {
		settings.HumanMatchmakingWaitMin, settings.HumanMatchmakingWaitMax = settings.HumanMatchmakingWaitMax, settings.HumanMatchmakingWaitMin
	}
	return settings, nil
}

func (g *Governor) GetPoolState(ctx context.Context) (PoolState, error) {
	if g.pool == nil {
		return PoolState{}, nil
	}
	var (
		totalWinsStr    string
		totalLossesStr  string
		lockedProfitStr string
		availStr        string
		reservedStr     string
		debtStr         string
	)
	err := g.pool.QueryRow(ctx, `
		SELECT total_bot_wins::text, total_bot_losses::text, locked_house_profit::text,
		       available_giveback_pool::text, reserved_giveback_pool::text, recovery_debt::text
		FROM bot_pool_state WHERE id = 1
	`).Scan(&totalWinsStr, &totalLossesStr, &lockedProfitStr, &availStr, &reservedStr, &debtStr)
	if err != nil {
		return PoolState{}, fmt.Errorf("query bot_pool_state: %w", err)
	}
	return parsePoolState(totalWinsStr, totalLossesStr, lockedProfitStr, availStr, reservedStr, debtStr)
}

func (g *Governor) IsUserSharkBlocked(ctx context.Context, humanUserID int64) (bool, error) {
	if g.pool == nil || humanUserID <= 0 {
		return false, nil
	}
	var blockedUntil *time.Time
	err := g.pool.QueryRow(ctx, `
		SELECT shark_blocked_until FROM human_bot_profile WHERE user_id = $1
	`, humanUserID).Scan(&blockedUntil)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("query shark block: %w", err)
	}
	return blockedUntil != nil && blockedUntil.After(time.Now().UTC()), nil
}

func (g *Governor) CanBotJoin1v1(ctx context.Context, humanUserID int64, stake decimal.Decimal) (bool, error) {
	settings, err := g.GetSettings(ctx)
	if err != nil {
		return false, err
	}
	minAllowed := settings.MinStakeTON
	if minAllowed.LessThan(db.HardMinStakeTON) {
		minAllowed = db.HardMinStakeTON
	}
	if !settings.Enabled || stake.LessThan(minAllowed) || stake.GreaterThan(settings.Max1v1Stake) {
		return false, nil
	}
	blocked, err := g.IsUserSharkBlocked(ctx, humanUserID)
	if err != nil || blocked {
		return false, err
	}
	poolState, err := g.GetPoolState(ctx)
	if err != nil {
		return false, err
	}
	if poolState.RecoveryDebt.GreaterThan(decimal.Zero) || poolState.AvailableGivebackPool.LessThan(stake) {
		return stake.LessThanOrEqual(settings.BootstrapMaxStake), nil
	}
	return true, nil
}

func (g *Governor) CanBotJoinPoker(ctx context.Context, bigBlind decimal.Decimal) (bool, error) {
	settings, err := g.GetSettings(ctx)
	if err != nil {
		return false, err
	}
	if !settings.Enabled || bigBlind.LessThanOrEqual(decimal.Zero) || bigBlind.GreaterThan(settings.MaxPokerBB) {
		return false, nil
	}
	poolState, err := g.GetPoolState(ctx)
	if err != nil {
		return false, err
	}
	requiredPool := bigBlind.Mul(decimal.NewFromInt(20))
	if poolState.RecoveryDebt.GreaterThan(decimal.Zero) || poolState.AvailableGivebackPool.LessThan(requiredPool) {
		return bigBlind.LessThanOrEqual(microPokerBB), nil
	}
	return true, nil
}

func (g *Governor) DecideSkillModeAndReserve(ctx context.Context, gameCode string, humanUserID int64, potentialLossExposure decimal.Decimal) (SkillMode, decimal.Decimal, error) {
	if g.pool == nil || humanUserID <= 0 || potentialLossExposure.LessThanOrEqual(decimal.Zero) {
		return SkillApex, decimal.Zero, nil
	}

	settings, err := g.GetSettings(ctx)
	if err != nil {
		return SkillApex, decimal.Zero, err
	}
	if !settings.Enabled {
		return SkillApex, decimal.Zero, nil
	}

	tx, err := g.pool.Begin(ctx)
	if err != nil {
		return SkillApex, decimal.Zero, fmt.Errorf("begin decide skill tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var (
		userIsBot  bool
		userIsTest bool
	)
	if err := tx.QueryRow(ctx, `SELECT is_bot, is_test FROM users WHERE id = $1`, humanUserID).Scan(&userIsBot, &userIsTest); err != nil {
		return SkillApex, decimal.Zero, nil
	}
	if userIsBot || userIsTest {
		return SkillApex, decimal.Zero, nil
	}

	poolState, err := lockPoolStateTx(ctx, tx)
	if err != nil {
		return SkillApex, decimal.Zero, err
	}
	hp, err := lockOrInitHumanProfileTx(ctx, tx, humanUserID)
	if err != nil {
		return SkillApex, decimal.Zero, err
	}

	now := time.Now().UTC()
	if hp.LastGivebackAt != nil && now.Sub(*hp.LastGivebackAt) >= 24*time.Hour {
		hp.GivebackCount24h = 0
		hp.GivebackReceived24h = decimal.Zero
	}

	if !isGivebackEligible(poolState, hp, settings, potentialLossExposure, now) {
		if err := tx.Commit(ctx); err != nil {
			return SkillApex, decimal.Zero, err
		}
		return SkillApex, decimal.Zero, nil
	}

	chancePermille := int64(250)
	if hp.ConsecutiveLossesVsBot >= 2 {
		chancePermille += 250
	}
	if poolState.AvailableGivebackPool.GreaterThanOrEqual(potentialLossExposure.Mul(decimal.NewFromInt(6))) {
		chancePermille += 150
	}
	if chancePermille > 750 {
		chancePermille = 750
	}

	roll, err := g.rollFn(1000)
	if err != nil || roll >= chancePermille {
		if err := tx.Commit(ctx); err != nil {
			return SkillApex, decimal.Zero, err
		}
		return SkillApex, decimal.Zero, nil
	}

	poolState.AvailableGivebackPool = poolState.AvailableGivebackPool.Sub(potentialLossExposure)
	poolState.ReservedGivebackPool = poolState.ReservedGivebackPool.Add(potentialLossExposure)

	if err := updatePoolStateTx(ctx, tx, poolState); err != nil {
		return SkillApex, decimal.Zero, err
	}

	if err := tx.Commit(ctx); err != nil {
		return SkillApex, decimal.Zero, fmt.Errorf("commit skill reservation: %w", err)
	}

	return SkillGiveback, potentialLossExposure, nil
}

func (g *Governor) SettleBotVsHuman(ctx context.Context, input SettlementInput) error {
	if g.pool == nil {
		return nil
	}
	tx, err := g.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin bot settlement tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if err := g.SettleBotVsHumanTx(ctx, tx, input); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (g *Governor) SettleBotVsHumanTx(ctx context.Context, tx pgx.Tx, input SettlementInput) error {
	if input.HumanUserID <= 0 || input.BotUserID <= 0 {
		return nil
	}
	var (
		humanIsBot  bool
		humanIsTest bool
	)
	if err := tx.QueryRow(ctx, `SELECT is_bot, is_test FROM users WHERE id = $1`, input.HumanUserID).Scan(&humanIsBot, &humanIsTest); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("check human flags for bot settlement: %w", err)
	}
	if humanIsBot || humanIsTest {
		return nil
	}

	settings, err := g.GetSettings(ctx)
	if err != nil {
		return err
	}

	poolState, err := lockPoolStateTx(ctx, tx)
	if err != nil {
		return err
	}
	hp, err := lockOrInitHumanProfileTx(ctx, tx, input.HumanUserID)
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	if hp.LastGivebackAt != nil && now.Sub(*hp.LastGivebackAt) >= 24*time.Hour {
		hp.GivebackCount24h = 0
		hp.GivebackReceived24h = decimal.Zero
	}

	houseNetDelta := input.HumanBet.Sub(input.HumanPayout)
	lockedProfitDelta := decimal.Zero
	givebackPoolDelta := decimal.Zero
	reserved := input.ReservedAmount
	if reserved.IsNegative() {
		reserved = decimal.Zero
	}

	if houseNetDelta.GreaterThan(decimal.Zero) {
		winAmount := houseNetDelta
		poolState.TotalBotWins = poolState.TotalBotWins.Add(winAmount)

		if reserved.GreaterThan(decimal.Zero) {
			release := decimalMin(reserved, poolState.ReservedGivebackPool)
			poolState.ReservedGivebackPool = poolState.ReservedGivebackPool.Sub(release)
			poolState.AvailableGivebackPool = poolState.AvailableGivebackPool.Add(release)
		}

		rem := winAmount
		if poolState.RecoveryDebt.GreaterThan(decimal.Zero) {
			debtPaid := decimalMin(rem, poolState.RecoveryDebt)
			poolState.RecoveryDebt = poolState.RecoveryDebt.Sub(debtPaid)
			rem = rem.Sub(debtPaid)
		}

		if rem.GreaterThan(decimal.Zero) {
			givebackAdd := rem.Mul(settings.GivebackSharePct).Div(decimalHundred).Round(moneyScale)
			lockedAdd := rem.Sub(givebackAdd)
			poolState.AvailableGivebackPool = poolState.AvailableGivebackPool.Add(givebackAdd)
			poolState.LockedHouseProfit = poolState.LockedHouseProfit.Add(lockedAdd)
			lockedProfitDelta = lockedAdd
			givebackPoolDelta = givebackAdd
		}
	} else if houseNetDelta.LessThan(decimal.Zero) {
		lossAmount := houseNetDelta.Abs()
		poolState.TotalBotLosses = poolState.TotalBotLosses.Add(lossAmount)

		usableReserve := decimalMin(reserved, poolState.ReservedGivebackPool)
		usedFromReserve := decimalMin(lossAmount, usableReserve)
		poolState.ReservedGivebackPool = poolState.ReservedGivebackPool.Sub(usedFromReserve)

		unusedReserve := usableReserve.Sub(usedFromReserve)
		if unusedReserve.GreaterThan(decimal.Zero) {
			poolState.ReservedGivebackPool = poolState.ReservedGivebackPool.Sub(unusedReserve)
			poolState.AvailableGivebackPool = poolState.AvailableGivebackPool.Add(unusedReserve)
		}

		shortfall := lossAmount.Sub(usedFromReserve)
		if shortfall.GreaterThan(decimal.Zero) {
			usedFromAvail := decimalMin(shortfall, poolState.AvailableGivebackPool)
			poolState.AvailableGivebackPool = poolState.AvailableGivebackPool.Sub(usedFromAvail)
			givebackPoolDelta = usedFromAvail.Neg()

			remainingDebt := shortfall.Sub(usedFromAvail)
			if remainingDebt.GreaterThan(decimal.Zero) {
				poolState.RecoveryDebt = poolState.RecoveryDebt.Add(remainingDebt)
			}
		}
	} else if reserved.GreaterThan(decimal.Zero) {
		release := decimalMin(reserved, poolState.ReservedGivebackPool)
		poolState.ReservedGivebackPool = poolState.ReservedGivebackPool.Sub(release)
		poolState.AvailableGivebackPool = poolState.AvailableGivebackPool.Add(release)
	}

	if err := updatePoolStateTx(ctx, tx, poolState); err != nil {
		return err
	}

	humanDelta := input.HumanPayout.Sub(input.HumanBet)
	hp.MatchesVsBots++
	hp.NetProfitVsBots = hp.NetProfitVsBots.Add(humanDelta)

	if humanDelta.GreaterThan(decimal.Zero) {
		hp.WinsVsBots++
		hp.ConsecutiveLossesVsBot = 0
		if input.SkillModeUsed == SkillGiveback {
			hp.ConsecutiveWinsVsApex = 0
			hp.GivebackReceived24h = hp.GivebackReceived24h.Add(humanDelta)
			hp.GivebackCount24h++
			t := now
			hp.LastGivebackAt = &t
		} else {
			hp.ConsecutiveWinsVsApex++
		}
	} else if humanDelta.LessThan(decimal.Zero) {
		hp.ConsecutiveWinsVsApex = 0
		hp.ConsecutiveLossesVsBot++
	}

	if shouldSharkBlock(hp, input.SkillModeUsed, settings) {
		blockedUntil := now.Add(sharkBlockDuration)
		hp.SharkBlockedUntil = &blockedUntil
	}

	if err := updateHumanProfileTx(ctx, tx, hp); err != nil {
		return err
	}

	skillStr := string(input.SkillModeUsed)
	if skillStr == "" {
		skillStr = string(SkillApex)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO bot_house_ledger (
			game_code, reference_type, reference_id, human_user_id, bot_user_id,
			human_bet, human_payout, house_net_delta, locked_profit_delta, giveback_pool_delta,
			skill_mode_used, was_reserved_giveback
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
	`, input.GameCode, input.ReferenceType, input.ReferenceID, input.HumanUserID, input.BotUserID,
		input.HumanBet.StringFixed(moneyScale), input.HumanPayout.StringFixed(moneyScale),
		houseNetDelta.StringFixed(moneyScale), lockedProfitDelta.StringFixed(moneyScale),
		givebackPoolDelta.StringFixed(moneyScale), skillStr, reserved.GreaterThan(decimal.Zero)); err != nil {
		return fmt.Errorf("insert bot_house_ledger: %w", err)
	}

	return nil
}

func shouldSharkBlock(hp HumanProfile, skillMode SkillMode, settings BotSettings) bool {
	maxApexWins := settings.SharkMaxApexWins
	if maxApexWins <= 0 {
		maxApexWins = 2
	}
	if hp.ConsecutiveWinsVsApex >= maxApexWins {
		return true
	}
	maxNetProfit := settings.SharkMaxNetProfit
	if maxNetProfit.LessThanOrEqual(decimal.Zero) {
		maxNetProfit = decimal.RequireFromString("1.0")
	}
	return skillMode != SkillGiveback && hp.NetProfitVsBots.GreaterThanOrEqual(maxNetProfit)
}

func isGivebackEligible(pool PoolState, hp HumanProfile, settings BotSettings, exposure decimal.Decimal, now time.Time) bool {
	if !pool.RecoveryDebt.IsZero() {
		return false
	}
	if pool.AvailableGivebackPool.LessThan(exposure) {
		return false
	}
	maxSingle := pool.AvailableGivebackPool.Mul(settings.MaxSingleGivebackSharePct).Div(decimalHundred).Round(moneyScale)
	if exposure.GreaterThan(maxSingle) {
		return false
	}
	if hp.SharkBlockedUntil != nil && hp.SharkBlockedUntil.After(now) {
		return false
	}
	if hp.GivebackCount24h >= settings.MaxGivebackPerUser24h {
		return false
	}
	if hp.LastGivebackAt != nil && now.Sub(*hp.LastGivebackAt) < givebackCooldown {
		return false
	}
	if hp.ConsecutiveLossesVsBot < 2 {
		return false
	}
	if !hp.NetProfitVsBots.IsNegative() {
		return false
	}
	return true
}

func (g *Governor) ReleaseReservation(ctx context.Context, amount decimal.Decimal) error {
	if g.pool == nil || !amount.GreaterThan(decimal.Zero) {
		return nil
	}
	tx, err := g.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin release reservation tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	poolState, err := lockPoolStateTx(ctx, tx)
	if err != nil {
		return err
	}
	release := decimalMin(amount, poolState.ReservedGivebackPool)
	if release.IsZero() {
		return tx.Commit(ctx)
	}
	poolState.ReservedGivebackPool = poolState.ReservedGivebackPool.Sub(release)
	poolState.AvailableGivebackPool = poolState.AvailableGivebackPool.Add(release)
	if err := updatePoolStateTx(ctx, tx, poolState); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func lockPoolStateTx(ctx context.Context, tx pgx.Tx) (PoolState, error) {
	if _, err := tx.Exec(ctx, `INSERT INTO bot_pool_state (id) VALUES (1) ON CONFLICT (id) DO NOTHING`); err != nil {
		return PoolState{}, fmt.Errorf("ensure bot_pool_state: %w", err)
	}
	var (
		totalWinsStr    string
		totalLossesStr  string
		lockedProfitStr string
		availStr        string
		reservedStr     string
		debtStr         string
	)
	err := tx.QueryRow(ctx, `
		SELECT total_bot_wins::text, total_bot_losses::text, locked_house_profit::text,
		       available_giveback_pool::text, reserved_giveback_pool::text, recovery_debt::text
		FROM bot_pool_state
		WHERE id = 1
		FOR UPDATE
	`).Scan(&totalWinsStr, &totalLossesStr, &lockedProfitStr, &availStr, &reservedStr, &debtStr)
	if err != nil {
		return PoolState{}, fmt.Errorf("lock bot_pool_state: %w", err)
	}
	return parsePoolState(totalWinsStr, totalLossesStr, lockedProfitStr, availStr, reservedStr, debtStr)
}

func updatePoolStateTx(ctx context.Context, tx pgx.Tx, p PoolState) error {
	if _, err := tx.Exec(ctx, `
		UPDATE bot_pool_state
		SET total_bot_wins = $1,
		    total_bot_losses = $2,
		    locked_house_profit = $3,
		    available_giveback_pool = $4,
		    reserved_giveback_pool = $5,
		    recovery_debt = $6,
		    updated_at = NOW()
		WHERE id = 1
	`, p.TotalBotWins.StringFixed(moneyScale), p.TotalBotLosses.StringFixed(moneyScale),
		p.LockedHouseProfit.StringFixed(moneyScale), p.AvailableGivebackPool.StringFixed(moneyScale),
		p.ReservedGivebackPool.StringFixed(moneyScale), p.RecoveryDebt.StringFixed(moneyScale)); err != nil {
		return fmt.Errorf("update bot_pool_state: %w", err)
	}
	return nil
}

func lockOrInitHumanProfileTx(ctx context.Context, tx pgx.Tx, userID int64) (HumanProfile, error) {
	if _, err := tx.Exec(ctx, `
		INSERT INTO human_bot_profile (user_id) VALUES ($1) ON CONFLICT (user_id) DO NOTHING
	`, userID); err != nil {
		return HumanProfile{}, fmt.Errorf("ensure human_bot_profile: %w", err)
	}
	var (
		hp             HumanProfile
		netProfitStr   string
		giveback24hStr string
	)
	err := tx.QueryRow(ctx, `
		SELECT user_id, matches_vs_bots, wins_vs_bots, consecutive_wins_vs_apex,
		       consecutive_losses_vs_bots, net_profit_vs_bots::text,
		       giveback_received_24h::text, giveback_count_24h,
		       last_giveback_at, shark_blocked_until
		FROM human_bot_profile
		WHERE user_id = $1
		FOR UPDATE
	`, userID).Scan(
		&hp.UserID, &hp.MatchesVsBots, &hp.WinsVsBots, &hp.ConsecutiveWinsVsApex,
		&hp.ConsecutiveLossesVsBot, &netProfitStr, &giveback24hStr,
		&hp.GivebackCount24h, &hp.LastGivebackAt, &hp.SharkBlockedUntil,
	)
	if err != nil {
		return HumanProfile{}, fmt.Errorf("lock human_bot_profile: %w", err)
	}
	var parseErr error
	if hp.NetProfitVsBots, parseErr = decimal.NewFromString(netProfitStr); parseErr != nil {
		return HumanProfile{}, parseErr
	}
	if hp.GivebackReceived24h, parseErr = decimal.NewFromString(giveback24hStr); parseErr != nil {
		return HumanProfile{}, parseErr
	}
	return hp, nil
}

func updateHumanProfileTx(ctx context.Context, tx pgx.Tx, hp HumanProfile) error {
	if _, err := tx.Exec(ctx, `
		UPDATE human_bot_profile
		SET matches_vs_bots = $2,
		    wins_vs_bots = $3,
		    consecutive_wins_vs_apex = $4,
		    consecutive_losses_vs_bots = $5,
		    net_profit_vs_bots = $6,
		    giveback_received_24h = $7,
		    giveback_count_24h = $8,
		    last_giveback_at = $9,
		    shark_blocked_until = $10,
		    updated_at = NOW()
		WHERE user_id = $1
	`, hp.UserID, hp.MatchesVsBots, hp.WinsVsBots, hp.ConsecutiveWinsVsApex,
		hp.ConsecutiveLossesVsBot, hp.NetProfitVsBots.StringFixed(moneyScale),
		hp.GivebackReceived24h.StringFixed(moneyScale), hp.GivebackCount24h,
		hp.LastGivebackAt, hp.SharkBlockedUntil); err != nil {
		return fmt.Errorf("update human_bot_profile: %w", err)
	}
	return nil
}

func parsePoolState(wins, losses, locked, avail, reserved, debt string) (PoolState, error) {
	var p PoolState
	var err error
	if p.TotalBotWins, err = decimal.NewFromString(wins); err != nil {
		return PoolState{}, err
	}
	if p.TotalBotLosses, err = decimal.NewFromString(losses); err != nil {
		return PoolState{}, err
	}
	if p.LockedHouseProfit, err = decimal.NewFromString(locked); err != nil {
		return PoolState{}, err
	}
	if p.AvailableGivebackPool, err = decimal.NewFromString(avail); err != nil {
		return PoolState{}, err
	}
	if p.ReservedGivebackPool, err = decimal.NewFromString(reserved); err != nil {
		return PoolState{}, err
	}
	if p.RecoveryDebt, err = decimal.NewFromString(debt); err != nil {
		return PoolState{}, err
	}
	return p, nil
}

func (g *Governor) ReleaseOrphanedReserve(ctx context.Context, keepReserved decimal.Decimal) (decimal.Decimal, error) {
	if g.pool == nil {
		return decimal.Zero, nil
	}
	if keepReserved.IsNegative() {
		keepReserved = decimal.Zero
	}

	tx, err := g.pool.Begin(ctx)
	if err != nil {
		return decimal.Zero, fmt.Errorf("begin release orphaned reserve tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	poolState, err := lockPoolStateTx(ctx, tx)
	if err != nil {
		return decimal.Zero, err
	}
	if poolState.ReservedGivebackPool.LessThanOrEqual(keepReserved) {
		if err := tx.Commit(ctx); err != nil {
			return decimal.Zero, err
		}
		return decimal.Zero, nil
	}

	release := poolState.ReservedGivebackPool.Sub(keepReserved)
	poolState.ReservedGivebackPool = keepReserved
	poolState.AvailableGivebackPool = poolState.AvailableGivebackPool.Add(release)
	if err := updatePoolStateTx(ctx, tx, poolState); err != nil {
		return decimal.Zero, err
	}
	if err := tx.Commit(ctx); err != nil {
		return decimal.Zero, fmt.Errorf("commit release orphaned reserve tx: %w", err)
	}
	return release, nil
}

func decimalMin(a decimal.Decimal, b decimal.Decimal) decimal.Decimal {
	if a.LessThan(b) {
		return a
	}
	return b
}

func cryptoRoll(max int64) (int64, error) {
	if max <= 0 {
		return 0, nil
	}
	n, err := rand.Int(rand.Reader, big.NewInt(max))
	if err != nil {
		return 0, err
	}
	return n.Int64(), nil
}
