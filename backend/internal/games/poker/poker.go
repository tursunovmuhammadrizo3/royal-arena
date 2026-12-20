package poker

import (
	"encoding/json"
	"errors"
	"strings"

	"pvp-platform/backend/internal/games/engine"
)

const (
	GameCode = "poker"

	initialChips    = 1000
	baseSmallBlind  = 10
	baseBigBlind    = 20
	handsPerBlindUp = 10
	maxBlindShifts  = 20

	streetPreflop  = "preflop"
	streetFlop     = "flop"
	streetTurn     = "turn"
	streetRiver    = "river"
	streetShowdown = "showdown"

	actionFold  = "fold"
	actionCheck = "check"
	actionCall  = "call"
	actionRaise = "raise"
	actionAllIn = "all_in"
)

var (
	ErrInvalidPlayers = errors.New("poker requires exactly 2 distinct players")
	ErrGameFinished   = errors.New("game is already finished")
	ErrNotYourTurn    = errors.New("not your turn")
	ErrInvalidAction  = errors.New("invalid poker action")
	ErrCannotCheck    = errors.New("cannot check when facing a bet")
	ErrNothingToCall  = errors.New("nothing to call")
	ErrInvalidRaise   = errors.New("invalid raise amount")
)

type movePayload struct {
	Action string `json:"action"`
	Amount int    `json:"amount"`
}

type ShowdownInfo struct {
	HoleCards  map[int64][]string `json:"hole_cards"`
	Community  []string           `json:"community"`
	HandRanks  map[int64]string   `json:"hand_ranks"`
	WinnerID   int64              `json:"winner_id,omitempty"`
	IsSplitPot bool               `json:"is_split_pot,omitempty"`
	Pot        int                `json:"pot"`
}

type serializedState struct {
	Players      [2]int64      `json:"players"`
	DealerIdx    int           `json:"dealer_idx"`
	HandNumber   int           `json:"hand_number"`
	SmallBlind   int           `json:"small_blind"`
	BigBlind     int           `json:"big_blind"`
	Street       string        `json:"street"`
	Chips        [2]int        `json:"chips"`
	HandBet      [2]int        `json:"hand_bet"`
	StreetBet    [2]int        `json:"street_bet"`
	CurrentBet   int           `json:"current_bet"`
	MinRaise     int           `json:"min_raise"`
	Acted        [2]bool       `json:"acted"`
	CurrentTurn  int64         `json:"current_turn"`
	HoleCards    [2][2]string  `json:"hole_cards"`
	Community    []string      `json:"community"`
	Deck         []string      `json:"deck"`
	LastShowdown *ShowdownInfo `json:"last_showdown,omitempty"`
	Finished     bool          `json:"finished"`
	WinnerID     int64         `json:"winner_id,omitempty"`
}

type PlayerView struct {
	HandNumber        int           `json:"hand_number"`
	SmallBlind        int           `json:"small_blind"`
	BigBlind          int           `json:"big_blind"`
	Street            string        `json:"street"`
	CurrentTurn       int64         `json:"current_turn"`
	Pot               int           `json:"pot"`
	CurrentBet        int           `json:"current_bet"`
	MinRaise          int           `json:"min_raise"`
	ToCall            int           `json:"to_call"`
	YourChips         int           `json:"your_chips"`
	OpponentChips     int           `json:"opponent_chips"`
	YourStreetBet     int           `json:"your_street_bet"`
	OpponentStreetBet int           `json:"opponent_street_bet"`
	HoleCards         []string      `json:"hole_cards"`
	OpponentHoleCards []string      `json:"opponent_hole_cards,omitempty"`
	Community         []string      `json:"community"`
	LastShowdown      *ShowdownInfo `json:"last_showdown,omitempty"`
	Finished          bool          `json:"finished"`
	WinnerID          int64         `json:"winner_id,omitempty"`
}

type Game struct {
	players      [2]int64
	dealerIdx    int
	handNumber   int
	smallBlind   int
	bigBlind     int
	street       string
	chips        [2]int
	handBet      [2]int
	streetBet    [2]int
	currentBet   int
	minRaise     int
	acted        [2]bool
	currentTurn  int64
	holeCards    [2][2]card
	community    []card
	deck         []card
	lastShowdown *ShowdownInfo
	finished     bool
	winnerID     int64
}

func New() engine.GameEngine {
	return &Game{}
}

func (g *Game) Code() string {
	return GameCode
}

