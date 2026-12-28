package bots

import (
	"encoding/json"
	"sort"
	"strings"

	"pvp-platform/backend/internal/games/bura"
)

type parsedBuraCard struct {
	raw      string
	suit     string
	rank     string
	points   int
	strength int
	isTrump  bool
}

type buraCardCounter struct {
	seen         map[string]bool
	unseenTrumps int
	unseenPoints int
	trumpSuit    string
}

func buildBuraCardCounter(view bura.PlayerView) buraCardCounter {
	seen := make(map[string]bool, 36)
	trumpSuit := strings.ToUpper(strings.TrimSpace(view.TrumpSuit))
	add := func(raw string) {
		code := strings.ToUpper(strings.TrimSpace(raw))
		if code != "" {
			seen[code] = true
		}
	}
	for _, c := range view.PlayedCards {
		add(c)
	}
	for _, c := range view.Hand {
		add(c)
	}
	for _, c := range view.AttackCards {
		add(c)
	}

	unseenTrumps := 0
	unseenPoints := 0
	suits := [4]string{"S", "H", "D", "C"}
	ranks := [9]string{"6", "7", "8", "9", "J", "Q", "K", "10", "A"}
	for _, s := range suits {
		for _, r := range ranks {
			code := r + s
			if seen[code] {
				continue
			}
			pts, _ := buraRankStats(r)
			unseenPoints += pts
			if s == trumpSuit {
				unseenTrumps++
			}
		}
	}
	return buraCardCounter{
		seen:         seen,
		unseenTrumps: unseenTrumps,
		unseenPoints: unseenPoints,
		trumpSuit:    trumpSuit,
	}
}

func (cc buraCardCounter) isBossCard(c parsedBuraCard) bool {
	ranks := [9]string{"6", "7", "8", "9", "J", "Q", "K", "10", "A"}
	for i := c.strength + 1; i < len(ranks); i++ {
		if !cc.seen[ranks[i]+c.suit] {
			return false
		}
	}
	return true
}

func ChooseBuraMove(view bura.PlayerView, mode SkillMode) (json.RawMessage, error) {
	if view.Phase == "attack" {
		if view.CanDeclareBura {
			return json.Marshal(map[string]any{"action": "declare_bura"})
		}
		if view.OwnPoints >= 31 {
			return json.Marshal(map[string]any{"action": "declare_win"})
		}
	}

	hand := parseBuraCards(view.Hand, view.TrumpSuit)
	if len(hand) == 0 {
		return FallbackBuraMove(view)
	}
	counter := buildBuraCardCounter(view)

	if view.Phase == "attack" {
		return chooseBuraAttack(hand, view.TrumpSuit, view.DeckCount, counter, mode)
	}
	if view.Phase == "defend" {
		attack := parseBuraCards(view.AttackCards, view.TrumpSuit)
		if len(attack) == 0 || len(hand) < len(attack) {
			return FallbackBuraMove(view)
		}
		return chooseBuraDefend(hand, attack, view.TrumpSuit, view.OwnPoints, view.DeckCount, counter, mode)
	}
	return FallbackBuraMove(view)
}

func FallbackBuraMove(view bura.PlayerView) (json.RawMessage, error) {
	if view.Phase == "attack" {
		if view.CanDeclareBura {
			return json.Marshal(map[string]any{"action": "declare_bura"})
		}
		if view.OwnPoints >= 31 {
			return json.Marshal(map[string]any{"action": "declare_win"})
		}
		if len(view.Hand) > 0 {
			hand := parseBuraCards(view.Hand, view.TrumpSuit)
			if len(hand) > 0 {
				sortLowestBuraCards(hand)
				return json.Marshal(map[string]any{
					"action": "attack",
					"cards":  []string{hand[0].raw},
				})
			}
			return json.Marshal(map[string]any{
				"action": "attack",
				"cards":  []string{view.Hand[0]},
			})
		}
		return json.Marshal(map[string]any{})
	}
	if view.Phase == "defend" && len(view.AttackCards) > 0 && len(view.Hand) >= len(view.AttackCards) {
		hand := parseBuraCards(view.Hand, view.TrumpSuit)
		sortLowestBuraCards(hand)
		need := len(view.AttackCards)
		throw := make([]string, need)
		for i := 0; i < need; i++ {
			throw[i] = hand[i].raw
		}
		return json.Marshal(map[string]any{
			"action": "defend",
			"cards":  throw,
			"take":   false,
		})
	}
	return json.Marshal(map[string]any{})
}

