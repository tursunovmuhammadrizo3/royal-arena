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

	if view.Phase == "attack" {
		return chooseBuraAttack(hand, view.TrumpSuit, mode)
	}
	if view.Phase == "defend" {
		attack := parseBuraCards(view.AttackCards, view.TrumpSuit)
		if len(attack) == 0 || len(hand) < len(attack) {
			return FallbackBuraMove(view)
		}
		return chooseBuraDefend(hand, attack, view.TrumpSuit, mode)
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

func chooseBuraAttack(hand []parsedBuraCard, trumpSuit string, mode SkillMode) (json.RawMessage, error) {
	bySuit := make(map[string][]parsedBuraCard)
	for _, c := range hand {
		bySuit[c.suit] = append(bySuit[c.suit], c)
	}

	if mode != SkillGiveback {
		for suit, cards := range bySuit {
			if len(cards) >= 2 && suit != trumpSuit {
				sort.Slice(cards, func(i, j int) bool {
					return cards[i].points > cards[j].points
				})
				limit := minInt(len(cards), 3)
				raws := make([]string, limit)
				for i := 0; i < limit; i++ {
					raws[i] = cards[i].raw
				}
				return json.Marshal(map[string]any{"action": "attack", "cards": raws})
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
		return hand[i].strength < hand[j].strength
	})

	return json.Marshal(map[string]any{
		"action": "attack",
		"cards":  []string{hand[0].raw},
	})
}

func chooseBuraDefend(hand []parsedBuraCard, attack []parsedBuraCard, trumpSuit string, mode SkillMode) (json.RawMessage, error) {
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
		trumpUsed := 0
		for _, c := range winning {
			if c.isTrump {
				trumpUsed++
			}
		}
		shouldTake := true
		if mode != SkillGiveback && trumpUsed > 0 && attackPoints < 10 && len(hand) > 1 {
			shouldTake = false
		}
		if mode == SkillGiveback && attackPoints < 11 {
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
			cCost := c.points + c.strength
			if c.isTrump {
				cCost += 100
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
	return def.suit == trumpSuit && atk.suit != trumpSuit
}

func parseBuraCards(raws []string, trumpSuit string) []parsedBuraCard {
	out := make([]parsedBuraCard, 0, len(raws))
	for _, raw := range raws {
		if len(raw) < 2 {
			continue
		}
		suit := strings.ToUpper(string(raw[len(raw)-1]))
		rank := strings.ToUpper(raw[:len(raw)-1])
		pts, str := buraRankStats(rank)
		out = append(out, parsedBuraCard{
			raw:      raw,
			suit:     suit,
			rank:     rank,
			points:   pts,
			strength: str,
			isTrump:  suit == strings.ToUpper(trumpSuit),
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
