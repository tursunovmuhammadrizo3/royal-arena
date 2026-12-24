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
	if view.CanDeclareBura {
		return json.Marshal(map[string]any{"action": "declare_bura"})
	}
	if view.OwnPoints >= 31 {
		return json.Marshal(map[string]any{"action": "declare_win"})
	}

	hand := parseBuraCards(view.Hand, view.TrumpSuit)
	if len(hand) == 0 {
		return json.Marshal(map[string]any{})
	}

	if view.Phase == "attack" {
		return chooseBuraAttack(hand, view.TrumpSuit, mode)
	}
	return chooseBuraDefend(hand, parseBuraCards(view.AttackCards, view.TrumpSuit), view.TrumpSuit, mode)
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
				raws := make([]string, len(cards))
				for i, c := range cards {
					raws[i] = c.raw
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

	sort.Slice(hand, func(i, j int) bool {
		if hand[i].isTrump != hand[j].isTrump {
			return !hand[i].isTrump
		}
		if hand[i].points != hand[j].points {
			return hand[i].points < hand[j].points
		}
		return hand[i].strength < hand[j].strength
	})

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

func findWinningBuraSubset(hand []parsedBuraCard, attack []parsedBuraCard, trumpSuit string) []parsedBuraCard {
	n := len(hand)
	need := len(attack)
	if need == 1 {
		var best []parsedBuraCard
		bestCost := 9999
		for _, c := range hand {
			if buraCardBeats(c, attack[0], trumpSuit) {
				cost := c.points + c.strength
				if c.isTrump {
					cost += 100
				}
				if cost < bestCost {
					bestCost = cost
					best = []parsedBuraCard{c}
				}
			}
		}
		return best
	}

	sortedAttack := append([]parsedBuraCard(nil), attack...)
	sort.Slice(sortedAttack, func(i, j int) bool {
		return sortedAttack[i].strength > sortedAttack[j].strength
	})

	used := make([]bool, n)
	chosen := make([]parsedBuraCard, 0, need)
	for _, atk := range sortedAttack {
		bestIdx := -1
		bestCost := 9999
		for i, c := range hand {
			if used[i] || !buraCardBeats(c, atk, trumpSuit) {
				continue
			}
			cost := c.points + c.strength
			if c.isTrump {
				cost += 100
			}
			if cost < bestCost {
				bestCost = cost
				bestIdx = i
			}
		}
		if bestIdx == -1 {
			return nil
		}
		used[bestIdx] = true
		chosen = append(chosen, hand[bestIdx])
	}
	return chosen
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
		suit := string(raw[len(raw)-1])
		rank := strings.ToUpper(raw[:len(raw)-1])
		pts, str := buraRankStats(rank)
		out = append(out, parsedBuraCard{
			raw:      raw,
			suit:     suit,
			rank:     rank,
			points:   pts,
			strength: str,
			isTrump:  suit == trumpSuit,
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
	default:
		return 0, 0
	}
}
