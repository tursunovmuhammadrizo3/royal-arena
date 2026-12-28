package poker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/config"
)

func parseTestCard(t *testing.T, code string) card {
	t.Helper()
	suit := code[len(code)-1:]
	rankLabel := code[:len(code)-1]
	for _, r := range ranks {
		if r.label == rankLabel {
			return card{code: code, suit: suit, rankVal: r.value}
		}
	}
	t.Fatalf("invalid test card %s", code)
	return card{}
}

func parseTestCards(t *testing.T, codes ...string) []card {
	t.Helper()
	out := make([]card, len(codes))
	for i, code := range codes {
		out[i] = parseTestCard(t, code)
	}
	return out
}

func actionJSON(action string, amount int) json.RawMessage {
	data, _ := json.Marshal(movePayload{Action: action, Amount: amount})
	return data
}

func TestHandEvaluatorRankingsAndKickers(t *testing.T) {
	hands := []struct {
		name     string
		cards    []string
		category int
	}{
		{"royal_flush", []string{"AS", "KS", "QS", "JS", "10S", "2D", "3C"}, rankRoyalFlush},
		{"straight_flush", []string{"9H", "8H", "7H", "6H", "5H", "AD", "KC"}, rankStraightFlush},
		{"wheel_straight_flush", []string{"AD", "2D", "3D", "4D", "5D", "KS", "QC"}, rankStraightFlush},
		{"four_of_a_kind", []string{"KH", "KD", "KS", "KC", "9S", "2D", "3C"}, rankFourOfAKind},
		{"full_house", []string{"QH", "QD", "QS", "7C", "7H", "7D", "2S"}, rankFullHouse},
		{"flush", []string{"AS", "JS", "8S", "4S", "2S", "KH", "QD"}, rankFlush},
		{"straight", []string{"10H", "9D", "8S", "7C", "6H", "2D", "2S"}, rankStraight},
		{"wheel_straight", []string{"AS", "2D", "3H", "4C", "5S", "KD", "9H"}, rankStraight},
		{"three_of_a_kind", []string{"8S", "8D", "8C", "AH", "KD", "4S", "2C"}, rankThreeOfAKind},
		{"two_pair", []string{"JS", "JD", "5H", "5C", "AS", "3D", "2H"}, rankTwoPair},
		{"one_pair", []string{"9S", "9D", "AH", "KC", "7S", "4D", "2H"}, rankOnePair},
		{"high_card", []string{"AS", "KD", "JH", "8C", "5S", "3D", "2H"}, rankHighCard},
	}

	prev := handScore{category: 100}
	for _, tc := range hands {
		score := evaluateBestHand(parseTestCards(t, tc.cards...))
		if score.category != tc.category {
			t.Fatalf("%s: expected category %d, got %d (%+v)", tc.name, tc.category, score.category, score)
		}
		if prev.category != 100 && tc.name != "wheel_straight_flush" && tc.name != "wheel_straight" {
			if compareScores(prev, score) <= 0 {
				t.Fatalf("expected previous hand stronger than %s: prev=%+v cur=%+v", tc.name, prev, score)
			}
		}
		prev = score
	}

	kickerHigh := evaluateBestHand(parseTestCards(t, "AS", "AD", "KH", "9C", "5S", "3D", "2H"))
	kickerLow := evaluateBestHand(parseTestCards(t, "AC", "AH", "QH", "9D", "5C", "3S", "2D"))
	if compareScores(kickerHigh, kickerLow) <= 0 {
		t.Fatalf("expected K kicker to beat Q kicker")
	}

	wheelSF := evaluateBestHand(parseTestCards(t, "AD", "2D", "3D", "4D", "5D", "9S", "JC"))
	sixSF := evaluateBestHand(parseTestCards(t, "2D", "3D", "4D", "5D", "6D", "AS", "JC"))
	if compareScores(sixSF, wheelSF) <= 0 {
		t.Fatalf("expected 6-high straight flush to beat wheel straight flush")
	}
}

func TestBlindsDoubleEveryTenHands(t *testing.T) {
	cases := []struct {
		hand int
		sb   int
		bb   int
	}{
		{1, 10, 20},
		{10, 10, 20},
		{11, 20, 40},
		{20, 20, 40},
		{21, 40, 80},
	}
	for _, tc := range cases {
		sb, bb := blindsForHand(tc.hand)
		if sb != tc.sb || bb != tc.bb {
			t.Fatalf("hand %d: expected %d/%d, got %d/%d", tc.hand, tc.sb, tc.bb, sb, bb)
		}
	}
}

