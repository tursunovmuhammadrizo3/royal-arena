package bura

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func mustCard(t *testing.T, code string) card {
	t.Helper()
	c, err := parseCard(code)
	if err != nil {
		t.Fatalf("parse card %s: %v", code, err)
	}
	return c
}

func actionJSON(t *testing.T, payload any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	return data
}

func newCustomGame(t *testing.T, p1Hand []string, p2Hand []string, deckCodes []string, trumpCode string) *Game {
	t.Helper()
	g := New().(*Game)
	g.players = [2]int64{1, 2}
	g.phase = phaseAttack
	g.currentTurn = 1
	g.attacker = 1
	g.trumpCard = mustCard(t, trumpCode)
	g.hands = map[int64][]card{1: {}, 2: {}}
	g.points = map[int64]int{1: 0, 2: 0}
	for _, code := range p1Hand {
		g.hands[1] = append(g.hands[1], mustCard(t, code))
	}
	for _, code := range p2Hand {
		g.hands[2] = append(g.hands[2], mustCard(t, code))
	}
	for _, code := range deckCodes {
		g.deck = append(g.deck, mustCard(t, code))
	}
	return g
}

func TestInitDeckAndDeal(t *testing.T) {
	g := New().(*Game)
	if err := g.Init([]int64{10, 20}); err != nil {
		t.Fatalf("init failed: %v", err)
	}
	if len(g.hands[10]) != 3 || len(g.hands[20]) != 3 {
		t.Fatalf("expected 3 cards per player, got %d and %d", len(g.hands[10]), len(g.hands[20]))
	}
	if len(g.deck) != 30 {
		t.Fatalf("expected 30 cards remaining in deck, got %d", len(g.deck))
	}
	if g.trumpCard.code != g.deck[len(g.deck)-1].code {
		t.Fatalf("expected trump card at bottom of deck")
	}

	seen := make(map[string]bool)
	for _, c := range append(append(append([]card{}, g.hands[10]...), g.hands[20]...), g.deck...) {
		if seen[c.code] {
			t.Fatalf("duplicate card %s in deck", c.code)
		}
		seen[c.code] = true
	}
	if len(seen) != 36 {
		t.Fatalf("expected 36 unique cards, got %d", len(seen))
	}
}

func TestBeatingStrengthOrderAndDrawOrder(t *testing.T) {
	g := newCustomGame(
		t,
		[]string{"9S", "AS", "6C"},
		[]string{"10S", "JH", "7C"},
		[]string{"KD", "QD", "AD", "6H"},
		"6H",
	)

	if _, err := g.ApplyMove(1, actionJSON(t, map[string]any{"action": "attack", "cards": []string{"9S", "6C"}})); !errors.Is(err, ErrSuitMismatch) {
		t.Fatalf("expected ErrSuitMismatch, got %v", err)
	}

	if _, err := g.ApplyMove(1, actionJSON(t, map[string]any{"action": "attack", "cards": []string{"9S", "AS"}})); err != nil {
		t.Fatalf("attack failed: %v", err)
	}
	if g.CurrentTurn() != 2 || g.phase != phaseDefend {
		t.Fatalf("expected defend phase on player 2")
	}

	if _, err := g.ApplyMove(2, actionJSON(t, map[string]any{"action": "defend", "cards": []string{"10S"}, "take": true})); !errors.Is(err, ErrCardCountMatch) {
		t.Fatalf("expected ErrCardCountMatch, got %v", err)
	}
	if _, err := g.ApplyMove(2, actionJSON(t, map[string]any{"action": "defend", "cards": []string{"10S", "7C"}, "take": true})); !errors.Is(err, ErrCannotBeatCards) {
		t.Fatalf("expected ErrCannotBeatCards, got %v", err)
	}

	res, err := g.ApplyMove(2, actionJSON(t, map[string]any{"action": "defend", "cards": []string{"JH", "10S"}, "take": true}))
	if err != nil {
		t.Fatalf("valid beating defense (permutation matched) failed: %v", err)
	}
	if res.Finished || g.CurrentTurn() != 2 || g.phase != phaseAttack {
		t.Fatalf("expected player 2 to win trick and attack next")
	}
	if g.points[2] != 23 {
		t.Fatalf("expected player 2 points 23 (0+11+10+2), got %d", g.points[2])
	}
	if len(g.hands[2]) != 3 || len(g.hands[1]) != 3 {
		t.Fatalf("expected both players drawn back up to 3 cards")
	}
	if g.hands[2][1].code != "KD" || g.hands[1][1].code != "QD" {
		t.Fatalf("expected trick winner to draw first, got p2=%v p1=%v", cardsToCodes(g.hands[2]), cardsToCodes(g.hands[1]))
	}
}

func TestDiscardFaceDownGivesPointsToAttacker(t *testing.T) {
	g := newCustomGame(
		t,
		[]string{"AS", "10S", "KS"},
		[]string{"6C", "7C", "8C"},
		[]string{"9D", "QD", "6H"},
		"6H",
	)

	if _, err := g.ApplyMove(1, actionJSON(t, map[string]any{"action": "attack", "cards": []string{"AS"}})); err != nil {
		t.Fatalf("attack failed: %v", err)
	}
	if _, err := g.ApplyMove(2, actionJSON(t, map[string]any{"action": "defend", "cards": []string{"6C"}, "take": false})); err != nil {
		t.Fatalf("discard failed: %v", err)
	}
	if g.points[1] != 11 || g.CurrentTurn() != 1 {
		t.Fatalf("expected attacker to gain 11 points and keep turn, got pts=%d turn=%d", g.points[1], g.CurrentTurn())
	}
}

