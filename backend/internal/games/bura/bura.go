package bura

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"math/big"
	"strings"

	"pvp-platform/backend/internal/games/engine"
)

const (
	GameCode = "bura"

	phaseAttack   = "attack"
	phaseDefend   = "defend"
	phaseFinished = "finished"

	actionAttack      = "attack"
	actionDefend      = "defend"
	actionDeclareWin  = "declare_win"
	actionDeclareBura = "declare_bura"

	maxHandSize = 3
	winPoints   = 31
)

var (
	ErrInvalidPlayers  = errors.New("bura requires exactly 2 distinct players")
	ErrGameFinished    = errors.New("game is already finished")
	ErrNotYourTurn     = errors.New("not your turn")
	ErrInvalidPhase    = errors.New("action is not allowed in current phase")
	ErrInvalidMove     = errors.New("invalid move")
	ErrInvalidCard     = errors.New("card not found in player hand")
	ErrSuitMismatch    = errors.New("multiple attacking cards must share the same suit")
	ErrCardCountMatch  = errors.New("defense card count must match attacking cards")
	ErrCannotBeatCards = errors.New("defense cards cannot beat all attacking cards")
	ErrNotBura         = errors.New("hand does not contain three trump cards")

	suits = [4]string{"S", "H", "D", "C"}
	ranks = [9]string{"6", "7", "8", "9", "J", "Q", "K", "10", "A"}
)

type card struct {
	code     string
	rank     string
	suit     string
	points   int
	strength int
}

type movePayload struct {
	Action string   `json:"action"`
	Cards  []string `json:"cards"`
	Take   bool     `json:"take"`
}

type serializedState struct {
	Players      [2]int64        `json:"players"`
	Phase        string          `json:"phase"`
	CurrentTurn  int64           `json:"current_turn"`
	Attacker     int64           `json:"attacker"`
	TrumpCard    string          `json:"trump_card"`
	TrumpSuit    string          `json:"trump_suit"`
	Deck         []string        `json:"deck"`
	Hands        map[int64][]string `json:"hands"`
	Points       map[int64]int   `json:"points"`
	AttackCards  []string           `json:"attack_cards"`
	PlayedCards  []string           `json:"played_cards,omitempty"`
	TricksPlayed int                `json:"tricks_played"`
	Finished     bool            `json:"finished"`
	WinnerID     int64           `json:"winner_id,omitempty"`
	IsDraw       bool            `json:"is_draw,omitempty"`
}

type PlayerView struct {
	Phase             string   `json:"phase"`
	CurrentTurn       int64    `json:"current_turn"`
	TrumpSuit         string   `json:"trump_suit"`
	TrumpCard         string   `json:"trump_card"`
	Hand              []string `json:"hand"`
	OpponentCardCount int      `json:"opponent_card_count"`
	DeckCount         int      `json:"deck_count"`
	AttackCards       []string `json:"attack_cards"`
	PlayedCards       []string `json:"played_cards,omitempty"`
	OwnPoints         int      `json:"own_points"`
	TricksPlayed      int      `json:"tricks_played"`
	CanDeclareBura    bool     `json:"can_declare_bura"`
	Finished          bool     `json:"finished"`
	WinnerID          int64    `json:"winner_id,omitempty"`
	IsDraw            bool     `json:"is_draw,omitempty"`
}

type Game struct {
	players      [2]int64
	phase        string
	currentTurn  int64
	attacker     int64
	trumpCard    card
	deck         []card
	hands        map[int64][]card
	points       map[int64]int
	attackCards  []card
	playedCards  []card
	tricksPlayed int
	finished     bool
	winnerID     int64
	isDraw       bool
}

func New() engine.GameEngine {
	return &Game{
		hands:  make(map[int64][]card),
		points: make(map[int64]int),
	}
}

func (g *Game) Code() string {
	return GameCode
}