func chooseBuraAttack(hand []parsedBuraCard, trumpSuit string, deckCount int, counter buraCardCounter, mode SkillMode) (json.RawMessage, error) {
	upperTrump := strings.ToUpper(strings.TrimSpace(trumpSuit))
	bySuit := make(map[string][]parsedBuraCard)
	for _, c := range hand {
		bySuit[c.suit] = append(bySuit[c.suit], c)
	}

	if mode != SkillGiveback {
		trumps := bySuit[upperTrump]
		if len(trumps) >= 2 {
			sort.Slice(trumps, func(i, j int) bool {
				return trumps[i].points > trumps[j].points
			})
			limit := minInt(len(trumps), 3)
			raws := make([]string, limit)
			for i := 0; i < limit; i++ {
				raws[i] = trumps[i].raw
			}
			return json.Marshal(map[string]any{"action": "attack", "cards": raws})
		}

		var bestGroup []parsedBuraCard
		bestGroupScore := -1
		for suit, cards := range bySuit {
			if suit == upperTrump || len(cards) < 2 {
				continue
			}
			groupPts := 0
			for _, c := range cards {
				groupPts += c.points
			}
			score := len(cards)*20 + groupPts
			if counter.unseenTrumps <= 3 || deckCount == 0 {
				score += 15
			}
			if score > bestGroupScore {
				bestGroupScore = score
				bestGroup = cards
			}
		}
		if len(bestGroup) >= 2 {
			sort.Slice(bestGroup, func(i, j int) bool {
				return bestGroup[i].points > bestGroup[j].points
			})
			limit := minInt(len(bestGroup), 3)
			raws := make([]string, limit)
			for i := 0; i < limit; i++ {
				raws[i] = bestGroup[i].raw
			}
			return json.Marshal(map[string]any{"action": "attack", "cards": raws})
		}

		if counter.unseenTrumps == 0 || deckCount == 0 {
			for _, c := range hand {
				if !c.isTrump && c.points >= 10 && counter.isBossCard(c) {
					return json.Marshal(map[string]any{"action": "attack", "cards": []string{c.raw}})
				}
			}
		}
	}

	sort.Slice(hand, func(i, j int) bool {
		if hand[i].isTrump != hand[j].isTrump {
			return !hand[i].isTrump
		}
		if mode == SkillGiveback {
			return hand[i].points > hand[j].points
		}
		if hand[i].points != hand[j].points {
			return hand[i].points < hand[j].points
		}
		return hand[i].strength < hand[j].strength
	})

	return json.Marshal(map[string]any{
		"action": "attack",
		"cards":  []string{hand[0].raw},
	})
}