func TestBuraWinDeclaration(t *testing.T) {
	g := newCustomGame(
		t,
		[]string{"6H", "7H", "AH"},
		[]string{"AS", "10S", "KS"},
		[]string{"9D", "QH"},
		"QH",
	)

	view := g.StateForPlayer(1).(PlayerView)
	if !view.CanDeclareBura {
		t.Fatalf("expected CanDeclareBura true for 3 trump cards")
	}

	res, err := g.ApplyMove(1, actionJSON(t, map[string]any{"action": "declare_win"}))
	if err != nil {
		t.Fatalf("bura declare_win failed: %v", err)
	}
	if !res.Finished || res.WinnerID != 1 || !res.WagerEligible {
		t.Fatalf("expected player 1 bura win, got %+v", res)
	}

	g2 := newCustomGame(
		t,
		[]string{"6H", "7H", "AH"},
		[]string{"AS", "10S", "KS"},
		[]string{"9D", "QH"},
		"QH",
	)
	res2, err := g2.ApplyMove(1, actionJSON(t, map[string]any{"action": "declare_bura"}))
	if err != nil {
		t.Fatalf("declare_bura failed: %v", err)
	}
	if !res2.Finished || res2.WinnerID != 1 || !res2.WagerEligible {
		t.Fatalf("expected player 1 win via declare_bura, got %+v", res2)
	}

	gBad := newCustomGame(
		t,
		[]string{"6H", "7H", "AS"},
		[]string{"10S", "KS", "QS"},
		[]string{"9D", "QH"},
		"QH",
	)
	if _, err := gBad.ApplyMove(1, actionJSON(t, map[string]any{"action": "declare_bura"})); !errors.Is(err, ErrNotBura) {
		t.Fatalf("expected ErrNotBura without 3 trumps, got %v", err)
	}
}

func TestFalse31LossAndValid31Win(t *testing.T) {
	gFalse := newCustomGame(
		t,
		[]string{"6S", "7C", "8D"},
		[]string{"9S", "10C", "AD"},
		[]string{"KH", "6H"},
		"6H",
	)
	gFalse.points[1] = 30
	resFalse, err := gFalse.ApplyMove(1, actionJSON(t, map[string]any{"action": "declare_win"}))
	if err != nil {
		t.Fatalf("false declare_win failed: %v", err)
	}
	if !resFalse.Finished || resFalse.WinnerID != 2 || resFalse.WagerEligible {
		t.Fatalf("expected immediate loss for false 31 declaration, got %+v", resFalse)
	}

	gWin := newCustomGame(
		t,
		[]string{"6S", "7C", "8D"},
		[]string{"9S", "10C", "AD"},
		[]string{"KH", "6H"},
		"6H",
	)
	gWin.points[1] = 31
	resWin, err := gWin.ApplyMove(1, actionJSON(t, map[string]any{"action": "declare_win"}))
	if err != nil {
		t.Fatalf("valid declare_win failed: %v", err)
	}
	if !resWin.Finished || resWin.WinnerID != 1 || !resWin.WagerEligible {
		t.Fatalf("expected win at 31 points, got %+v", resWin)
	}
}

func TestHiddenStateNeverLeaked(t *testing.T) {
	g := newCustomGame(
		t,
		[]string{"6S", "7S", "8S"},
		[]string{"AH", "KH", "QH"},
		[]string{"10D", "JD", "9C"},
		"9C",
	)
	g.points[2] = 17

	view := g.StateForPlayer(1).(PlayerView)
	rawView, err := json.Marshal(view)
	if err != nil {
		t.Fatalf("marshal player view: %v", err)
	}
	text := string(rawView)

	if view.OpponentCardCount != 3 || view.DeckCount != 3 {
		t.Fatalf("expected counts 3 and 3, got opp=%d deck=%d", view.OpponentCardCount, view.DeckCount)
	}
	for _, secret := range []string{"AH", "KH", "QH", "10D", "JD", "17", `"deck"`, `"hands"`, `"opponent_hand"`, `"opponent_points"`} {
		if strings.Contains(text, secret) {
			t.Fatalf("hidden value %s leaked in player 1 view: %s", secret, text)
		}
	}

	p2Raw, err := json.Marshal(g.StateForPlayer(2).(PlayerView))
	if err != nil {
		t.Fatalf("marshal player 2 view: %v", err)
	}
	for _, secret := range []string{"6S", "7S", "8S", "10D", "JD"} {
		if strings.Contains(string(p2Raw), secret) {
			t.Fatalf("hidden value %s leaked in player 2 view: %s", secret, string(p2Raw))
		}
	}

	specRaw, err := json.Marshal(g.StateForPlayer(999).(PlayerView))
	if err != nil {
		t.Fatalf("marshal spectator view: %v", err)
	}
	for _, secret := range []string{"6S", "7S", "8S", "AH", "KH", "QH", "10D", "JD"} {
		if strings.Contains(string(specRaw), secret) {
			t.Fatalf("hidden value %s leaked in spectator view: %s", secret, string(specRaw))
		}
	}

	serialized, err := g.Serialize()
	if err != nil {
		t.Fatalf("serialize failed: %v", err)
	}
	if !strings.Contains(string(serialized), "AH") || !strings.Contains(string(serialized), "10D") {
		t.Fatalf("expected full state in Serialize()")
	}
}