func (g *Game) Init(playerIDs []int64) error {
	if len(playerIDs) != 2 || playerIDs[0] <= 0 || playerIDs[1] <= 0 || playerIDs[0] == playerIDs[1] {
		return ErrInvalidPlayers
	}

	g.players = [2]int64{playerIDs[0], playerIDs[1]}
	g.dealerIdx = 0
	g.handNumber = 0
	g.chips = [2]int{initialChips, initialChips}
	g.lastShowdown = nil
	g.finished = false
	g.winnerID = 0

	_, err := g.startNextHand()
	return err
}

func (g *Game) CurrentTurn() int64 {
	if g.finished {
		return 0
	}
	return g.currentTurn
}

func (g *Game) ApplyMove(playerID int64, rawPayload json.RawMessage) (engine.Result, error) {
	if g.finished {
		return engine.Result{}, ErrGameFinished
	}
	if playerID != g.currentTurn {
		return engine.Result{}, ErrNotYourTurn
	}

	idx := g.playerIndex(playerID)
	if idx < 0 {
		return engine.Result{}, ErrNotYourTurn
	}
	opp := 1 - idx

	var payload movePayload
	if err := json.Unmarshal(rawPayload, &payload); err != nil {
		return engine.Result{}, ErrInvalidAction
	}

	action := strings.ToLower(strings.TrimSpace(payload.Action))
	switch action {
	case actionFold:
		return g.handleFold(opp)
	case actionCheck:
		if g.streetBet[idx] != g.currentBet {
			return engine.Result{}, ErrCannotCheck
		}
		g.acted[idx] = true
	case actionCall:
		toCall := g.currentBet - g.streetBet[idx]
		if toCall <= 0 {
			return engine.Result{}, ErrNothingToCall
		}
		g.postChips(idx, min(toCall, g.chips[idx]))
		g.acted[idx] = true
	case actionRaise:
		if err := g.handleRaise(idx, opp, payload.Amount); err != nil {
			return engine.Result{}, err
		}
	case actionAllIn:
		if g.chips[idx] <= 0 {
			return engine.Result{}, ErrInvalidAction
		}
		g.handleAllIn(idx, opp)
	default:
		return engine.Result{}, ErrInvalidAction
	}

	return g.progressAfterAction(opp)
}

func (g *Game) handleFold(winnerIdx int) (engine.Result, error) {
	pot := g.totalPot()
	g.chips[winnerIdx] += pot
	g.handBet = [2]int{0, 0}
	g.streetBet = [2]int{0, 0}
	g.lastShowdown = nil
	return g.finishHandOrContinue()
}

func (g *Game) handleRaise(idx int, opp int, targetStreetBet int) error {
	if targetStreetBet <= g.currentBet {
		return ErrInvalidRaise
	}
	toAdd := targetStreetBet - g.streetBet[idx]
	if toAdd <= 0 || toAdd > g.chips[idx] {
		return ErrInvalidRaise
	}

	raiseInc := targetStreetBet - g.currentBet
	if toAdd < g.chips[idx] && raiseInc < g.minRaise {
		return ErrInvalidRaise
	}

	g.postChips(idx, toAdd)
	if raiseInc >= g.minRaise {
		g.minRaise = raiseInc
	}
	g.currentBet = targetStreetBet
	g.acted[idx] = true
	if g.chips[opp] > 0 {
		g.acted[opp] = false
	}
	return nil
}

func (g *Game) handleAllIn(idx int, opp int) {
	g.postChips(idx, g.chips[idx])
	if g.streetBet[idx] > g.currentBet {
		raiseInc := g.streetBet[idx] - g.currentBet
		if raiseInc >= g.minRaise {
			g.minRaise = raiseInc
		}
		g.currentBet = g.streetBet[idx]
		if g.chips[opp] > 0 {
			g.acted[opp] = false
		}
	}
	g.acted[idx] = true
}

func (g *Game) progressAfterAction(nextIdx int) (engine.Result, error) {
	roundDone := g.acted[0] && g.acted[1] && (g.streetBet[0] == g.streetBet[1] || g.chips[0] == 0 || g.chips[1] == 0)
	if !roundDone {
		g.currentTurn = g.players[nextIdx]
		return engine.Result{}, nil
	}

	if g.chips[0] == 0 || g.chips[1] == 0 {
		g.dealRemainingCommunity()
		return g.resolveShowdown()
	}

	switch g.street {
	case streetPreflop:
		g.street = streetFlop
		g.dealCommunity(3)
	case streetFlop:
		g.street = streetTurn
		g.dealCommunity(1)
	case streetTurn:
		g.street = streetRiver
		g.dealCommunity(1)
	default:
		return g.resolveShowdown()
	}

	g.streetBet = [2]int{0, 0}
	g.currentBet = 0
	g.minRaise = g.bigBlind
	g.acted = [2]bool{false, false}
	g.currentTurn = g.players[g.bigBlindIdx()]
	return engine.Result{}, nil
}

