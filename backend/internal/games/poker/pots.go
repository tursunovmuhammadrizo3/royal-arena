package poker

import (
	"fmt"
	"math/big"
	"slices"

	"github.com/shopspring/decimal"
)

const moneyScale int32 = 9

var (
	decimalHundred = decimal.NewFromInt(100)
	maxMoneyAmount = decimal.RequireFromString("99999999999.999999999")
	oneNanoUnit    = decimal.New(1, -moneyScale)
)

type potContribution struct {
	seatIndex int
	userID    int64
	amount    decimal.Decimal
	folded    bool
}

type potSlice struct {
	label           string
	amount          decimal.Decimal
	eligibleSeats   []int
	eligibleUserIDs []int64
}

type PotView struct {
	Label           string  `json:"label"`
	Amount          string  `json:"amount"`
	EligibleSeats   []int   `json:"eligible_seats"`
	EligibleUserIDs []int64 `json:"eligible_user_ids"`
}

func refundUncalledExcess(contributions []potContribution) (int, decimal.Decimal) {
	if len(contributions) == 0 {
		return -1, decimal.Zero
	}

	sorted := make([]potContribution, len(contributions))
	copy(sorted, contributions)
	slices.SortFunc(sorted, func(a potContribution, b potContribution) int {
		return b.amount.Cmp(a.amount)
	})

	top := sorted[0]
	if top.folded || !top.amount.GreaterThan(decimal.Zero) {
		return -1, decimal.Zero
	}

	secondAmount := decimal.Zero
	if len(sorted) > 1 {
		secondAmount = sorted[1].amount
	}
	if !top.amount.GreaterThan(secondAmount) {
		return -1, decimal.Zero
	}

	excess := top.amount.Sub(secondAmount)
	for i := range contributions {
		if contributions[i].seatIndex == top.seatIndex {
			contributions[i].amount = contributions[i].amount.Sub(excess)
			break
		}
	}
	return top.seatIndex, excess
}

func buildPots(contributions []potContribution) []potSlice {
	levels := make([]decimal.Decimal, 0, len(contributions))
	for _, c := range contributions {
		if c.amount.GreaterThan(decimal.Zero) && !containsDecimal(levels, c.amount) {
			levels = append(levels, c.amount)
		}
	}
	slices.SortFunc(levels, func(a decimal.Decimal, b decimal.Decimal) int {
		return a.Cmp(b)
	})

	raw := make([]potSlice, 0, len(levels))
	prev := decimal.Zero
	for _, level := range levels {
		delta := level.Sub(prev)
		potAmount := decimal.Zero
		eligibleSeats := make([]int, 0, len(contributions))
		eligibleUserIDs := make([]int64, 0, len(contributions))

		for _, c := range contributions {
			if c.amount.GreaterThan(prev) {
				potAmount = potAmount.Add(delta)
				if !c.folded && c.amount.GreaterThanOrEqual(level) {
					eligibleSeats = append(eligibleSeats, c.seatIndex)
					eligibleUserIDs = append(eligibleUserIDs, c.userID)
				}
			}
		}

		prev = level
		if !potAmount.GreaterThan(decimal.Zero) {
			continue
		}

		orderEligiblePairs(eligibleSeats, eligibleUserIDs)
		if len(raw) > 0 && slices.Equal(raw[len(raw)-1].eligibleSeats, eligibleSeats) {
			raw[len(raw)-1].amount = raw[len(raw)-1].amount.Add(potAmount)
			continue
		}

		if len(eligibleSeats) == 0 {
			if len(raw) > 0 {
				raw[len(raw)-1].amount = raw[len(raw)-1].amount.Add(potAmount)
			}
			continue
		}

		raw = append(raw, potSlice{
			amount:          potAmount,
			eligibleSeats:   eligibleSeats,
			eligibleUserIDs: eligibleUserIDs,
		})
	}

	for i := range raw {
		if i == 0 {
			raw[i].label = "Asosiy bank"
		} else {
			raw[i].label = fmt.Sprintf("Yon bank %d", i)
		}
	}
	return raw
}

func totalContributionPot(contributions []potContribution) decimal.Decimal {
	total := decimal.Zero
	for _, c := range contributions {
		total = total.Add(c.amount)
	}
	return total
}

func calculateRake(totalPot decimal.Decimal, rakePct decimal.Decimal, rakeCap decimal.Decimal, flopDealt bool) decimal.Decimal {
	if !flopDealt || !totalPot.GreaterThan(decimal.Zero) || !rakePct.GreaterThan(decimal.Zero) || !rakeCap.GreaterThan(decimal.Zero) {
		return decimal.Zero
	}
	rake := totalPot.Mul(rakePct).Shift(-2).RoundFloor(moneyScale)
	if rake.GreaterThan(rakeCap) {
		rake = rakeCap.RoundFloor(moneyScale)
	}
	if rake.GreaterThan(totalPot) {
		rake = totalPot.RoundFloor(moneyScale)
	}
	if rake.IsNegative() {
		return decimal.Zero
	}
	return rake
}