func TestAllInShowdownAndMatchFinish(t *testing.T) {
	g := New().(*Game)
	g.players = [2]int64{10, 20}
	g.dealerIdx = 0
	g.handNumber = 1
	g.smallBlind = 10
	g.bigBlind = 20
	g.street = streetPreflop
	g.chips = [2]int{990, 980}
	g.handBet = [2]int{10, 20}
	g.streetBet = [2]int{10, 20}
	g.currentBet = 20
	g.minRaise = 20
	g.currentTurn = 10
	g.holeCards = [2][2]card{
		{parseTestCard(t, "AS"), parseTestCard(t, "AH")},
		{parseTestCard(t, "KS"), parseTestCard(t, "KH")},
	}
	g.deck = parseTestCards(t, "2C", "7D", "9S", "3H", "4C")

	res, err := g.ApplyMove(10, actionJSON("all_in", 0))
	if err != nil || res.Finished {
		t.Fatalf("player 10 all_in failed: res=%+v err=%v", res, err)
	}

	if _, err := g.ApplyMove(20, actionJSON("check", 0)); !errors.Is(err, ErrCannotCheck) {
		t.Fatalf("expected ErrCannotCheck facing all_in, got %v", err)
	}

	res, err = g.ApplyMove(20, actionJSON("call", 0))
	if err != nil {
		t.Fatalf("player 20 call failed: %v", err)
	}
	if !res.Finished || res.WinnerID != 10 || !res.WagerEligible {
		t.Fatalf("expected player 10 win at showdown, got %+v", res)
	}
	if g.chips[0] != 2000 || g.chips[1] != 0 {
		t.Fatalf("expected final stacks 2000/0, got %d/%d", g.chips[0], g.chips[1])
	}

	view := g.StateForPlayer(10).(PlayerView)
	if len(view.OpponentHoleCards) != 2 || view.OpponentHoleCards[0] != "KS" {
		t.Fatalf("expected opponent hole cards revealed at showdown, got %v", view.OpponentHoleCards)
	}
}

func TestSplitPotAndFoldWin(t *testing.T) {
	g := New().(*Game)
	g.players = [2]int64{1, 2}
	g.dealerIdx = 0
	g.handNumber = 1
	g.smallBlind = 10
	g.bigBlind = 20
	g.street = streetPreflop
	g.chips = [2]int{990, 980}
	g.handBet = [2]int{10, 20}
	g.streetBet = [2]int{10, 20}
	g.currentBet = 20
	g.minRaise = 20
	g.currentTurn = 1
	g.holeCards = [2][2]card{
		{parseTestCard(t, "2S"), parseTestCard(t, "3D")},
		{parseTestCard(t, "2H"), parseTestCard(t, "3C")},
	}
	g.deck = parseTestCards(t, "AS", "KS", "QS", "JS", "10S")

	if _, err := g.ApplyMove(1, actionJSON("all_in", 0)); err != nil {
		t.Fatalf("all_in failed: %v", err)
	}
	res, err := g.ApplyMove(2, actionJSON("call", 0))
	if err != nil {
		t.Fatalf("call failed: %v", err)
	}
	if res.Finished {
		t.Fatalf("expected match to continue after split pot")
	}
	if g.chips[0]+g.chips[1]+g.totalPot() != 2000 {
		t.Fatalf("chips not conserved after split pot")
	}
	if g.lastShowdown == nil || !g.lastShowdown.IsSplitPot {
		t.Fatalf("expected split pot recorded in last_showdown, got %+v", g.lastShowdown)
	}

	gFold := New().(*Game)
	if err := gFold.Init([]int64{1, 2}); err != nil {
		t.Fatalf("init failed: %v", err)
	}
	if _, err := gFold.ApplyMove(1, actionJSON("raise", 60)); err != nil {
		t.Fatalf("raise to 60 failed: %v", err)
	}
	resFold, err := gFold.ApplyMove(2, actionJSON("fold", 0))
	if err != nil || resFold.Finished {
		t.Fatalf("fold failed: res=%+v err=%v", resFold, err)
	}
	if gFold.lastShowdown != nil {
		t.Fatalf("expected no showdown reveal after fold")
	}
	if gFold.chips[0]+gFold.chips[1]+gFold.totalPot() != 2000 {
		t.Fatalf("chips not conserved after fold")
	}
}

func TestHiddenHoleCardsAndDeckNotLeaked(t *testing.T) {
	g := New().(*Game)
	g.players = [2]int64{1, 2}
	g.dealerIdx = 0
	g.handNumber = 1
	g.smallBlind = 10
	g.bigBlind = 20
	g.street = streetPreflop
	g.chips = [2]int{990, 980}
	g.handBet = [2]int{10, 20}
	g.streetBet = [2]int{10, 20}
	g.currentBet = 20
	g.minRaise = 20
	g.currentTurn = 1
	g.holeCards = [2][2]card{
		{parseTestCard(t, "2C"), parseTestCard(t, "3D")},
		{parseTestCard(t, "AS"), parseTestCard(t, "KH")},
	}
	g.deck = parseTestCards(t, "QD", "JC", "10S")

	view := g.StateForPlayer(1).(PlayerView)
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatalf("marshal view: %v", err)
	}
	text := string(raw)

	for _, secret := range []string{"AS", "KH", "QD", "JC", "10S"} {
		if strings.Contains(text, secret) {
			t.Fatalf("secret card %s leaked in player 1 view: %s", secret, text)
		}
	}
	if len(view.OpponentHoleCards) != 0 {
		t.Fatalf("expected empty opponent_hole_cards before showdown")
	}

	serialized, err := g.Serialize()
	if err != nil {
		t.Fatalf("serialize failed: %v", err)
	}
	if !strings.Contains(string(serialized), "AS") || !strings.Contains(string(serialized), "QD") {
		t.Fatalf("expected full state inside Serialize()")
	}
}

func dec(raw string) decimal.Decimal {
	return decimal.RequireFromString(raw)
}

