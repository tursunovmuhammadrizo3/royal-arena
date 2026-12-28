package bots

import (
	"sort"
	"strings"

	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/games/poker"
)

type PokerDecision struct {
	Action string
	Amount decimal.Decimal
}

type seatPositionGroup string

const (
	posEarly  seatPositionGroup = "early"
	posMiddle seatPositionGroup = "middle"
	posLate   seatPositionGroup = "late"
	posBlinds seatPositionGroup = "blinds"
)

type pokerEval struct {
	strength   int
	madeTier   int
	drawOuts   int
	isNutFlush bool
}

func ChoosePokerAction(view poker.TableView, botUserID int64, mode SkillMode, aggression int16) PokerDecision {
	return ChoosePokerActionForContext(view, botUserID, mode, aggression, false)
}

func ChoosePokerActionForContext(view poker.TableView, botUserID int64, mode SkillMode, aggression int16, headsUpVsShark bool) PokerDecision {
	var hero *poker.SeatView
	activeInHand := 0
	for i := range view.Seats {
		if view.Seats[i].Occupied && view.Seats[i].InHand && !view.Seats[i].Folded {
			activeInHand++
		}
		if view.Seats[i].Occupied && view.Seats[i].UserID == botUserID {
			hero = &view.Seats[i]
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

	isPreflop := len(view.Community) == 0
	eval := evaluatePokerSpot(hero.HoleCards, view.Community)
	posGroup := classifySeatPosition(view, hero.SeatIndex)
	roll, _ := cryptoRoll(100)

	if isPreflop {
		return decidePreflopTAG(hero.HoleCards, posGroup, bb, currentBet, streetBet, stack, toCall, potTotal, minRaise, canCheck, canRaise, clampRaise, mode, headsUpVsShark, roll)
	}

	potOddsPct := 50
	denom := potTotal.Add(toCall)
	if denom.GreaterThan(decimal.Zero) {
		potOddsPct = int(toCall.Mul(decimalHundred).Div(denom).IntPart())
	}

	if canCheck || toCall.IsZero() {
		if eval.madeTier >= 3 {
			betFrac := decimal.RequireFromString("0.75")
			if eval.madeTier >= 5 {
				betFrac = decimal.RequireFromString("0.85")
			}
			betSize := potTotal.Mul(betFrac).Round(moneyScale)
			if betSize.LessThan(minRaise) {
				betSize = minRaise
			}
			if target, ok := clampRaise(streetBet.Add(betSize)); ok {
				return PokerDecision{Action: "raise", Amount: target}
			}
		}
		if eval.madeTier == 2 && !headsUpVsShark && mode != SkillGiveback {
			betSize := potTotal.Mul(decimal.RequireFromString("0.55")).Round(moneyScale)
			if betSize.LessThan(minRaise) {
				betSize = minRaise
			}
			if target, ok := clampRaise(streetBet.Add(betSize)); ok {
				return PokerDecision{Action: "raise", Amount: target}
			}
		}
		if mode != SkillGiveback && !headsUpVsShark && activeInHand <= 2 && roll < 8 && stack.GreaterThan(minRaise.Mul(decimal.NewFromInt(2))) {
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

	isBigBetOrShove := (potTotal.GreaterThan(decimal.Zero) && toCall.GreaterThanOrEqual(potTotal.Mul(decimal.RequireFromString("0.80")))) ||
		(stack.GreaterThan(decimal.Zero) && toCall.GreaterThanOrEqual(stack.Mul(decimal.RequireFromString("0.50"))))

	if mode == SkillGiveback {
		if isBigBetOrShove && eval.madeTier < 3 {
			return PokerDecision{Action: "fold"}
		}
		if eval.strength >= potOddsPct+12 || (toCall.LessThanOrEqual(bb.Mul(decimal.NewFromInt(2))) && eval.strength >= 36) {
			return PokerDecision{Action: "call"}
		}
		return PokerDecision{Action: "fold"}
	}

	if headsUpVsShark {
		if eval.madeTier >= 4 && canRaise {
			if target, ok := clampRaise(currentBet.Add(potTotal.Mul(decimal.RequireFromString("0.80")))); ok {
				return PokerDecision{Action: "raise", Amount: target}
			}
		}
		if eval.madeTier >= 3 {
			return PokerDecision{Action: "call"}
		}
		return PokerDecision{Action: "fold"}
	}

	if eval.madeTier >= 4 && canRaise {
		raiseSize := potTotal.Mul(decimal.RequireFromString("0.75")).Round(moneyScale)
		if raiseSize.LessThan(minRaise.Mul(decimal.NewFromInt(2))) {
			raiseSize = minRaise.Mul(decimal.NewFromInt(2))
		}
		if target, ok := clampRaise(currentBet.Add(raiseSize)); ok {
			return PokerDecision{Action: "raise", Amount: target}
		}
	}

	if eval.madeTier >= 3 {
		if !isBigBetOrShove && canRaise && eval.madeTier == 3 && roll < 45 {
			if target, ok := clampRaise(currentBet.Add(minRaise.Mul(decimal.NewFromInt(2)))); ok {
				return PokerDecision{Action: "raise", Amount: target}
			}
		}
		return PokerDecision{Action: "call"}
	}

	if isBigBetOrShove {
		if eval.madeTier == 2 && eval.strength >= 64 && eval.strength >= potOddsPct+24 {
			return PokerDecision{Action: "call"}
		}
		if eval.drawOuts >= 12 && eval.strength >= potOddsPct+10 {
			return PokerDecision{Action: "call"}
		}
		return PokerDecision{Action: "fold"}
	}

	drawEquity := eval.drawOuts * 2
	if len(view.Community) == 3 {
		drawEquity = eval.drawOuts * 4
	}
	if drawEquity > 55 {
		drawEquity = 55
	}
	effectiveStrength := eval.strength
	if drawEquity > effectiveStrength {
		effectiveStrength = drawEquity
	}
	if eval.isNutFlush && eval.drawOuts >= 9 {
		effectiveStrength += 6
	}

	margin := 18
	if mode == SkillApex {
		margin = 22
	}
	if eval.madeTier == 2 && effectiveStrength >= potOddsPct+margin {
		return PokerDecision{Action: "call"}
	}
	if eval.drawOuts >= 8 && effectiveStrength >= potOddsPct+8 {
		return PokerDecision{Action: "call"}
	}
	if eval.madeTier == 1 && effectiveStrength >= potOddsPct+26 && toCall.LessThanOrEqual(bb.Mul(decimal.NewFromInt(3))) {
		return PokerDecision{Action: "call"}
	}

	return PokerDecision{Action: "fold"}
}

func decidePreflopTAG(
	hole []string,
	pos seatPositionGroup,
	bb decimal.Decimal,
	currentBet decimal.Decimal,
	streetBet decimal.Decimal,
	stack decimal.Decimal,
	toCall decimal.Decimal,
	potTotal decimal.Decimal,
	minRaise decimal.Decimal,
	canCheck bool,
	canRaise bool,
	clampRaise func(decimal.Decimal) (decimal.Decimal, bool),
	mode SkillMode,
	headsUpVsShark bool,
	roll int64,
) PokerDecision {
	tier := preflopHandTier(hole)
	isShove := toCall.GreaterThanOrEqual(bb.Mul(decimal.NewFromInt(8))) ||
		(stack.GreaterThan(decimal.Zero) && toCall.GreaterThanOrEqual(stack.Mul(decimal.RequireFromString("0.45"))))
	facingRaise := currentBet.GreaterThan(bb)

	if mode == SkillGiveback {
		if isShove && tier < 5 {
			return PokerDecision{Action: "fold"}
		}
		if canCheck {
			return PokerDecision{Action: "check"}
		}
		if tier >= 3 || toCall.LessThanOrEqual(bb.Mul(decimal.NewFromInt(2))) && tier >= 2 {
			return PokerDecision{Action: "call"}
		}
		return PokerDecision{Action: "fold"}
	}

	if headsUpVsShark {
		if canCheck {
			if tier >= 5 && canRaise {
				if target, ok := clampRaise(currentBet.Add(bb.Mul(decimal.NewFromInt(3)))); ok {
					return PokerDecision{Action: "raise", Amount: target}
				}
			}
			return PokerDecision{Action: "check"}
		}
		if tier >= 5 {
			if !isShove && canRaise {
				if target, ok := clampRaise(currentBet.Add(minRaise.Mul(decimal.NewFromInt(2)))); ok {
					return PokerDecision{Action: "raise", Amount: target}
				}
			}
			return PokerDecision{Action: "call"}
		}
		return PokerDecision{Action: "fold"}
	}

	if isShove {
		if tier >= 5 {
			return PokerDecision{Action: "call"}
		}
		if tier == 4 && toCall.LessThanOrEqual(potTotal.Mul(decimal.RequireFromString("1.2"))) {
			return PokerDecision{Action: "call"}
		}
		return PokerDecision{Action: "fold"}
	}

	if canCheck {
		if tier >= 4 || (tier >= 3 && (pos == posLate || pos == posMiddle)) || (tier >= 2 && pos == posLate && roll < 50) {
			openSize := bb.Mul(decimal.NewFromInt(3))
			if target, ok := clampRaise(openSize); ok {
				return PokerDecision{Action: "raise", Amount: target}
			}
		}
		return PokerDecision{Action: "check"}
	}

	if !facingRaise {
		if tier >= 4 || (tier >= 3 && pos != posEarly) {
			openSize := bb.Mul(decimal.NewFromInt(3))
			if target, ok := clampRaise(openSize); ok {
				return PokerDecision{Action: "raise", Amount: target}
			}
		}
		if tier >= 2 && (pos == posLate || pos == posBlinds || pos == posMiddle) {
			return PokerDecision{Action: "call"}
		}
		if tier == 1 && pos == posBlinds && toCall.LessThanOrEqual(bb) {
			return PokerDecision{Action: "call"}
		}
		return PokerDecision{Action: "fold"}
	}

	if tier >= 5 {
		threeBet := currentBet.Mul(decimal.NewFromInt(3))
		if target, ok := clampRaise(threeBet); ok {
			return PokerDecision{Action: "raise", Amount: target}
		}
		return PokerDecision{Action: "call"}
	}
	if tier == 4 {
		if toCall.LessThanOrEqual(bb.Mul(decimal.NewFromInt(5))) {
			return PokerDecision{Action: "call"}
		}
		if roll < 30 && canRaise {
			if target, ok := clampRaise(currentBet.Mul(decimal.RequireFromString("2.5"))); ok {
				return PokerDecision{Action: "raise", Amount: target}
			}
		}
		return PokerDecision{Action: "fold"}
	}
	if tier == 3 && toCall.LessThanOrEqual(bb.Mul(decimal.NewFromInt(4))) && (pos == posLate || pos == posMiddle || pos == posBlinds) {
		return PokerDecision{Action: "call"}
	}
	if tier == 2 && toCall.LessThanOrEqual(bb.Mul(decimal.NewFromInt(2))) && (pos == posLate || pos == posBlinds) {
		return PokerDecision{Action: "call"}
	}
	return PokerDecision{Action: "fold"}
}

func preflopHandTier(hole []string) int {
	if len(hole) < 2 {
		return 0
	}
	a, okA := parsePokerCard(hole[0])
	b, okB := parsePokerCard(hole[1])
	if !okA || !okB {
		return 0
	}
	hi := a.rank
	lo := b.rank
	if lo > hi {
		hi, lo = lo, hi
	}
	suited := a.suit == b.suit

	if hi == lo {
		if hi >= 12 {
			return 5
		}
		if hi >= 10 {
			return 4
		}
		if hi >= 7 {
			return 3
		}
		return 2
	}

	if hi == 14 {
		if lo == 13 || (lo == 12 && suited) {
			return 5
		}
		if lo == 12 || (lo == 11 && suited) {
			return 4
		}
		if lo == 11 || (lo >= 10 && suited) || (lo >= 8 && suited) {
			return 3
		}
		if suited || lo >= 10 {
			return 2
		}
		return 1
	}

	if hi == 13 {
		if suited && lo >= 11 {
			return 4
		}
		if lo == 12 || (suited && lo == 10) {
			return 3
		}
		if lo == 11 || (suited && lo >= 9) {
			return 2
		}
		return 0
	}

	if hi == 12 {
		if suited && lo >= 10 {
			return 3
		}
		if lo == 11 || (suited && lo >= 9) {
			return 2
		}
		return 0
	}

	if suited && hi == 11 && lo >= 9 {
		return 2
	}
	if suited && hi >= 8 && hi-lo == 1 {
		return 2
	}
	if hi == 11 && lo == 10 {
		return 1
	}
	return 0
}

func classifySeatPosition(view poker.TableView, heroSeat int) seatPositionGroup {
	if heroSeat == view.SmallBlindSeat || heroSeat == view.BigBlindSeat {
		return posBlinds
	}
	if heroSeat == view.DealerSeat {
		return posLate
	}
	activeSeats := make([]int, 0, len(view.Seats))
	for _, s := range view.Seats {
		if s.Occupied && s.InHand {
			activeSeats = append(activeSeats, s.SeatIndex)
		}
	}
	if len(activeSeats) <= 3 {
		return posLate
	}
	total := len(activeSeats)
	dealerPos := -1
	heroPos := -1
	for i, idx := range activeSeats {
		if idx == view.DealerSeat {
			dealerPos = i
		}
		if idx == heroSeat {
			heroPos = i
		}
	}
	if dealerPos < 0 || heroPos < 0 {
		return posMiddle
	}
	distFromDealer := (dealerPos - heroPos + total) % total
	if distFromDealer <= 1 {
		return posLate
	}
	if distFromDealer <= total/2 {
		return posMiddle
	}
	return posEarly
}

func evaluatePokerSpot(hole []string, community []string) pokerEval {
	if len(hole) < 2 {
		return pokerEval{strength: 20}
	}
	if len(community) == 0 {
		s := preflopStrength(hole[0], hole[1])
		return pokerEval{strength: s, madeTier: preflopHandTier(hole)}
	}

	holeCards := make([]pokerCard, 0, 2)
	for _, s := range hole {
		if c, ok := parsePokerCard(s); ok {
			holeCards = append(holeCards, c)
		}
	}
	boardCards := make([]pokerCard, 0, 5)
	for _, s := range community {
		if c, ok := parsePokerCard(s); ok {
			boardCards = append(boardCards, c)
		}
	}
	if len(holeCards) < 2 || len(boardCards) < 3 {
		return pokerEval{strength: preflopStrength(hole[0], hole[1])}
	}

	all := make([]pokerCard, 0, len(holeCards)+len(boardCards))
	all = append(all, holeCards...)
	all = append(all, boardCards...)

	rankCounts := make(map[int]int)
	suitCounts := make(map[byte]int)
	boardRankCounts := make(map[int]int)
	maxBoardRank := 0
	for _, c := range boardCards {
		boardRankCounts[c.rank]++
		if c.rank > maxBoardRank {
			maxBoardRank = c.rank
		}
	}
	for _, c := range all {
		rankCounts[c.rank]++
		suitCounts[c.suit]++
	}

	hasFlush := false
	flushSuit := byte(0)
	for suit, cnt := range suitCounts {
		if cnt >= 5 {
			hasFlush = true
			flushSuit = suit
			break
		}
	}
	hasStraight := hasPokerStraight(rankCounts)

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

	drawOuts, isNutFlush := countPokerDrawOuts(holeCards, boardCards, suitCounts, rankCounts)

	if hasFlush && hasStraight && hasFlushStraightCombo(all, flushSuit) {
		return pokerEval{strength: 99, madeTier: 6}
	}
	if quads > 0 {
		return pokerEval{strength: 97, madeTier: 6}
	}
	if trips > 0 && (pairs > 0 || trips > 1) {
		return pokerEval{strength: 93, madeTier: 6}
	}
	if hasFlush {
		return pokerEval{strength: 89, madeTier: 5}
	}
	if hasStraight {
		return pokerEval{strength: 84, madeTier: 4}
	}
	if trips > 0 {
		return pokerEval{strength: 79, madeTier: 4}
	}
	if pairs >= 2 {
		boardPairs := 0
		for _, cnt := range boardRankCounts {
			if cnt >= 2 {
				boardPairs++
			}
		}
		if boardPairs < 2 {
			return pokerEval{strength: 72, madeTier: 3, drawOuts: drawOuts, isNutFlush: isNutFlush}
		}
		return pokerEval{strength: 54, madeTier: 1, drawOuts: drawOuts, isNutFlush: isNutFlush}
	}
	if pairs == 1 {
		pairRank := 0
		for r, cnt := range rankCounts {
			if cnt == 2 {
				pairRank = r
				break
			}
		}
		if boardRankCounts[pairRank] == 2 {
			return pokerEval{strength: 30, madeTier: 0, drawOuts: drawOuts, isNutFlush: isNutFlush}
		}
		if holeCards[0].rank == holeCards[1].rank && holeCards[0].rank > maxBoardRank {
			return pokerEval{strength: 68, madeTier: 2, drawOuts: drawOuts, isNutFlush: isNutFlush}
		}
		if pairRank == maxBoardRank {
			kicker := holeCards[0].rank
			if holeCards[0].rank == pairRank {
				kicker = holeCards[1].rank
			}
			if kicker >= 12 {
				return pokerEval{strength: 64, madeTier: 2, drawOuts: drawOuts, isNutFlush: isNutFlush}
			}
			return pokerEval{strength: 54, madeTier: 1, drawOuts: drawOuts, isNutFlush: isNutFlush}
		}
		sortedBoard := make([]int, 0, len(boardCards))
		for _, bc := range boardCards {
			sortedBoard = append(sortedBoard, bc.rank)
		}
		sort.Ints(sortedBoard)
		if len(sortedBoard) >= 2 && pairRank >= sortedBoard[len(sortedBoard)-2] {
			return pokerEval{strength: 46, madeTier: 1, drawOuts: drawOuts, isNutFlush: isNutFlush}
		}
		return pokerEval{strength: 38, madeTier: 1, drawOuts: drawOuts, isNutFlush: isNutFlush}
	}

	return pokerEval{strength: 24, madeTier: 0, drawOuts: drawOuts, isNutFlush: isNutFlush}
}

func hasFlushStraightCombo(all []pokerCard, suit byte) bool {
	suitRanks := make(map[int]int)
	for _, c := range all {
		if c.suit == suit {
			suitRanks[c.rank]++
		}
	}
	return hasPokerStraight(suitRanks)
}

func countPokerDrawOuts(hole []pokerCard, board []pokerCard, suitCounts map[byte]int, rankCounts map[int]int) (int, bool) {
	if len(board) >= 5 {
		return 0, false
	}
	outs := 0
	isNutFlush := false
	for suit, cnt := range suitCounts {
		if cnt == 4 {
			holeInSuit := false
			for _, h := range hole {
				if h.suit == suit {
					holeInSuit = true
					if h.rank == 14 {
						isNutFlush = true
					}
				}
			}
			if holeInSuit {
				outs += 9
			}
		}
	}
	if hasOpenEndedStraightDraw(rankCounts) {
		outs += 8
	} else if hasGutshotStraightDraw(rankCounts) {
		outs += 4
	}
	if outs > 15 {
		outs = 15
	}
	return outs, isNutFlush
}

func hasOpenEndedStraightDraw(rankCounts map[int]int) bool {
	for start := 2; start <= 10; start++ {
		cnt := 0
		for r := start; r < start+4; r++ {
			if rankCounts[r] > 0 {
				cnt++
			}
		}
		if cnt == 4 && rankCounts[start-1] == 0 && rankCounts[start+4] == 0 {
			return true
		}
	}
	return false
}

func hasGutshotStraightDraw(rankCounts map[int]int) bool {
	present := func(r int) bool {
		if r == 1 {
			return rankCounts[14] > 0
		}
		return rankCounts[r] > 0
	}
	for start := 1; start <= 10; start++ {
		cnt := 0
		for r := start; r < start+5; r++ {
			if present(r) {
				cnt++
			}
		}
		if cnt == 4 {
			return true
		}
	}
	return false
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
	if toCall.LessThanOrEqual(bb) && preflopHandTier(hero.HoleCards) >= 2 {
		return PokerDecision{Action: "call"}
	}
	return PokerDecision{Action: "fold"}
}

type pokerCard struct {
	rank int
	suit byte
}

func estimatePokerHandStrength(hole []string, community []string) int {
	return evaluatePokerSpot(hole, community).strength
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
		return 30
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
	if score < 20 {
		score = 20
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