func (g *Game) Init(playerIDs []int64) error {
	if len(playerIDs) != 2 || playerIDs[0] <= 0 || playerIDs[1] <= 0 || playerIDs[0] == playerIDs[1] {
		return ErrInvalidPlayers
	}

	deck, err := newShuffledDeck()
	if err != nil {
		return err
	}

	g.players = [2]int64{playerIDs[0], playerIDs[1]}
	g.hands = map[int64][]card{
		playerIDs[0]: make([]card, 0, maxHandSize),
		playerIDs[1]: make([]card, 0, maxHandSize),
	}
	g.points = map[int64]int{
		playerIDs[0]: 0,
		playerIDs[1]: 0,
	}
	g.attackCards = nil
	g.playedCards = nil
	g.tricksPlayed = 0
	g.finished = false
	g.winnerID = 0
	g.isDraw = false
	g.deck = deck

	for range maxHandSize {
		g.drawOne(playerIDs[0])
		g.drawOne(playerIDs[1])
	}

	g.trumpCard = g.deck[len(g.deck)-1]
	g.attacker = playerIDs[0]
	g.currentTurn = playerIDs[0]
	g.phase = phaseAttack
	return nil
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

	var payload movePayload
	if err := json.Unmarshal(rawPayload, &payload); err != nil {
		return engine.Result{}, ErrInvalidMove
	}

	switch strings.ToLower(strings.TrimSpace(payload.Action)) {
	case actionAttack:
		return g.applyAttack(playerID, payload.Cards)
	case actionDefend:
		return g.applyDefend(playerID, payload.Cards, payload.Take)
	case actionDeclareWin:
		return g.applyDeclareWin(playerID)
	case actionDeclareBura:
		return g.applyDeclareBura(playerID)
	default:
		return engine.Result{}, ErrInvalidMove
	}
}

func (g *Game) applyAttack(playerID int64, rawCards []string) (engine.Result, error) {
	if g.phase != phaseAttack {
		return engine.Result{}, ErrInvalidPhase
	}
	if len(rawCards) < 1 || len(rawCards) > maxHandSize {
		return engine.Result{}, ErrInvalidMove
	}

	played, remaining, err := removeCardsFromHand(g.hands[playerID], rawCards)
	if err != nil {
		return engine.Result{}, err
	}

	firstSuit := played[0].suit
	for _, c := range played[1:] {
		if c.suit != firstSuit {
			return engine.Result{}, ErrSuitMismatch
		}
	}

	g.hands[playerID] = remaining
	g.attackCards = played
	g.attacker = playerID
	g.currentTurn = g.opponentOf(playerID)
	g.phase = phaseDefend
	return engine.Result{}, nil
}

func (g *Game) applyDefend(playerID int64, rawCards []string, take bool) (engine.Result, error) {
	if g.phase != phaseDefend {
		return engine.Result{}, ErrInvalidPhase
	}
	if len(rawCards) != len(g.attackCards) {
		return engine.Result{}, ErrCardCountMatch
	}

	defense, remaining, err := removeCardsFromHand(g.hands[playerID], rawCards)
	if err != nil {
		return engine.Result{}, err
	}

	if take && !canBeatAll(g.attackCards, defense, g.trumpCard.suit) {
		return engine.Result{}, ErrCannotBeatCards
	}

	g.hands[playerID] = remaining
	trickPoints := sumCardPoints(g.attackCards) + sumCardPoints(defense)

	trickWinner := g.attacker
	if take {
		trickWinner = playerID
	}
	g.points[trickWinner] += trickPoints
	g.playedCards = append(g.playedCards, g.attackCards...)
	g.playedCards = append(g.playedCards, defense...)
	g.attackCards = nil
	g.tricksPlayed++

	loser := g.opponentOf(trickWinner)
	for len(g.hands[trickWinner]) < maxHandSize && len(g.deck) > 0 {
		g.drawOne(trickWinner)
		if len(g.hands[loser]) < maxHandSize && len(g.deck) > 0 {
			g.drawOne(loser)
		}
	}

	if len(g.hands[g.players[0]]) == 0 && len(g.hands[g.players[1]]) == 0 {
		return g.finishByPoints(), nil
	}

	g.attacker = trickWinner
	g.currentTurn = trickWinner
	g.phase = phaseAttack
	return engine.Result{}, nil
}