func ringActionJSON(action string, amount string) json.RawMessage {
	req := ActionPayload{Action: action}
	if amount != "" {
		d := dec(amount)
		req.Amount = &d
	}
	data, _ := json.Marshal(req)
	return data
}

func newTestRingTable(maxSeats int, sb string, bb string, minBuy string, maxBuy string, rakePct string, rakeCap string) *table {
	return newTable(TableConfig{
		ID:              1,
		Name:            "Test Ring",
		MaxSeats:        maxSeats,
		SmallBlind:      dec(sb),
		BigBlind:        dec(bb),
		MinBuyIn:        dec(minBuy),
		MaxBuyIn:        dec(maxBuy),
		RakePct:         dec(rakePct),
		RakeCap:         dec(rakeCap),
		TurnSeconds:     20,
		TimeBankSeconds: 30,
		IsActive:        true,
	})
}

func seatPlayer(t *table, seatIdx int, userID int64, stack string, isBot bool) {
	d := dec(stack)
	t.seats[seatIdx] = &seatState{
		index:             seatIdx,
		userID:            userID,
		username:          "u",
		displayName:       "u",
		isBot:             isBot,
		lockedBuyIn:       d,
		stack:             d,
		timeBankRemaining: time.Duration(t.cfg.TimeBankSeconds) * time.Second,
	}
}

type noopBroadcaster struct {
	mu   sync.Mutex
	msgs map[int64][]any
}

func newNoopBroadcaster() *noopBroadcaster {
	return &noopBroadcaster{msgs: make(map[int64][]any)}
}

func (b *noopBroadcaster) SendToUser(userID int64, payload any) {
	b.mu.Lock()
	b.msgs[userID] = append(b.msgs[userID], payload)
	b.mu.Unlock()
}

func TestDeckShuffleAndSHA256Commitment(t *testing.T) {
	deck, seed, hash, err := newShuffledDeckWithCommitment()
	if err != nil {
		t.Fatalf("newShuffledDeckWithCommitment: %v", err)
	}
	if len(deck) != 52 {
		t.Fatalf("expected 52 cards, got %d", len(deck))
	}
	seen := make(map[string]bool, 52)
	for _, c := range deck {
		if seen[c.code] {
			t.Fatalf("duplicate card %s", c.code)
		}
		seen[c.code] = true
		parsed, ok := parseCardCode(c.code)
		if !ok || parsed.code != c.code || parsed.rankVal != c.rankVal || parsed.suit != c.suit {
			t.Fatalf("parseCardCode mismatch for %+v", c)
		}
	}
	sum := sha256.Sum256([]byte(seed))
	if hex.EncodeToString(sum[:]) != hash {
		t.Fatalf("rng_seed_hash mismatch")
	}
}

func TestHandRankLabelsUZ(t *testing.T) {
	cases := []struct {
		cards []string
		want  string
	}{
		{[]string{"AS", "KS", "QS", "JS", "10S", "2D", "3C"}, "Royal-flesh"},
		{[]string{"9H", "8H", "7H", "6H", "5H", "AD", "KC"}, "Strit-flesh"},
		{[]string{"KH", "KD", "KS", "KC", "9S", "2D", "3C"}, "Kare"},
		{[]string{"QH", "QD", "QS", "7C", "7H", "2D", "3S"}, "Full-xaus"},
		{[]string{"AS", "JS", "8S", "4S", "2S", "KH", "QD"}, "Flesh"},
		{[]string{"AS", "2D", "3H", "4C", "5S", "KD", "9H"}, "Strit"},
		{[]string{"8S", "8D", "8C", "AH", "KD", "4S", "2C"}, "Set"},
		{[]string{"JS", "JD", "5H", "5C", "AS", "3D", "2H"}, "Ikki juft"},
		{[]string{"9S", "9D", "AH", "KC", "7S", "4D", "2H"}, "Juftlik"},
		{[]string{"AS", "KD", "JH", "8C", "5S", "3D", "2H"}, "Yuqori karta"},
		{[]string{"AH", "AD"}, "Juftlik"},
		{[]string{"AH", "KD"}, "Yuqori karta"},
	}

	for _, tc := range cases {
		got := HandRankLabelUZ(tc.cards)
		if got != tc.want {
			t.Fatalf("cards %v: expected %q, got %q", tc.cards, tc.want, got)
		}
	}
}

func TestThreeWayMainAndSidePotsWithUncalledExcess(t *testing.T) {
	contribs := []potContribution{
		{seatIndex: 0, userID: 1, amount: dec("1.0"), folded: false},
		{seatIndex: 1, userID: 2, amount: dec("3.0"), folded: false},
		{seatIndex: 2, userID: 3, amount: dec("5.0"), folded: false},
	}

	refundSeat, refunded := refundUncalledExcess(contribs)
	if refundSeat != 2 || !refunded.Equal(dec("2.0")) {
		t.Fatalf("expected seat 2 refunded 2.0, got seat=%d refunded=%s", refundSeat, refunded)
	}

	pots := buildPots(contribs)
	if len(pots) != 2 {
		t.Fatalf("expected 2 pots (main + side 1), got %d (%+v)", len(pots), pots)
	}
	if !pots[0].amount.Equal(dec("3.0")) || len(pots[0].eligibleSeats) != 3 {
		t.Fatalf("unexpected main pot: %+v", pots[0])
	}
	if !pots[1].amount.Equal(dec("4.0")) || len(pots[1].eligibleSeats) != 2 {
		t.Fatalf("unexpected side pot: %+v", pots[1])
	}
	if pots[0].label != "Asosiy bank" || pots[1].label != "Yon bank 1" {
		t.Fatalf("unexpected pot labels: %q, %q", pots[0].label, pots[1].label)
	}

	totalPot := totalContributionPot(contribs)
	rake := calculateRake(totalPot, dec("5.0"), dec("0.50"), true)
	if !rake.Equal(dec("0.35")) {
		t.Fatalf("expected rake 0.35, got %s", rake)
	}
	potRakes := distributeRakeAcrossPots(pots, rake)
	sumRake := decimal.Zero
	for _, r := range potRakes {
		sumRake = sumRake.Add(r)
	}
	if !sumRake.Equal(rake) {
		t.Fatalf("distributed rake %s does not equal total rake %s", sumRake, rake)
	}
}