func (g *Game) resolveShowdown() (engine.Result, error) {
	g.refundUncalledExcess()
	pot := g.totalPot()

	p0Cards := append(append([]card{}, g.holeCards[0][:]...), g.community...)
	p1Cards := append(append([]card{}, g.holeCards[1][:]...), g.community...)
	s0 := evaluateBestHand(p0Cards)
	s1 := evaluateBestHand(p1Cards)
	cmp := compareScores(s0, s1)

	info := &ShowdownInfo{
		HoleCards: map[int64][]string{
			g.players[0]: {g.holeCards[0][0].code, g.holeCards[0][1].code},
			g.players[1]: {g.holeCards[1][0].code, g.holeCards[1][1].code},
		},
		Community: cardsToCodes(g.community),
		HandRanks: map[int64]string{
			g.players[0]: handRankName(s0.category),
			g.players[1]: handRankName(s1.category),
		},
		Pot: pot,
	}

	switch {
	case cmp > 0:
		g.chips[0] += pot
		info.WinnerID = g.players[0]
	case cmp < 0:
		g.chips[1] += pot
		info.WinnerID = g.players[1]
	default:
		half := pot / 2
		rem := pot % 2
		g.chips[0] += half
		g.chips[1] += half
		if rem == 1 {
			g.chips[g.bigBlindIdx()] += 1
		}
		info.IsSplitPot = true
	}

	g.handBet = [2]int{0, 0}
	g.streetBet = [2]int{0, 0}
	g.lastShowdown = info
	g.street = streetShowdown

	if g.chips[0] == 0 || g.chips[1] == 0 {
		g.finished = true
		if g.chips[0] > 0 {
			g.winnerID = g.players[0]
		} else {
			g.winnerID = g.players[1]
		}
		return engine.Result{
			Finished:      true,
			WinnerID:      g.winnerID,
			WagerEligible: true,
		}, nil
	}

	return g.finishHandOrContinue()
}

func (g *Game) finishHandOrContinue() (engine.Result, error) {
	if g.chips[0] == 0 || g.chips[1] == 0 {
		g.finished = true
		if g.chips[0] > 0 {
			g.winnerID = g.players[0]
		} else {
			g.winnerID = g.players[1]
		}
		return engine.Result{
			Finished:      true,
			WinnerID:      g.winnerID,
			WagerEligible: true,
		}, nil
	}

	g.dealerIdx = 1 - g.dealerIdx
	return g.startNextHand()
}

func (g *Game) startNextHand() (engine.Result, error) {
	deck, err := newShuffledDeck()
	if err != nil {
		return engine.Result{}, err
	}

	g.handNumber++
	g.smallBlind, g.bigBlind = blindsForHand(g.handNumber)
	g.street = streetPreflop
	g.deck = deck
	g.community = make([]card, 0, 5)
	g.handBet = [2]int{0, 0}
	g.streetBet = [2]int{0, 0}
	g.acted = [2]bool{false, false}

	sbIdx := g.dealerIdx
	bbIdx := g.bigBlindIdx()
	for i := range 2 {
		g.holeCards[sbIdx][i] = g.drawCard()
		g.holeCards[bbIdx][i] = g.drawCard()
	}

	g.postChips(sbIdx, min(g.smallBlind, g.chips[sbIdx]))
	g.postChips(bbIdx, min(g.bigBlind, g.chips[bbIdx]))
	g.currentBet = max(g.streetBet[0], g.streetBet[1])
	g.minRaise = g.bigBlind

	if (g.chips[sbIdx] == 0 && g.streetBet[bbIdx] >= g.streetBet[sbIdx]) ||
		(g.chips[bbIdx] == 0 && g.streetBet[sbIdx] >= g.streetBet[bbIdx]) {
		g.dealRemainingCommunity()
		return g.resolveShowdown()
	}

	if g.chips[sbIdx] == 0 {
		g.acted[sbIdx] = true
		g.currentTurn = g.players[bbIdx]
		return engine.Result{}, nil
	}
	if g.chips[bbIdx] == 0 {
		g.acted[bbIdx] = true
	}

	g.currentTurn = g.players[sbIdx]
	return engine.Result{}, nil
}