func (g *Game) applyDeclareWin(playerID int64) (engine.Result, error) {
	if g.phase != phaseAttack {
		return engine.Result{}, ErrInvalidPhase
	}

	if isBuraHand(g.hands[playerID], g.trumpCard.suit) {
		return g.finishWithWinner(playerID, true), nil
	}

	if g.points[playerID] >= winPoints {
		return g.finishWithWinner(playerID, true), nil
	}

	return g.finishWithWinner(g.opponentOf(playerID), g.tricksPlayed > 0), nil
}

func (g *Game) applyDeclareBura(playerID int64) (engine.Result, error) {
	if g.phase != phaseAttack {
		return engine.Result{}, ErrInvalidPhase
	}
	if !isBuraHand(g.hands[playerID], g.trumpCard.suit) {
		return engine.Result{}, ErrNotBura
	}
	return g.finishWithWinner(playerID, true), nil
}

func (g *Game) finishByPoints() engine.Result {
	p0, p1 := g.players[0], g.players[1]
	if g.points[p0] > g.points[p1] {
		return g.finishWithWinner(p0, true)
	}
	if g.points[p1] > g.points[p0] {
		return g.finishWithWinner(p1, true)
	}
	g.finished = true
	g.isDraw = true
	g.winnerID = 0
	g.phase = phaseFinished
	return engine.Result{
		Finished:      true,
		IsDraw:        true,
		WagerEligible: false,
	}
}

func (g *Game) finishWithWinner(winnerID int64, wagerEligible bool) engine.Result {
	g.finished = true
	g.winnerID = winnerID
	g.isDraw = false
	g.phase = phaseFinished
	return engine.Result{
		Finished:      true,
		WinnerID:      winnerID,
		WagerEligible: wagerEligible,
	}
}

func (g *Game) StateForPlayer(playerID int64) any {
	ownHand := make([]string, 0)
	opponentCount := 0
	ownPoints := 0
	canBura := false

	if hand, ok := g.hands[playerID]; ok {
		ownHand = cardsToCodes(hand)
		opponentCount = len(g.hands[g.opponentOf(playerID)])
		ownPoints = g.points[playerID]
		canBura = !g.finished && g.phase == phaseAttack && g.currentTurn == playerID && isBuraHand(hand, g.trumpCard.suit)
	}

	return PlayerView{
		Phase:             g.phase,
		CurrentTurn:       g.CurrentTurn(),
		TrumpSuit:         g.trumpCard.suit,
		TrumpCard:         g.trumpCard.code,
		Hand:              ownHand,
		OpponentCardCount: opponentCount,
		DeckCount:         len(g.deck),
		AttackCards:       cardsToCodes(g.attackCards),
		PlayedCards:       cardsToCodes(g.playedCards),
		OwnPoints:         ownPoints,
		TricksPlayed:      g.tricksPlayed,
		CanDeclareBura:    canBura,
		Finished:          g.finished,
		WinnerID:          g.winnerID,
		IsDraw:            g.isDraw,
	}
}

func (g *Game) Serialize() (json.RawMessage, error) {
	hands := make(map[int64][]string, len(g.hands))
	for uid, hand := range g.hands {
		hands[uid] = cardsToCodes(hand)
	}
	points := make(map[int64]int, len(g.points))
	for uid, pts := range g.points {
		points[uid] = pts
	}
	return json.Marshal(serializedState{
		Players:      g.players,
		Phase:        g.phase,
		CurrentTurn:  g.currentTurn,
		Attacker:     g.attacker,
		TrumpCard:    g.trumpCard.code,
		TrumpSuit:    g.trumpCard.suit,
		Deck:         cardsToCodes(g.deck),
		Hands:        hands,
		Points:       points,
		AttackCards:  cardsToCodes(g.attackCards),
		PlayedCards:  cardsToCodes(g.playedCards),
		TricksPlayed: g.tricksPlayed,
		Finished:     g.finished,
		WinnerID:     g.winnerID,
		IsDraw:       g.isDraw,
	})
}