func TestSplitPotOddNanoTONGoesLeftOfDealer(t *testing.T) {
	payouts := splitPotAmount(dec("0.000000005"), []int{0, 2, 4}, 1, 5)
	if !payouts[2].Equal(dec("0.000000002")) || !payouts[4].Equal(dec("0.000000002")) || !payouts[0].Equal(dec("0.000000001")) {
		t.Fatalf("unexpected odd-chip split left of dealer 1: %+v", payouts)
	}
}

func TestNoFlopNoDropAndRakeCap(t *testing.T) {
	preflopRake := calculateRake(dec("100.0"), dec("5.0"), dec("2.0"), false)
	if !preflopRake.Equal(decimal.Zero) {
		t.Fatalf("expected 0 preflop rake, got %s", preflopRake)
	}

	uncapped := calculateRake(dec("10.0"), dec("5.0"), dec("2.0"), true)
	if !uncapped.Equal(dec("0.50")) {
		t.Fatalf("expected 0.50 rake, got %s", uncapped)
	}

	capped := calculateRake(dec("100.0"), dec("5.0"), dec("2.0"), true)
	if !capped.Equal(dec("2.0")) {
		t.Fatalf("expected capped 2.0 rake, got %s", capped)
	}
}

func TestThreeWayAllInShowdownStackConservation(t *testing.T) {
	tbl := newTestRingTable(5, "0.05", "0.10", "1.0", "10.0", "5.00", "0.50")
	seatPlayer(tbl, 0, 101, "1.00", false)
	seatPlayer(tbl, 1, 102, "3.00", false)
	seatPlayer(tbl, 2, 103, "5.00", false)

	deck := parseCardCodes([]string{
		"KS", "2D", "AS",
		"KH", "3C", "AH",
		"4S", "7H", "9D", "JC", "QD",
	})

	now := time.Now()
	out := tbl.startHandWithDeckLocked(deck, "seed", "hash", now)
	if out.nextTurnUserID != 101 {
		t.Fatalf("expected UTG/BTN seat 0 (user 101) first preflop, got %d", out.nextTurnUserID)
	}

	out, err := tbl.applyActionLocked(101, ringActionJSON("all_in", ""), now, defaultTimeBankAdd)
	if err != nil || out.completed != nil {
		t.Fatalf("seat 0 all_in failed: out=%+v err=%v", out, err)
	}
	out, err = tbl.applyActionLocked(102, ringActionJSON("all_in", ""), now, defaultTimeBankAdd)
	if err != nil || out.completed != nil {
		t.Fatalf("seat 1 all_in failed: out=%+v err=%v", out, err)
	}
	out, err = tbl.applyActionLocked(103, ringActionJSON("call", ""), now, defaultTimeBankAdd)
	if err != nil || out.completed == nil {
		t.Fatalf("seat 2 call should trigger runout showdown: out=%+v err=%v", out, err)
	}

	ch := out.completed
	if !ch.flopDealt || !ch.isShowdown {
		t.Fatalf("expected flop dealt showdown, got %+v", ch)
	}
	if !ch.potTotal.Equal(dec("7.00")) {
		t.Fatalf("expected pot_total 7.00, got %s", ch.potTotal)
	}
	if !ch.rakeAmount.Equal(dec("0.35")) {
		t.Fatalf("expected rake 0.35, got %s", ch.rakeAmount)
	}

	totalFinal := tbl.seats[0].stack.Add(tbl.seats[1].stack).Add(tbl.seats[2].stack)
	if !totalFinal.Add(ch.rakeAmount).Equal(dec("9.00")) {
		t.Fatalf("stacks not conserved: final=%s rake=%s", totalFinal, ch.rakeAmount)
	}
	if !tbl.seats[2].stack.Equal(dec("2.00")) {
		t.Fatalf("expected seat 2 to keep uncontested 2.00, got %s", tbl.seats[2].stack)
	}
	if !tbl.seats[0].stack.GreaterThan(decimal.Zero) || !tbl.seats[1].stack.GreaterThan(decimal.Zero) {
		t.Fatalf("expected seat 0 to win main pot and seat 1 to win side pot: s0=%s s1=%s", tbl.seats[0].stack, tbl.seats[1].stack)
	}
}