func distributeRakeAcrossPots(pots []potSlice, totalRake decimal.Decimal) []decimal.Decimal {
	rakes := make([]decimal.Decimal, len(pots))
	if len(pots) == 0 || !totalRake.GreaterThan(decimal.Zero) {
		return rakes
	}

	potUnits := make([]*big.Int, len(pots))
	totalUnits := new(big.Int)
	for i, p := range pots {
		u := toNanoUnits(p.amount)
		potUnits[i] = u
		totalUnits.Add(totalUnits, u)
	}
	if totalUnits.Sign() <= 0 {
		return rakes
	}

	rakeUnits := toNanoUnits(totalRake)
	if rakeUnits.Cmp(totalUnits) > 0 {
		rakeUnits = new(big.Int).Set(totalUnits)
	}

	shareUnits := make([]*big.Int, len(pots))
	assigned := new(big.Int)
	for i, pu := range potUnits {
		num := new(big.Int).Mul(rakeUnits, pu)
		share := new(big.Int).Quo(num, totalUnits)
		shareUnits[i] = share
		assigned.Add(assigned, share)
	}

	remainder := new(big.Int).Sub(rakeUnits, assigned)
	one := big.NewInt(1)
	for remainder.Sign() > 0 {
		progressed := false
		for i := range shareUnits {
			if remainder.Sign() == 0 {
				break
			}
			if shareUnits[i].Cmp(potUnits[i]) < 0 {
				shareUnits[i].Add(shareUnits[i], one)
				remainder.Sub(remainder, one)
				progressed = true
			}
		}
		if !progressed {
			break
		}
	}

	for i, su := range shareUnits {
		rakes[i] = decimal.NewFromBigInt(su, -moneyScale)
	}
	return rakes
}

func splitPotAmount(netAmount decimal.Decimal, winnerSeats []int, dealerSeat int, maxSeats int) map[int]decimal.Decimal {
	payouts := make(map[int]decimal.Decimal, len(winnerSeats))
	if len(winnerSeats) == 0 || !netAmount.GreaterThan(decimal.Zero) {
		return payouts
	}

	ordered := orderSeatsFromLeftOfDealer(winnerSeats, dealerSeat, maxSeats)
	totalUnits := toNanoUnits(netAmount)
	divisor := big.NewInt(int64(len(ordered)))
	baseUnits, remUnits := new(big.Int).QuoRem(totalUnits, divisor, new(big.Int))
	baseShare := decimal.NewFromBigInt(baseUnits, -moneyScale)
	remainderCount := remUnits.Int64()

	for i, seat := range ordered {
		share := baseShare
		if int64(i) < remainderCount {
			share = share.Add(oneNanoUnit)
		}
		payouts[seat] = share
	}
	return payouts
}

func orderSeatsFromLeftOfDealer(seats []int, dealerSeat int, maxSeats int) []int {
	ordered := make([]int, len(seats))
	copy(ordered, seats)
	if maxSeats <= 0 || dealerSeat < 0 {
		slices.Sort(ordered)
		return ordered
	}
	slices.SortFunc(ordered, func(a int, b int) int {
		distA := (a - dealerSeat - 1 + maxSeats*2) % maxSeats
		distB := (b - dealerSeat - 1 + maxSeats*2) % maxSeats
		return distA - distB
	})
	return ordered
}

func orderEligiblePairs(seats []int, userIDs []int64) {
	type pair struct {
		seat   int
		userID int64
	}
	pairs := make([]pair, len(seats))
	for i := range seats {
		pairs[i] = pair{seat: seats[i], userID: userIDs[i]}
	}
	slices.SortFunc(pairs, func(a pair, b pair) int {
		return a.seat - b.seat
	})
	for i, p := range pairs {
		seats[i] = p.seat
		userIDs[i] = p.userID
	}
}

func toPotViews(pots []potSlice) []PotView {
	views := make([]PotView, len(pots))
	for i, p := range pots {
		seats := make([]int, len(p.eligibleSeats))
		copy(seats, p.eligibleSeats)
		users := make([]int64, len(p.eligibleUserIDs))
		copy(users, p.eligibleUserIDs)
		views[i] = PotView{
			Label:           p.label,
			Amount:          formatMoney(p.amount),
			EligibleSeats:   seats,
			EligibleUserIDs: users,
		}
	}
	return views
}

func containsDecimal(items []decimal.Decimal, target decimal.Decimal) bool {
	for _, item := range items {
		if item.Equal(target) {
			return true
		}
	}
	return false
}

func toNanoUnits(amount decimal.Decimal) *big.Int {
	return amount.Shift(moneyScale).BigInt()
}

func formatMoney(amount decimal.Decimal) string {
	return amount.StringFixed(moneyScale)
}

func isValidPositiveMoney(amount decimal.Decimal) bool {
	return amount.GreaterThan(decimal.Zero) && !amount.GreaterThan(maxMoneyAmount) && amount.Equal(amount.Round(moneyScale))
}