func chooseBuraDefend(hand []parsedBuraCard, attack []parsedBuraCard, trumpSuit string, ownPoints int, deckCount int, counter buraCardCounter, mode SkillMode) (json.RawMessage, error) {
	need := len(attack)
	if need == 0 || len(hand) < need {
		return json.Marshal(map[string]any{})
	}

	attackPoints := 0
	for _, c := range attack {
		attackPoints += c.points
	}

	winning := findWinningBuraSubset(hand, attack, trumpSuit)
	if len(winning) == need {
		winPoints := 0
		trumpUsed := 0
		highTrumpUsed := false
		for _, c := range winning {
			winPoints += c.points
			if c.isTrump {
				trumpUsed++
				if c.rank == "A" || c.rank == "10" || c.rank == "K" {
					highTrumpUsed = true
				}
			}
		}
		totalTrickPoints := attackPoints + winPoints
		winsGameNow := ownPoints+totalTrickPoints >= 31

		shouldTake := true
		if mode != SkillGiveback && !winsGameNow && trumpUsed > 0 {
			if highTrumpUsed && attackPoints < 10 && deckCount > 0 {
				shouldTake = false
			} else if !highTrumpUsed && attackPoints < 4 && deckCount > 2 && counter.unseenTrumps >= 2 {
				shouldTake = false
			} else if len(hand) > need && attackPoints == 0 && deckCount > 0 {
				shouldTake = false
			}
		}
		if mode == SkillGiveback && !winsGameNow && attackPoints < 11 {
			roll, _ := cryptoRoll(100)
			if roll < 55 {
				shouldTake = false
			}
		}
		if shouldTake {
			raws := make([]string, len(winning))
			for i, c := range winning {
				raws[i] = c.raw
			}
			return json.Marshal(map[string]any{
				"action": "defend",
				"cards":  raws,
				"take":   true,
			})
		}
	}

	sortLowestBuraCards(hand)
	throw := make([]string, need)
	for i := 0; i < need; i++ {
		throw[i] = hand[i].raw
	}
	return json.Marshal(map[string]any{
		"action": "defend",
		"cards":  throw,
		"take":   false,
	})
}

func sortLowestBuraCards(hand []parsedBuraCard) {
	sort.Slice(hand, func(i, j int) bool {
		if hand[i].isTrump != hand[j].isTrump {
			return !hand[i].isTrump
		}
		if hand[i].points != hand[j].points {
			return hand[i].points < hand[j].points
		}
		return hand[i].strength < hand[j].strength
	})
}

func findWinningBuraSubset(hand []parsedBuraCard, attack []parsedBuraCard, trumpSuit string) []parsedBuraCard {
	n := len(hand)
	need := len(attack)
	if need == 0 || n < need {
		return nil
	}

	used := make([]bool, n)
	current := make([]parsedBuraCard, need)
	var best []parsedBuraCard
	bestCost := 999999

	var search func(atkIdx int, cost int)
	search = func(atkIdx int, cost int) {
		if cost >= bestCost {
			return
		}
		if atkIdx == need {
			bestCost = cost
			best = append([]parsedBuraCard(nil), current...)
			return
		}
		for i, c := range hand {
			if used[i] || !buraCardBeats(c, attack[atkIdx], trumpSuit) {
				continue
			}
			cCost := c.points*2 + c.strength
			if c.isTrump {
				cCost += 120
				if c.rank == "A" || c.rank == "10" {
					cCost += 100
				} else if c.rank == "K" {
					cCost += 50
				}
			}
			used[i] = true
			current[atkIdx] = c
			search(atkIdx+1, cost+cCost)
			used[i] = false
		}
	}
	search(0, 0)
	return best
}

func buraCardBeats(def parsedBuraCard, atk parsedBuraCard, trumpSuit string) bool {
	if def.suit == atk.suit {
		return def.strength > atk.strength
	}
	return def.suit == strings.ToUpper(trumpSuit) && atk.suit != strings.ToUpper(trumpSuit)
}

func parseBuraCards(raws []string, trumpSuit string) []parsedBuraCard {
	out := make([]parsedBuraCard, 0, len(raws))
	upperTrump := strings.ToUpper(strings.TrimSpace(trumpSuit))
	for _, raw := range raws {
		clean := strings.TrimSpace(raw)
		if len(clean) < 2 {
			continue
		}
		suit := strings.ToUpper(string(clean[len(clean)-1]))
		rank := strings.ToUpper(clean[:len(clean)-1])
		pts, str := buraRankStats(rank)
		out = append(out, parsedBuraCard{
			raw:      clean,
			suit:     suit,
			rank:     rank,
			points:   pts,
			strength: str,
			isTrump:  suit == upperTrump,
		})
	}
	return out
}

func buraRankStats(rank string) (int, int) {
	switch rank {
	case "A":
		return 11, 8
	case "10":
		return 10, 7
	case "K":
		return 4, 6
	case "Q":
		return 3, 5
	case "J":
		return 2, 4
	case "9":
		return 0, 3
	case "8":
		return 0, 2
	case "7":
		return 0, 1
	case "6":
		return 0, 0
	default:
		return 0, 0
	}
}
