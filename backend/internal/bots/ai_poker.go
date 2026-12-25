package bots

import (
	"strings"

	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/games/poker"
)

type PokerDecision struct {
	Action string
	Amount decimal.Decimal
}

func ChoosePokerAction(view poker.TableView, botUserID int64, mode SkillMode, aggression int16) PokerDecision {
	var hero *poker.SeatView
	for i := range view.Seats {
		if view.Seats[i].Occupied && view.Seats[i].UserID == botUserID {
			hero = &view.Seats[i]
			break
		}
	}
	if hero == nil {
		return FallbackPokerAction(view, botUserID)
	}

	stack, _ := decimal.NewFromString(hero.Stack)
	streetBet, _ := decimal.NewFromString(hero.StreetBet)
	currentBet, _ := decimal.NewFromString(view.CurrentBet)
	minRaise, _ := decimal.NewFromString(view.MinRaise)
	potTotal, _ := decimal.NewFromString(view.PotTotal)
	bb, _ := decimal.NewFromString(view.BigBlind)
	if bb.LessThanOrEqual(decimal.Zero) {
		bb = decimal.RequireFromString("0.10")
	}
	if minRaise.LessThanOrEqual(decimal.Zero) {
		minRaise = bb
	}

	hasAuthoritativeFlags := view.HeroSeatIndex == hero.SeatIndex && view.CurrentTurn == botUserID
	toCall := currentBet.Sub(streetBet)
	if toCall.IsNegative() {
		toCall = decimal.Zero
	}
	if toCall.GreaterThan(stack) {
		toCall = stack
	}

	canCheck := toCall.IsZero()
	canRaise := stack.GreaterThan(toCall)
	minRaiseTotal := currentBet.Add(minRaise)
	maxRaiseTotal := streetBet.Add(stack)
	if hasAuthoritativeFlags {
		canCheck = view.CanCheck
		canRaise = view.CanRaise
		if parsed, err := decimal.NewFromString(view.ToCall); err == nil && !parsed.IsNegative() {
			toCall = parsed
		}
		if parsed, err := decimal.NewFromString(view.MinRaiseTotal); err == nil && parsed.GreaterThan(decimal.Zero) {
			minRaiseTotal = parsed
		}
		if parsed, err := decimal.NewFromString(view.MaxRaiseTotal); err == nil && parsed.GreaterThan(decimal.Zero) {
			maxRaiseTotal = parsed
		}
	}

	clampRaise := func(target decimal.Decimal) (decimal.Decimal, bool) {
		if !canRaise {
			return decimal.Zero, false
		}
		rounded := target.Round(moneyScale)
		if rounded.LessThan(minRaiseTotal) {
			rounded = minRaiseTotal
		}
		if rounded.GreaterThan(maxRaiseTotal) {
			rounded = maxRaiseTotal
		}
		if !rounded.GreaterThan(currentBet) || rounded.GreaterThan(streetBet.Add(stack)) {
			return decimal.Zero, false
		}
		return rounded, true
	}

	strength := estimatePokerHandStrength(hero.HoleCards, view.Community)
	roll, _ := cryptoRoll(100)

	if canCheck || toCall.IsZero() {
		raiseThreshold := 68
		if mode == SkillGiveback {
			raiseThreshold = 82
		} else if aggression >= 75 {
			raiseThreshold = 60
		}
		if strength >= raiseThreshold && stack.GreaterThan(bb) {
			betSize := potTotal.Mul(decimal.RequireFromString("0.60")).Round(moneyScale)
			if betSize.LessThan(minRaise) {
				betSize = minRaise
			}
			if target, ok := clampRaise(streetBet.Add(betSize)); ok {
				return PokerDecision{Action: "raise", Amount: target}
			}
		}
		if mode != SkillGiveback && len(view.Community) > 0 && roll < int64(aggression/4) && stack.GreaterThan(minRaise) {
			cbet := potTotal.Mul(decimal.RequireFromString("0.45")).Round(moneyScale)
			if cbet.LessThan(minRaise) {
				cbet = minRaise
			}
			if target, ok := clampRaise(streetBet.Add(cbet)); ok {
				return PokerDecision{Action: "raise", Amount: target}
			}
		}
		return PokerDecision{Action: "check"}
	}

	potOddsPct := 50
	denom := potTotal.Add(toCall)
	if denom.GreaterThan(decimal.Zero) {
		potOddsPct = int(toCall.Mul(decimalHundred).Div(denom).IntPart())
	}
	requiredStrength := potOddsPct + 18

	if mode == SkillGiveback {
		if strength >= 32 || toCall.LessThanOrEqual(bb.Mul(decimal.NewFromInt(3))) {
			return PokerDecision{Action: "call"}
		}
		if roll < 30 && toCall.LessThanOrEqual(stack.Div(decimal.NewFromInt(3))) {
			return PokerDecision{Action: "call"}
		}
		return PokerDecision{Action: "fold"}
	}

	if strength >= 82 && canRaise {
		if target, ok := clampRaise(currentBet.Add(minRaise.Mul(decimal.NewFromInt(2)))); ok {
			return PokerDecision{Action: "raise", Amount: target}
		}
	}

	if strength >= requiredStrength || toCall.LessThanOrEqual(bb) && strength >= 34 {
		return PokerDecision{Action: "call"}
	}

	if roll < 10 && toCall.LessThanOrEqual(bb.Mul(decimal.NewFromInt(2))) {
		return PokerDecision{Action: "call"}
	}

	return PokerDecision{Action: "fold"}
}