func TestFiveMaxAndNineMaxDealerRotationAndHeadsUp(t *testing.T) {
	for _, maxSeats := range []int{5, 9} {
		tbl := newTestRingTable(maxSeats, "0.05", "0.10", "1.0", "10.0", "5.00", "0.50")
		for i := range maxSeats {
			seatPlayer(tbl, i, int64(i+1), "5.00", false)
		}

		now := time.Now()
		for hand := range maxSeats {
			out, err := tbl.startHandLocked(now)
			if err != nil {
				t.Fatalf("%d-max hand %d start failed: %v", maxSeats, hand, err)
			}
			wantDealer := hand
			wantSB := (hand + 1) % maxSeats
			wantBB := (hand + 2) % maxSeats
			wantUTG := (hand + 3) % maxSeats
			if tbl.dealerSeat != wantDealer || tbl.sbSeat != wantSB || tbl.bbSeat != wantBB || tbl.actionSeat != wantUTG {
				t.Fatalf("%d-max hand %d: got D=%d SB=%d BB=%d ACT=%d, want D=%d SB=%d BB=%d ACT=%d",
					maxSeats, hand, tbl.dealerSeat, tbl.sbSeat, tbl.bbSeat, tbl.actionSeat,
					wantDealer, wantSB, wantBB, wantUTG)
			}
			if out.nextTurnUserID != int64(wantUTG+1) {
				t.Fatalf("%d-max hand %d: unexpected nextTurnUserID %d", maxSeats, hand, out.nextTurnUserID)
			}

			for range maxSeats - 1 {
				actor := tbl.seats[tbl.actionSeat].userID
				out, err = tbl.applyActionLocked(actor, ringActionJSON("fold", ""), now, defaultTimeBankAdd)
				if err != nil {
					t.Fatalf("%d-max hand %d fold by %d failed: %v", maxSeats, hand, actor, err)
				}
			}
			if out.completed == nil {
				t.Fatalf("%d-max hand %d expected fold completion", maxSeats, hand)
			}
			if !out.completed.rakeAmount.Equal(decimal.Zero) {
				t.Fatalf("expected 0 preflop rake, got %s", out.completed.rakeAmount)
			}
			tbl.settling = false
		}
	}

	hu := newTestRingTable(5, "0.05", "0.10", "1.0", "10.0", "5.00", "0.50")
	seatPlayer(hu, 1, 10, "5.00", false)
	seatPlayer(hu, 4, 20, "5.00", false)

	now := time.Now()
	out, err := hu.startHandLocked(now)
	if err != nil {
		t.Fatalf("heads-up start failed: %v", err)
	}
	if hu.dealerSeat != 1 || hu.sbSeat != 1 || hu.bbSeat != 4 || out.nextTurnUserID != 10 {
		t.Fatalf("heads-up preflop mismatch: D=%d SB=%d BB=%d ACT=%d turn=%d", hu.dealerSeat, hu.sbSeat, hu.bbSeat, hu.actionSeat, out.nextTurnUserID)
	}
	if _, err := hu.applyActionLocked(10, ringActionJSON("call", ""), now, defaultTimeBankAdd); err != nil {
		t.Fatalf("hu sb call failed: %v", err)
	}
	if _, err := hu.applyActionLocked(20, ringActionJSON("check", ""), now, defaultTimeBankAdd); err != nil {
		t.Fatalf("hu bb check failed: %v", err)
	}
	if hu.street != streetFlop || hu.actionSeat != 4 {
		t.Fatalf("expected heads-up flop with BB seat 4 acting first, got street=%s actionSeat=%d", hu.street, hu.actionSeat)
	}
}

func TestShortAllInDoesNotReopenRaise(t *testing.T) {
	tbl := newTestRingTable(5, "0.05", "0.10", "1.0", "10.0", "5.00", "0.50")
	seatPlayer(tbl, 0, 1, "5.00", false)
	seatPlayer(tbl, 1, 2, "5.00", false)
	seatPlayer(tbl, 2, 3, "0.35", false)

	now := time.Now()
	if _, err := tbl.startHandLocked(now); err != nil {
		t.Fatalf("start hand: %v", err)
	}
	if _, err := tbl.applyActionLocked(1, ringActionJSON("raise", "0.30"), now, defaultTimeBankAdd); err != nil {
		t.Fatalf("seat 0 raise to 0.30 failed: %v", err)
	}
	if _, err := tbl.applyActionLocked(2, ringActionJSON("call", ""), now, defaultTimeBankAdd); err != nil {
		t.Fatalf("seat 1 call failed: %v", err)
	}
	if _, err := tbl.applyActionLocked(3, ringActionJSON("all_in", ""), now, defaultTimeBankAdd); err != nil {
		t.Fatalf("seat 2 short all_in 0.35 failed: %v", err)
	}

	if _, err := tbl.applyActionLocked(1, ringActionJSON("raise", "0.55"), now, defaultTimeBankAdd); !errors.Is(err, ErrCannotReRaise) {
		t.Fatalf("expected ErrCannotReRaise after short all-in, got %v", err)
	}
	if _, err := tbl.applyActionLocked(1, ringActionJSON("all_in", ""), now, defaultTimeBankAdd); !errors.Is(err, ErrCannotReRaise) {
		t.Fatalf("expected ErrCannotReRaise on all_in after short all-in, got %v", err)
	}
	if _, err := tbl.applyActionLocked(1, ringActionJSON("call", ""), now, defaultTimeBankAdd); err != nil {
		t.Fatalf("expected seat 0 allowed to call short all-in, got %v", err)
	}
}