func (g *Game) StateForPlayer(playerID int64) any {
	idx := g.playerIndex(playerID)
	ownHole := make([]string, 0)
	var oppHole []string
	yourChips := 0
	oppChips := 0
	yourBet := 0
	oppBet := 0
	toCall := 0

	if idx >= 0 {
		opp := 1 - idx
		ownHole = []string{g.holeCards[idx][0].code, g.holeCards[idx][1].code}
		yourChips = g.chips[idx]
		oppChips = g.chips[opp]
		yourBet = g.streetBet[idx]
		oppBet = g.streetBet[opp]
		if g.currentBet > g.streetBet[idx] {
			toCall = g.currentBet - g.streetBet[idx]
		}
		if g.finished && g.street == streetShowdown {
			oppHole = []string{g.holeCards[opp][0].code, g.holeCards[opp][1].code}
		}
	}

	return PlayerView{
		HandNumber:        g.handNumber,
		SmallBlind:        g.smallBlind,
		BigBlind:          g.bigBlind,
		Street:            g.street,
		CurrentTurn:       g.CurrentTurn(),
		Pot:               g.totalPot(),
		CurrentBet:        g.currentBet,
		MinRaise:          g.minRaise,
		ToCall:            toCall,
		YourChips:         yourChips,
		OpponentChips:     oppChips,
		YourStreetBet:     yourBet,
		OpponentStreetBet: oppBet,
		HoleCards:         ownHole,
		OpponentHoleCards: oppHole,
		Community:         cardsToCodes(g.community),
		LastShowdown:      g.lastShowdown,
		Finished:          g.finished,
		WinnerID:          g.winnerID,
	}
}

func (g *Game) Serialize() (json.RawMessage, error) {
	return json.Marshal(serializedState{
		Players:      g.players,
		DealerIdx:    g.dealerIdx,
		HandNumber:   g.handNumber,
		SmallBlind:   g.smallBlind,
		BigBlind:     g.bigBlind,
		Street:       g.street,
		Chips:        g.chips,
		HandBet:      g.handBet,
		StreetBet:    g.streetBet,
		CurrentBet:   g.currentBet,
		MinRaise:     g.minRaise,
		Acted:        g.acted,
		CurrentTurn:  g.currentTurn,
		HoleCards:    [2][2]string{{g.holeCards[0][0].code, g.holeCards[0][1].code}, {g.holeCards[1][0].code, g.holeCards[1][1].code}},
		Community:    cardsToCodes(g.community),
		Deck:         cardsToCodes(g.deck),
		LastShowdown: g.lastShowdown,
		Finished:     g.finished,
		WinnerID:     g.winnerID,
	})
}

func (g *Game) postChips(idx int, amount int) {
	g.chips[idx] -= amount
	g.streetBet[idx] += amount
	g.handBet[idx] += amount
}

func (g *Game) refundUncalledExcess() {
	if g.handBet[0] > g.handBet[1] {
		diff := g.handBet[0] - g.handBet[1]
		g.handBet[0] -= diff
		g.chips[0] += diff
	} else if g.handBet[1] > g.handBet[0] {
		diff := g.handBet[1] - g.handBet[0]
		g.handBet[1] -= diff
		g.chips[1] += diff
	}
}

func (g *Game) dealRemainingCommunity() {
	remaining := 5 - len(g.community)
	if remaining > 0 {
		g.dealCommunity(remaining)
	}
}

func (g *Game) dealCommunity(count int) {
	for range count {
		g.community = append(g.community, g.drawCard())
	}
}

func (g *Game) drawCard() card {
	c := g.deck[0]
	g.deck = g.deck[1:]
	return c
}

func (g *Game) totalPot() int {
	return g.handBet[0] + g.handBet[1]
}

func (g *Game) bigBlindIdx() int {
	return 1 - g.dealerIdx
}

func (g *Game) playerIndex(playerID int64) int {
	if playerID == g.players[0] {
		return 0
	}
	if playerID == g.players[1] {
		return 1
	}
	return -1
}

func blindsForHand(handNumber int) (int, int) {
	if handNumber <= 1 {
		return baseSmallBlind, baseBigBlind
	}
	shifts := (handNumber - 1) / handsPerBlindUp
	if shifts > maxBlindShifts {
		shifts = maxBlindShifts
	}
	mult := 1 << uint(shifts)
	return baseSmallBlind * mult, baseBigBlind * mult
}