func FallbackPokerAction(view poker.TableView, botUserID int64) PokerDecision {
	var hero *poker.SeatView
	for i := range view.Seats {
		if view.Seats[i].Occupied && view.Seats[i].UserID == botUserID {
			hero = &view.Seats[i]
			break
		}
	}
	if hero == nil {
		if view.CanCheck {
			return PokerDecision{Action: "check"}
		}
		return PokerDecision{Action: "fold"}
	}
	if view.CanCheck {
		return PokerDecision{Action: "check"}
	}
	streetBet, _ := decimal.NewFromString(hero.StreetBet)
	currentBet, _ := decimal.NewFromString(view.CurrentBet)
	bb, _ := decimal.NewFromString(view.BigBlind)
	if bb.LessThanOrEqual(decimal.Zero) {
		bb = decimal.RequireFromString("0.10")
	}
	toCall := currentBet.Sub(streetBet)
	if toCall.LessThanOrEqual(decimal.Zero) {
		return PokerDecision{Action: "check"}
	}
	if toCall.LessThanOrEqual(bb) {
		return PokerDecision{Action: "call"}
	}
	return PokerDecision{Action: "fold"}
}

type pokerCard struct {
	rank int
	suit byte
}

func estimatePokerHandStrength(hole []string, community []string) int {
	if len(hole) < 2 {
		return 25
	}
	if len(community) == 0 {
		return preflopStrength(hole[0], hole[1])
	}

	all := make([]pokerCard, 0, len(hole)+len(community))
	for _, s := range hole {
		if c, ok := parsePokerCard(s); ok {
			all = append(all, c)
		}
	}
	for _, s := range community {
		if c, ok := parsePokerCard(s); ok {
			all = append(all, c)
		}
	}
	if len(all) < 5 {
		return preflopStrength(hole[0], hole[1])
	}

	rankCounts := make(map[int]int)
	suitCounts := make(map[byte]int)
	for _, c := range all {
		rankCounts[c.rank]++
		suitCounts[c.suit]++
	}

	hasFlush := false
	for _, cnt := range suitCounts {
		if cnt >= 5 {
			hasFlush = true
			break
		}
	}

	pairs := 0
	trips := 0
	quads := 0
	for _, cnt := range rankCounts {
		switch cnt {
		case 4:
			quads++
		case 3:
			trips++
		case 2:
			pairs++
		}
	}

	hasStraight := hasPokerStraight(rankCounts)

	if hasFlush && hasStraight {
		return 98
	}
	if quads > 0 {
		return 96
	}
	if trips > 0 && (pairs > 0 || trips > 1) {
		return 92
	}
	if hasFlush {
		return 87
	}
	if hasStraight {
		return 82
	}
	if trips > 0 {
		return 75
	}
	if pairs >= 2 {
		return 66
	}
	if pairs == 1 {
		return 52
	}
	return 30
}

func hasPokerStraight(rankCounts map[int]int) bool {
	consec := 0
	for r := 2; r <= 14; r++ {
		if rankCounts[r] > 0 {
			consec++
			if consec >= 5 {
				return true
			}
		} else {
			consec = 0
		}
	}
	return rankCounts[14] > 0 && rankCounts[2] > 0 && rankCounts[3] > 0 && rankCounts[4] > 0 && rankCounts[5] > 0
}

func preflopStrength(rawA string, rawB string) int {
	a, okA := parsePokerCard(rawA)
	b, okB := parsePokerCard(rawB)
	if !okA || !okB {
		return 35
	}
	hi := a.rank
	lo := b.rank
	if lo > hi {
		hi, lo = lo, hi
	}
	suited := a.suit == b.suit

	if hi == lo {
		if hi >= 12 {
			return 92
		}
		if hi >= 9 {
			return 78
		}
		if hi >= 6 {
			return 64
		}
		return 54
	}

	score := hi*3 + lo
	if suited {
		score += 7
	}
	if hi-lo <= 2 {
		score += 5
	}
	if hi == 14 && lo >= 10 {
		score += 12
	}
	if score > 90 {
		score = 90
	}
	if score < 22 {
		score = 22
	}
	return score
}

func parsePokerCard(raw string) (pokerCard, bool) {
	s := strings.TrimSpace(strings.ToUpper(raw))
	if len(s) < 2 {
		return pokerCard{}, false
	}
	suit := s[len(s)-1]
	rankStr := s[:len(s)-1]
	var rank int
	switch rankStr {
	case "A":
		rank = 14
	case "K":
		rank = 13
	case "Q":
		rank = 12
	case "J":
		rank = 11
	case "10", "T":
		rank = 10
	case "9":
		rank = 9
	case "8":
		rank = 8
	case "7":
		rank = 7
	case "6":
		rank = 6
	case "5":
		rank = 5
	case "4":
		rank = 4
	case "3":
		rank = 3
	case "2":
		rank = 2
	default:
		return pokerCard{}, false
	}
	return pokerCard{rank: rank, suit: suit}, true
}