func TestTurnTimeoutTwoStrikesAutoSitOutAndTimeBank(t *testing.T) {
	tbl := newTestRingTable(5, "0.05", "0.10", "1.0", "10.0", "5.00", "0.50")
	seatPlayer(tbl, 0, 1, "5.00", false)
	seatPlayer(tbl, 1, 2, "5.00", false)

	now := time.Now()
	out, err := tbl.startHandLocked(now)
	if err != nil {
		t.Fatalf("start hand: %v", err)
	}
	oldDeadline := tbl.turnDeadline
	tbOut, err := tbl.applyActionLocked(out.nextTurnUserID, ringActionJSON("use_time_bank", ""), now, defaultTimeBankAdd)
	if err != nil || !tbOut.resetTurnTimer {
		t.Fatalf("use_time_bank failed: %v", err)
	}
	if !tbl.turnDeadline.Equal(oldDeadline.Add(15 * time.Second)) {
		t.Fatalf("expected +15s deadline extension, got old=%v new=%v", oldDeadline, tbl.turnDeadline)
	}
	if _, err := tbl.applyActionLocked(out.nextTurnUserID, ringActionJSON("use_time_bank", ""), now, defaultTimeBankAdd); !errors.Is(err, ErrTimeBankUnavailable) {
		t.Fatalf("expected second use_time_bank same turn rejected, got %v", err)
	}

	tbl.turnTimerGen = 1
	timeoutOut, ok := tbl.handleTurnTimeoutLocked(1, 1, now)
	if !ok || timeoutOut.completed == nil {
		t.Fatalf("expected first timeout to fold hand")
	}
	if tbl.seats[0].consecutiveTimeouts != 1 || tbl.seats[0].isSittingOut {
		t.Fatalf("expected 1 timeout without sit-out yet, got count=%d sitOut=%v", tbl.seats[0].consecutiveTimeouts, tbl.seats[0].isSittingOut)
	}
	tbl.settling = false

	if _, err := tbl.startHandLocked(now); err != nil {
		t.Fatalf("start hand 2: %v", err)
	}
	tbl.turnTimerGen = 2
	actor := tbl.seats[tbl.actionSeat].userID
	if actor == 1 {
		_, ok = tbl.handleTurnTimeoutLocked(2, 1, now)
	} else {
		_, _ = tbl.applyActionLocked(actor, ringActionJSON("call", ""), now, defaultTimeBankAdd)
		tbl.turnTimerGen = 3
		_, ok = tbl.handleTurnTimeoutLocked(3, 1, now)
	}
	if !ok || !tbl.seats[0].isSittingOut {
		t.Fatalf("expected seat 0 auto sit-out after 2 consecutive timeouts, ok=%v sitOut=%v", ok, tbl.seats[0].isSittingOut)
	}
}

func TestRingTableHiddenCardsAndRNGSeedSecurity(t *testing.T) {
	tbl := newTestRingTable(5, "0.05", "0.10", "1.0", "10.0", "5.00", "0.50")
	seatPlayer(tbl, 0, 1, "5.00", false)
	seatPlayer(tbl, 1, 2, "5.00", false)
	seatPlayer(tbl, 2, 3, "5.00", false)

	deck := parseCardCodes([]string{
		"AS", "JD", "2C",
		"KH", "QC", "3D",
		"7S", "8H", "9D", "10C", "4H",
	})
	seed := "secret_nonce_123:cards"
	hashBytes := sha256.Sum256([]byte(seed))
	hash := hex.EncodeToString(hashBytes[:])

	now := time.Now()
	tbl.startHandWithDeckLocked(deck, seed, hash, now)

	view := tbl.stateForPlayerLocked(1)
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatalf("marshal ring view: %v", err)
	}
	text := string(raw)

	for _, leaked := range []string{"AS", "KH", "JD", "QC", "7S", "8H", "9D", "10C", "4H", seed} {
		if strings.Contains(text, leaked) {
			t.Fatalf("secret %q leaked to player 1: %s", leaked, text)
		}
	}
	if view.RNGSeedHash != hash || view.RNGSeed != "" {
		t.Fatalf("expected rng_seed_hash visible and rng_seed hidden during hand")
	}
	if len(view.Pots) != 1 || view.Pots[0].Label != "Asosiy bank" || view.Pots[0].Amount != "0.150000000" {
		t.Fatalf("expected single live main pot preflop without all-in, got %+v", view.Pots)
	}
	if len(view.Seats[0].HoleCards) != 2 || view.Seats[0].HoleCards[0] != "2C" {
		t.Fatalf("expected hero own cards visible, got %v", view.Seats[0].HoleCards)
	}

	_, _ = tbl.applyActionLocked(1, ringActionJSON("fold", ""), now, defaultTimeBankAdd)
	_, _ = tbl.applyActionLocked(2, ringActionJSON("all_in", ""), now, defaultTimeBankAdd)
	out, err := tbl.applyActionLocked(3, ringActionJSON("call", ""), now, defaultTimeBankAdd)
	if err != nil || out.completed == nil {
		t.Fatalf("expected showdown completion, got err=%v", err)
	}

	after := tbl.stateForPlayerLocked(2)
	if len(after.Seats[0].HoleCards) != 0 {
		t.Fatalf("folded seat 0 hole cards must stay hidden at showdown, got %v", after.Seats[0].HoleCards)
	}
	if len(after.Seats[1].HoleCards) != 2 || len(after.Seats[2].HoleCards) != 2 {
		t.Fatalf("expected showdown contestants hole cards revealed")
	}
	if after.RNGSeed != seed {
		t.Fatalf("expected rng_seed revealed after hand finishes")
	}
}

