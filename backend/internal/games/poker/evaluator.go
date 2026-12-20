package poker

import "slices"

const (
	rankHighCard      = 0
	rankOnePair       = 1
	rankTwoPair       = 2
	rankThreeOfAKind  = 3
	rankStraight      = 4
	rankFlush         = 5
	rankFullHouse     = 6
	rankFourOfAKind   = 7
	rankStraightFlush = 8
	rankRoyalFlush    = 9
)

type handScore struct {
	category int
	values   [5]int
}

type handEvaluation struct {
	score handScore
	cards [5]card
}

type rankCount struct {
	rank  int
	count int
}

func compareScores(a handScore, b handScore) int {
	if a.category != b.category {
		if a.category > b.category {
			return 1
		}
		return -1
	}
	for i := range 5 {
		if a.values[i] != b.values[i] {
			if a.values[i] > b.values[i] {
				return 1
			}
			return -1
		}
	}
	return 0
}

func handRankName(category int) string {
	switch category {
	case rankRoyalFlush:
		return "royal_flush"
	case rankStraightFlush:
		return "straight_flush"
	case rankFourOfAKind:
		return "four_of_a_kind"
	case rankFullHouse:
		return "full_house"
	case rankFlush:
		return "flush"
	case rankStraight:
		return "straight"
	case rankThreeOfAKind:
		return "three_of_a_kind"
	case rankTwoPair:
		return "two_pair"
	case rankOnePair:
		return "one_pair"
	default:
		return "high_card"
	}
}

func handRankLabelUZ(category int) string {
	switch category {
	case rankRoyalFlush:
		return "Royal-flesh"
	case rankStraightFlush:
		return "Strit-flesh"
	case rankFourOfAKind:
		return "Kare"
	case rankFullHouse:
		return "Full-xaus"
	case rankFlush:
		return "Flesh"
	case rankStraight:
		return "Strit"
	case rankThreeOfAKind:
		return "Set"
	case rankTwoPair:
		return "Ikki juft"
	case rankOnePair:
		return "Juftlik"
	default:
		return "Yuqori karta"
	}
}

func HandRankLabelUZ(cardCodes []string) string {
	cards := parseCardCodes(cardCodes)
	if len(cards) == 0 {
		return ""
	}
	if len(cards) < 5 {
		return evaluatePartialHandLabelUZ(cards)
	}
	eval := evaluateBestHandFull(cards)
	return handRankLabelUZ(eval.score.category)
}

func evaluatePartialHandLabelUZ(cards []card) string {
	counts := make(map[int]int, len(cards))
	maxCount := 0
	pairs := 0
	for _, c := range cards {
		counts[c.rankVal]++
		if counts[c.rankVal] > maxCount {
			maxCount = counts[c.rankVal]
		}
	}
	for _, count := range counts {
		if count == 2 {
			pairs++
		}
	}
	switch {
	case maxCount >= 4:
		return handRankLabelUZ(rankFourOfAKind)
	case maxCount == 3 && pairs >= 1:
		return handRankLabelUZ(rankFullHouse)
	case maxCount == 3:
		return handRankLabelUZ(rankThreeOfAKind)
	case pairs >= 2:
		return handRankLabelUZ(rankTwoPair)
	case pairs == 1:
		return handRankLabelUZ(rankOnePair)
	default:
		return handRankLabelUZ(rankHighCard)
	}
}

func evaluateBestHand(cards []card) handScore {
	return evaluateBestHandFull(cards).score
}

func evaluateBestHandFull(cards []card) handEvaluation {
	best := handEvaluation{
		score: handScore{category: -1},
	}
	n := len(cards)
	var combo [5]card

	for a := 0; a < n-4; a++ {
		combo[0] = cards[a]
		for b := a + 1; b < n-3; b++ {
			combo[1] = cards[b]
			for c := b + 1; c < n-2; c++ {
				combo[2] = cards[c]
				for d := c + 1; d < n-1; d++ {
					combo[3] = cards[d]
					for e := d + 1; e < n; e++ {
						combo[4] = cards[e]
						score := evaluateFiveCards(combo)
						if best.score.category < 0 || compareScores(score, best.score) > 0 {
							best.score = score
							best.cards = combo
						}
					}
				}
			}
		}
	}

	return best
}

func evaluateFiveCards(cards [5]card) handScore {
	ranks := [5]int{cards[0].rankVal, cards[1].rankVal, cards[2].rankVal, cards[3].rankVal, cards[4].rankVal}
	slices.SortFunc(ranks[:], func(a int, b int) int {
		return b - a
	})

	isFlush := true
	firstSuit := cards[0].suit
	for i := 1; i < 5; i++ {
		if cards[i].suit != firstSuit {
			isFlush = false
			break
		}
	}

	straightHigh := detectStraightHigh(ranks)

	if isFlush && straightHigh > 0 {
		if straightHigh == 14 {
			return handScore{category: rankRoyalFlush, values: [5]int{14}}
		}
		return handScore{category: rankStraightFlush, values: [5]int{straightHigh}}
	}

	countsMap := make(map[int]int, 5)
	for _, r := range ranks {
		countsMap[r]++
	}
	groups := make([]rankCount, 0, len(countsMap))
	for r, c := range countsMap {
		groups = append(groups, rankCount{rank: r, count: c})
	}
	slices.SortFunc(groups, func(a rankCount, b rankCount) int {
		if a.count != b.count {
			return b.count - a.count
		}
		return b.rank - a.rank
	})

	switch {
	case groups[0].count == 4:
		return handScore{
			category: rankFourOfAKind,
			values:   [5]int{groups[0].rank, groups[1].rank},
		}
	case groups[0].count == 3 && groups[1].count == 2:
		return handScore{
			category: rankFullHouse,
			values:   [5]int{groups[0].rank, groups[1].rank},
		}
	case isFlush:
		return handScore{category: rankFlush, values: ranks}
	case straightHigh > 0:
		return handScore{category: rankStraight, values: [5]int{straightHigh}}
	case groups[0].count == 3:
		return handScore{
			category: rankThreeOfAKind,
			values:   [5]int{groups[0].rank, groups[1].rank, groups[2].rank},
		}
	case groups[0].count == 2 && groups[1].count == 2:
		return handScore{
			category: rankTwoPair,
			values:   [5]int{groups[0].rank, groups[1].rank, groups[2].rank},
		}
	case groups[0].count == 2:
		return handScore{
			category: rankOnePair,
			values:   [5]int{groups[0].rank, groups[1].rank, groups[2].rank, groups[3].rank},
		}
	default:
		return handScore{category: rankHighCard, values: ranks}
	}
}

func detectStraightHigh(sortedDesc [5]int) int {
	isWheel := sortedDesc == [5]int{14, 5, 4, 3, 2}
	if isWheel {
		return 5
	}
	for i := 1; i < 5; i++ {
		if sortedDesc[i-1]-sortedDesc[i] != 1 {
			return 0
		}
	}
	return sortedDesc[0]
}
