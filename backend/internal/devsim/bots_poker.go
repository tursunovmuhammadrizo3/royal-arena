package devsim

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/games/poker"
	"pvp-platform/backend/internal/wallet"
)

const (
	defaultPokerMinDelay   = 1000 * time.Millisecond
	defaultPokerMaxDelay   = 2000 * time.Millisecond
	defaultPokerRebuyDelay = 300 * time.Millisecond
)

var (
	decTwo   = decimal.NewFromInt(2)
	decThree = decimal.NewFromInt(3)
	decFour  = decimal.NewFromInt(4)
)

type PokerBotConfig struct {
	MinActionDelay time.Duration
	MaxActionDelay time.Duration
	RebuyDelay     time.Duration
}

type PokerBotSimulator struct {
	scheduler     *botScheduler
	pool          *pgxpool.Pool
	walletService *wallet.Service
	pokerManager  *poker.Manager
	cfg           PokerBotConfig
	logger        *slog.Logger
}

func NewPokerBotSimulator(
	parentCtx context.Context,
	pool *pgxpool.Pool,
	walletService *wallet.Service,
	pokerManager *poker.Manager,
	cfg PokerBotConfig,
	logger *slog.Logger,
) *PokerBotSimulator {
	if cfg.MinActionDelay <= 0 {
		cfg.MinActionDelay = defaultPokerMinDelay
	}
	if cfg.MaxActionDelay < cfg.MinActionDelay {
		cfg.MaxActionDelay = defaultPokerMaxDelay
		if cfg.MaxActionDelay < cfg.MinActionDelay {
			cfg.MaxActionDelay = cfg.MinActionDelay
		}
	}
	if cfg.RebuyDelay <= 0 {
		cfg.RebuyDelay = defaultPokerRebuyDelay
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &PokerBotSimulator{
		scheduler:     newBotScheduler(parentCtx),
		pool:          pool,
		walletService: walletService,
		pokerManager:  pokerManager,
		cfg:           cfg,
		logger:        logger,
	}
}

func (s *PokerBotSimulator) Stop() {
	s.scheduler.Stop()
}

func (s *PokerBotSimulator) OnPokerTurn(tableID int64, seatUserID int64, state poker.TableView) {
	if s.pokerManager == nil || tableID <= 0 || seatUserID <= 0 {
		return
	}
	if state.HeroSeatIndex < 0 || state.HeroSeatIndex >= len(state.Seats) {
		return
	}
	hero := state.Seats[state.HeroSeatIndex]
	if !hero.IsBot || hero.UserID != seatUserID {
		return
	}
	if s.pool != nil && !isBotUser(s.scheduler.Context(), s.pool, seatUserID) {
		return
	}

	delay := randomDelay(s.cfg.MinActionDelay, s.cfg.MaxActionDelay)
	s.scheduler.Schedule(delay, func() {
		s.actOnTurn(tableID, seatUserID, state)
	})
}

func (s *PokerBotSimulator) OnPokerHandFinished(tableID int64, state poker.TableView) {
	if s.pokerManager == nil || tableID <= 0 {
		return
	}
	minBuyIn, err1 := decimal.NewFromString(state.MinBuyIn)
	maxBuyIn, err2 := decimal.NewFromString(state.MaxBuyIn)
	if err1 != nil || err2 != nil || !maxBuyIn.GreaterThan(decimal.Zero) {
		return
	}
	rebuyAmount := defaultRebuyAmount(minBuyIn, maxBuyIn)

	for _, seat := range state.Seats {
		if !seat.Occupied || !seat.IsBot || seat.PendingStand || seat.UserID <= 0 {
			continue
		}
		stack, err := decimal.NewFromString(seat.Stack)
		if err != nil || stack.GreaterThan(decimal.Zero) {
			continue
		}
		botID := seat.UserID
		s.scheduler.Schedule(s.cfg.RebuyDelay, func() {
			s.rebuyBustedBot(tableID, botID, rebuyAmount)
		})
	}
}

func (s *PokerBotSimulator) actOnTurn(tableID int64, botUserID int64, state poker.TableView) {
	action, amount := decidePokerAction(state, cryptoRandInt(100))

	ctx, cancel := context.WithTimeout(s.scheduler.Context(), defaultActionTimeout)
	defer cancel()

	if err := s.pokerManager.ApplyBotAction(ctx, tableID, botUserID, action, amount); err != nil {
		if errors.Is(err, poker.ErrNotYourTurn) ||
			errors.Is(err, poker.ErrGameFinished) ||
			errors.Is(err, poker.ErrTableNotFound) ||
			errors.Is(err, poker.ErrNotSeated) {
			return
		}
		s.logger.Warn("devsim_poker_action_failed", "table_id", tableID, "bot_id", botUserID, "action", action, "error", err)
	}
}

func (s *PokerBotSimulator) rebuyBustedBot(tableID int64, botUserID int64, amount decimal.Decimal) {
	ctx, cancel := context.WithTimeout(s.scheduler.Context(), defaultActionTimeout)
	defer cancel()

	if err := EnsureBotBalance(ctx, s.pool, s.walletService, botUserID, amount); err != nil {
		s.logger.Warn("devsim_poker_bot_topup_failed", "table_id", tableID, "bot_id", botUserID, "error", err)
		return
	}

	if err := s.pokerManager.RebuyBot(ctx, tableID, botUserID, amount); err != nil {
		if errors.Is(err, poker.ErrInvalidRebuy) || errors.Is(err, poker.ErrNotSeated) || errors.Is(err, poker.ErrTableNotFound) || errors.Is(err, poker.ErrTableBusy) {
			return
		}
		s.logger.Warn("devsim_poker_bot_rebuy_failed", "table_id", tableID, "bot_id", botUserID, "error", err)
		return
	}
	s.logger.Info("devsim_poker_bot_rebought", "table_id", tableID, "bot_id", botUserID, "amount", amount.StringFixed(moneyScale))
}

func decidePokerAction(state poker.TableView, roll int) (string, decimal.Decimal) {
	if !state.HandActive || state.HeroSeatIndex < 0 || state.HeroSeatIndex >= len(state.Seats) {
		return "check", decimal.Zero
	}

	hero := state.Seats[state.HeroSeatIndex]
	bb := parseDecimalOrZero(state.BigBlind)
	pot := parseDecimalOrZero(state.PotTotal)
	toCall := parseDecimalOrZero(state.ToCall)
	minRaiseTotal := parseDecimalOrZero(state.MinRaiseTotal)
	maxRaiseTotal := parseDecimalOrZero(state.MaxRaiseTotal)

	strength := evaluatePokerBotStrength(hero.HoleCards, state.Community)

	if state.CanCheck {
		if state.CanRaise && minRaiseTotal.GreaterThan(decimal.Zero) && maxRaiseTotal.GreaterThanOrEqual(minRaiseTotal) {
			if (strength >= 7 && roll < 55) || (strength >= 5 && roll < 30) || (strength <= 2 && roll < 7) {
				target := chooseRaiseTarget(minRaiseTotal, maxRaiseTotal, pot, bb)
				return "raise", target
			}
		}
		return "check", decimal.Zero
	}

	if strength >= 8 {
		if state.CanRaise && roll < 60 && minRaiseTotal.GreaterThan(decimal.Zero) && maxRaiseTotal.GreaterThanOrEqual(minRaiseTotal) {
			return "raise", chooseRaiseTarget(minRaiseTotal, maxRaiseTotal, pot, bb)
		}
		return "call", decimal.Zero
	}

	if strength >= 6 {
		if state.CanRaise && roll < 28 && minRaiseTotal.GreaterThan(decimal.Zero) && maxRaiseTotal.GreaterThanOrEqual(minRaiseTotal) {
			return "raise", chooseRaiseTarget(minRaiseTotal, maxRaiseTotal, pot, bb)
		}
		return "call", decimal.Zero
	}

	if strength >= 4 {
		if pot.GreaterThan(decimal.Zero) && toCall.Mul(decTwo).GreaterThan(pot) && toCall.GreaterThan(bb.Mul(decFour)) && roll < 45 {
			return "fold", decimal.Zero
		}
		return "call", decimal.Zero
	}

	if strength == 3 {
		if bb.GreaterThan(decimal.Zero) && toCall.LessThanOrEqual(bb.Mul(decThree)) {
			return "call", decimal.Zero
		}
		if roll < 30 {
			return "call", decimal.Zero
		}
		return "fold", decimal.Zero
	}

	if bb.GreaterThan(decimal.Zero) && toCall.LessThanOrEqual(bb) && roll < 40 {
		return "call", decimal.Zero
	}
	return "fold", decimal.Zero
}

func chooseRaiseTarget(minRaiseTotal decimal.Decimal, maxRaiseTotal decimal.Decimal, pot decimal.Decimal, bb decimal.Decimal) decimal.Decimal {
	desired := minRaiseTotal
	halfPot := pot.Div(decTwo).Round(2)
	if candidate := minRaiseTotal.Add(halfPot); candidate.GreaterThan(desired) {
		desired = candidate
	}
	if bb.GreaterThan(decimal.Zero) && desired.LessThan(bb.Mul(decThree)) {
		desired = bb.Mul(decThree)
	}
	if desired.LessThan(minRaiseTotal) {
		desired = minRaiseTotal
	}
	if desired.GreaterThan(maxRaiseTotal) {
		desired = maxRaiseTotal
	}
	return desired.Round(moneyScale)
}

func evaluatePokerBotStrength(holeCards []string, community []string) int {
	if len(holeCards) < 2 {
		return 2
	}
	if len(community) == 0 {
		return evaluatePreflopStrength(holeCards[0], holeCards[1])
	}

	combined := make([]string, 0, len(holeCards)+len(community))
	combined = append(combined, holeCards...)
	combined = append(combined, community...)
	label := poker.HandRankLabelUZ(combined)
	score := pokerCategoryScore(label)
	if score <= 2 && hasDrawPotential(combined) {
		score++
	}
	if score > 10 {
		return 10
	}
	return score
}

func evaluatePreflopStrength(code1 string, code2 string) int {
	r1, s1, ok1 := parsePokerCardSimple(code1)
	r2, s2, ok2 := parsePokerCardSimple(code2)
	if !ok1 || !ok2 {
		return 2
	}
	high := max(r1, r2)
	low := min(r1, r2)
	suited := s1 == s2
	gap := high - low

	if r1 == r2 {
		switch {
		case r1 >= 12:
			return 10
		case r1 >= 9:
			return 8
		case r1 >= 6:
			return 6
		default:
			return 5
		}
	}

	if high == 14 && low >= 12 {
		return 8
	}
	if high == 14 && low >= 10 {
		return 7
	}
	if high >= 12 && low >= 10 {
		if suited {
			return 7
		}
		return 6
	}
	if high == 14 && suited {
		return 5
	}
	if suited && gap <= 2 && high >= 8 {
		return 5
	}
	if high >= 11 && low >= 8 {
		return 4
	}
	if suited || gap == 1 {
		return 3
	}
	return 1
}

func pokerCategoryScore(labelUZ string) int {
	switch labelUZ {
	case "Royal-flesh", "Strit-flesh", "Kare":
		return 10
	case "Full-xaus":
		return 9
	case "Flesh":
		return 8
	case "Strit":
		return 7
	case "Set":
		return 6
	case "Ikki juft":
		return 5
	case "Juftlik":
		return 4
	default:
		return 2
	}
}

func hasDrawPotential(cards []string) bool {
	suitCount := make(map[string]int, 4)
	ranks := make([]int, 0, len(cards))
	for _, code := range cards {
		r, s, ok := parsePokerCardSimple(code)
		if !ok {
			continue
		}
		suitCount[s]++
		if suitCount[s] >= 4 {
			return true
		}
		if !slices.Contains(ranks, r) {
			ranks = append(ranks, r)
		}
	}
	slices.Sort(ranks)
	run := 1
	for i := 1; i < len(ranks); i++ {
		if ranks[i] == ranks[i-1]+1 {
			run++
			if run >= 4 {
				return true
			}
		} else {
			run = 1
		}
	}
	return false
}

func parsePokerCardSimple(code string) (int, string, bool) {
	if len(code) < 2 || len(code) > 3 {
		return 0, "", false
	}
	suit := code[len(code)-1:]
	rankStr := code[:len(code)-1]
	var rank int
	switch rankStr {
	case "2":
		rank = 2
	case "3":
		rank = 3
	case "4":
		rank = 4
	case "5":
		rank = 5
	case "6":
		rank = 6
	case "7":
		rank = 7
	case "8":
		rank = 8
	case "9":
		rank = 9
	case "10":
		rank = 10
	case "J":
		rank = 11
	case "Q":
		rank = 12
	case "K":
		rank = 13
	case "A":
		rank = 14
	default:
		return 0, "", false
	}
	return rank, suit, true
}

func parseDecimalOrZero(raw string) decimal.Decimal {
	if raw == "" {
		return decimal.Zero
	}
	v, err := decimal.NewFromString(raw)
	if err != nil {
		return decimal.Zero
	}
	return v
}