func TestBotHooksDisabledOutsideDev(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	prodMgr := NewManager(nil, nil, ManagerConfig{AppEnv: config.EnvProd, NextHandDelay: time.Hour}, logger)
	tbl := newTestRingTable(5, "0.05", "0.10", "1.0", "10.0", "5.00", "0.50")
	prodMgr.tables[1] = tbl

	called := false
	prodMgr.SetOnPokerTurn(func(int64, int64, TableView) {
		called = true
	})

	ctx := context.Background()
	if err := prodMgr.SeatBot(ctx, 1, 0, 900, "BotA", dec("5.0")); !errors.Is(err, ErrBotSimulationDisabled) {
		t.Fatalf("expected ErrBotSimulationDisabled in prod SeatBot, got %v", err)
	}
	if err := prodMgr.ApplyBotAction(ctx, 1, 900, "call", decimal.Zero); !errors.Is(err, ErrBotSimulationDisabled) {
		t.Fatalf("expected ErrBotSimulationDisabled in prod ApplyBotAction, got %v", err)
	}
	prodMgr.notifyPokerTurn(1, 900, TableView{})
	if called {
		t.Fatalf("expected OnPokerTurn hook suppressed outside dev")
	}

	devMgr := NewManager(nil, nil, ManagerConfig{AppEnv: config.EnvDev, NextHandDelay: time.Hour}, logger)
	devTbl := newTestRingTable(5, "0.05", "0.10", "1.0", "10.0", "5.00", "0.50")
	devMgr.tables[1] = devTbl
	var gotTurn int64
	devMgr.SetOnPokerTurn(func(_ int64, seatUserID int64, _ TableView) {
		gotTurn = seatUserID
	})
	if err := devMgr.SeatBot(ctx, 1, 0, 901, "Rustam_Pro", dec("5.0")); err != nil {
		t.Fatalf("dev SeatBot 1 failed: %v", err)
	}
	if err := devMgr.SeatBot(ctx, 1, 2, 902, "Aziz_88", dec("5.0")); err != nil {
		t.Fatalf("dev SeatBot 2 failed: %v", err)
	}
	if gotTurn != 901 {
		t.Fatalf("expected OnPokerTurn fired for first bot 901, got %d", gotTurn)
	}
	if err := devMgr.ApplyBotAction(ctx, 1, 901, "fold", decimal.Zero); err != nil {
		t.Fatalf("dev ApplyBotAction failed: %v", err)
	}
	devMgr.Stop()
}

func TestPokerHTTPHandlerValidation(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr := NewManager(nil, nil, ManagerConfig{AppEnv: config.EnvDev, NextHandDelay: time.Hour}, logger)
	mgr.tables[1] = newTestRingTable(5, "0.02", "0.05", "1.0", "5.0", "5.00", "0.25")
	mgr.tables[2] = newTable(TableConfig{
		ID:              2,
		Name:            "NineMax",
		MaxSeats:        9,
		SmallBlind:      dec("0.05"),
		BigBlind:        dec("0.10"),
		MinBuyIn:        dec("2.0"),
		MaxBuyIn:        dec("10.0"),
		RakePct:         dec("5.00"),
		RakeCap:         dec("0.40"),
		TurnSeconds:     20,
		TimeBankSeconds: 30,
		IsActive:        true,
	})
	mgr.SetBroadcaster(newNoopBroadcaster())

	handler := NewHandler(mgr, logger)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/poker/tables?max_seats=5", nil)
	rec := httptest.NewRecorder()
	handler.handleListTables(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for max_seats=5, got %d (%s)", rec.Code, rec.Body.String())
	}
	var listResp listTablesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if len(listResp.Items) != 1 || listResp.Items[0].MaxSeats != 5 {
		t.Fatalf("expected 1 5-max table, got %+v", listResp.Items)
	}

	badReq := httptest.NewRequest(http.MethodGet, "/api/v1/poker/tables?max_seats=6", nil)
	badRec := httptest.NewRecorder()
	handler.handleListTables(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid max_seats=6, got %d", badRec.Code)
	}

	ctx := context.Background()
	if _, err := mgr.Sit(ctx, 1, 77, 2, dec("0.5"), false); !errors.Is(err, ErrInvalidBuyIn) {
		t.Fatalf("expected ErrInvalidBuyIn below min_buy_in, got %v", err)
	}
	view, err := mgr.Sit(ctx, 1, 77, 2, dec("3.0"), true)
	if err != nil {
		t.Fatalf("valid sit failed: %v", err)
	}
	if view.HeroSeatIndex != 2 || !view.Seats[2].AutoTopUp {
		t.Fatalf("unexpected hero view after sit: %+v", view)
	}
	if _, err := mgr.Rebuy(ctx, 1, 77, dec("3.0")); !errors.Is(err, ErrInvalidRebuy) {
		t.Fatalf("expected ErrInvalidRebuy exceeding max_buy_in, got %v", err)
	}
	rebuyView, err := mgr.Rebuy(ctx, 1, 77, dec("2.0"))
	if err != nil || rebuyView.Seats[2].Stack != "5.000000000" {
		t.Fatalf("valid rebuy failed: err=%v stack=%s", err, rebuyView.Seats[2].Stack)
	}
	standRes, err := mgr.Stand(ctx, 1, 77)
	if err != nil || standRes.Status != standStatusStood || standRes.CashedOut != "5.000000000" {
		t.Fatalf("stand failed: res=%+v err=%v", standRes, err)
	}

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux, func(next http.Handler) http.Handler { return next })
	unauthSit := httptest.NewRequest(http.MethodPost, "/api/v1/poker/tables/1/sit", bytes.NewBufferString(`{"seat_index":1,"buy_in":"2.0","auto_top_up":false}`))
	unauthRec := httptest.NewRecorder()
	mux.ServeHTTP(unauthRec, unauthSit)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when auth user missing from context, got %d", unauthRec.Code)
	}
}