func (g *Game) drawOne(playerID int64) {
	if len(g.deck) == 0 {
		return
	}
	g.hands[playerID] = append(g.hands[playerID], g.deck[0])
	g.deck = g.deck[1:]
}

func (g *Game) opponentOf(playerID int64) int64 {
	if playerID == g.players[0] {
		return g.players[1]
	}
	return g.players[0]
}

func newShuffledDeck() ([]card, error) {
	deck := make([]card, 0, len(suits)*len(ranks))
	for _, suit := range suits {
		for strength, rank := range ranks {
			deck = append(deck, card{
				code:     rank + suit,
				rank:     rank,
				suit:     suit,
				points:   rankPoints(rank),
				strength: strength,
			})
		}
	}

	for i := len(deck) - 1; i > 0; i-- {
		jBig, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return nil, err
		}
		j := int(jBig.Int64())
		deck[i], deck[j] = deck[j], deck[i]
	}

	return deck, nil
}

func rankPoints(rank string) int {
	switch rank {
	case "A":
		return 11
	case "10":
		return 10
	case "K":
		return 4
	case "Q":
		return 3
	case "J":
		return 2
	default:
		return 0
	}
}

func parseCard(code string) (card, error) {
	normalized := strings.ToUpper(strings.TrimSpace(code))
	if len(normalized) < 2 || len(normalized) > 3 {
		return card{}, ErrInvalidCard
	}
	suit := normalized[len(normalized)-1:]
	rank := normalized[:len(normalized)-1]

	validSuit := false
	for _, s := range suits {
		if s == suit {
			validSuit = true
			break
		}
	}
	if !validSuit {
		return card{}, ErrInvalidCard
	}

	for strength, r := range ranks {
		if r == rank {
			return card{
				code:     rank + suit,
				rank:     rank,
				suit:     suit,
				points:   rankPoints(rank),
				strength: strength,
			}, nil
		}
	}

	return card{}, ErrInvalidCard
}

func removeCardsFromHand(hand []card, rawCards []string) ([]card, []card, error) {
	remaining := make([]card, len(hand))
	copy(remaining, hand)
	played := make([]card, 0, len(rawCards))

	for _, raw := range rawCards {
		target, err := parseCard(raw)
		if err != nil {
			return nil, nil, err
		}

		idx := -1
		for i, c := range remaining {
			if c.code == target.code {
				idx = i
				break
			}
		}
		if idx < 0 {
			return nil, nil, ErrInvalidCard
		}

		played = append(played, remaining[idx])
		remaining = append(remaining[:idx], remaining[idx+1:]...)
	}

	return played, remaining, nil
}

func canBeatAll(attack []card, defense []card, trumpSuit string) bool {
	if len(attack) != len(defense) {
		return false
	}
	used := make([]bool, len(defense))
	var match func(int) bool
	match = func(atkIdx int) bool {
		if atkIdx == len(attack) {
			return true
		}
		for defIdx := range defense {
			if used[defIdx] {
				continue
			}
			if cardBeats(defense[defIdx], attack[atkIdx], trumpSuit) {
				used[defIdx] = true
				if match(atkIdx + 1) {
					return true
				}
				used[defIdx] = false
			}
		}
		return false
	}
	return match(0)
}

func cardBeats(defender card, attacker card, trumpSuit string) bool {
	if defender.suit == attacker.suit {
		return defender.strength > attacker.strength
	}
	return defender.suit == trumpSuit && attacker.suit != trumpSuit
}

func isBuraHand(hand []card, trumpSuit string) bool {
	if len(hand) != maxHandSize {
		return false
	}
	for _, c := range hand {
		if c.suit != trumpSuit {
			return false
		}
	}
	return true
}

func sumCardPoints(cards []card) int {
	total := 0
	for _, c := range cards {
		total += c.points
	}
	return total
}

func cardsToCodes(cards []card) []string {
	out := make([]string, len(cards))
	for i, c := range cards {
		out[i] = c.code
	}
	return out
}