func TestManagerConcurrentActionsRace(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr := NewManager(nil, nil, ManagerConfig{AppEnv: config.EnvDev, NextHandDelay: time.Hour}, logger)
	mgr.tables[1] = newTestRingTable(9, "0.05", "0.10", "1.0", "10.0", "5.00", "0.40")
	mgr.SetBroadcaster(newNoopBroadcaster())
	defer mgr.Stop()

	ctx := context.Background()
	var wg sync.WaitGroup
	for i := range 9 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			uid := int64(1000 + idx)
			_, _ = mgr.Sit(ctx, 1, uid, idx, dec("5.0"), false)
			_ = mgr.JoinTable(ctx, 1, uid)
			_, _ = mgr.GetTableState(1, uid)
			_ = mgr.ApplyAction(ctx, 1, uid, ringActionJSON("check", ""))
			_ = mgr.LeaveTable(ctx, 1, uid)
		}(i)
	}
	wg.Wait()

	state, err := mgr.GetTableState(1, 1000)
	if err != nil {
		t.Fatalf("GetTableState failed: %v", err)
	}
	if state.MaxSeats != 9 {
		t.Fatalf("expected 9-max table, got %d", state.MaxSeats)
	}
}

func TestPokerSameIPBlockedInProdAndAllowedInDev(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()

	prodMgr := NewManager(nil, nil, ManagerConfig{AppEnv: config.EnvProd, NextHandDelay: time.Hour}, logger)
	prodMgr.tables[1] = newTestRingTable(5, "0.05", "0.10", "1.0", "10.0", "5.00", "0.40")
	prodMgr.SetBroadcaster(newNoopBroadcaster())
	defer prodMgr.Stop()

	if _, err := prodMgr.SitWithIP(ctx, 1, 10, 0, dec("2.0"), false, "203.0.113.5"); err != nil {
		t.Fatalf("first player sit failed: %v", err)
	}
	if _, err := prodMgr.SitWithIP(ctx, 1, 20, 1, dec("2.0"), false, "203.0.113.5"); !errors.Is(err, ErrSameIP) {
		t.Fatalf("expected ErrSameIP in prod, got %v", err)
	}
	if _, err := prodMgr.SitWithIP(ctx, 1, 20, 1, dec("2.0"), false, "203.0.113.6"); err != nil {
		t.Fatalf("expected different IP allowed in prod, got %v", err)
	}

	devMgr := NewManager(nil, nil, ManagerConfig{AppEnv: config.EnvDev, NextHandDelay: time.Hour}, logger)
	devMgr.tables[1] = newTestRingTable(5, "0.05", "0.10", "1.0", "10.0", "5.00", "0.40")
	devMgr.SetBroadcaster(newNoopBroadcaster())
	defer devMgr.Stop()

	if _, err := devMgr.SitWithIP(ctx, 1, 10, 0, dec("2.0"), false, "203.0.113.5"); err != nil {
		t.Fatalf("dev first sit failed: %v", err)
	}
	if _, err := devMgr.SitWithIP(ctx, 1, 20, 1, dec("2.0"), false, "203.0.113.5"); err != nil {
		t.Fatalf("expected same IP allowed in dev, got %v", err)
	}
}

func TestPokerRejectsBuyInBelowMinStake(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr := NewManager(nil, nil, ManagerConfig{AppEnv: config.EnvProd, NextHandDelay: time.Hour}, logger)
	mgr.tables[1] = newTestRingTable(5, "0.02", "0.05", "0.05", "5.0", "5.00", "0.25")
	defer mgr.Stop()

	if _, err := mgr.Sit(context.Background(), 1, 10, 0, dec("0.05"), false); !errors.Is(err, ErrMinStake) {
		t.Fatalf("expected ErrMinStake for poker buy-in 0.05, got %v", err)
	}

	h := NewHandler(mgr, logger)
	rec := httptest.NewRecorder()
	h.handleError(rec, "min_stake_poker_test", ErrMinStake)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "Minimal stavka 0.1 TON") {
		t.Fatalf("expected 400 Minimal stavka 0.1 TON, got code=%d body=%s", rec.Code, rec.Body.String())
	}
}
