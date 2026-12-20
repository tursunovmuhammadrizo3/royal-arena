package chess

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/notnil/chess"

	"pvp-platform/backend/internal/games/engine"
)

const (
	GameCode              = "chess"
	DefaultTimeControlSec = 300
	minWagerMoves         = 8
)

var (
	ErrInvalidPlayers = errors.New("chess requires exactly 2 distinct players")
	ErrGameFinished   = errors.New("game is already finished")
	ErrNotYourTurn    = errors.New("not your turn")
	ErrInvalidMove    = errors.New("invalid move")
)

type movePayload struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Promotion string `json:"promotion"`
	UCI       string `json:"uci"`
}

type serializedState struct {
	WhitePlayerID       int64    `json:"white_player_id"`
	BlackPlayerID       int64    `json:"black_player_id"`
	FEN                 string   `json:"fen"`
	MoveCount           int      `json:"move_count"`
	Moves               []string `json:"moves"`
	TimeControlSec      int      `json:"time_control_sec"`
	WhiteTimeMs         int64    `json:"white_time_ms"`
	BlackTimeMs         int64    `json:"black_time_ms"`
	TurnStartedAtUnixMs int64    `json:"turn_started_at_unix_ms"`
	Finished            bool     `json:"finished"`
	WinnerID            int64    `json:"winner_id,omitempty"`
	IsDraw              bool     `json:"is_draw,omitempty"`
	Outcome             string   `json:"outcome,omitempty"`
}

type PlayerView struct {
	FEN                 string   `json:"fen"`
	YourColor           string   `json:"your_color"`
	CurrentTurn         int64    `json:"current_turn"`
	LegalMoves          []string `json:"legal_moves"`
	InCheck             bool     `json:"in_check"`
	MoveCount           int      `json:"move_count"`
	TimeControlSec      int      `json:"time_control_sec"`
	WhiteTimeMs         int64    `json:"white_time_ms"`
	BlackTimeMs         int64    `json:"black_time_ms"`
	TurnStartedAtUnixMs int64    `json:"turn_started_at_unix_ms"`
	Finished            bool     `json:"finished"`
	WinnerID            int64    `json:"winner_id,omitempty"`
	IsDraw              bool     `json:"is_draw,omitempty"`
	Outcome             string   `json:"outcome,omitempty"`
}

type Game struct {
	game            *chess.Game
	notation        chess.UCINotation
	whitePlayerID   int64
	blackPlayerID   int64
	timeControlSec  int
	whiteTimeMs     int64
	blackTimeMs     int64
	turnStartedAtMs int64
	nowFunc         func() time.Time
	finished        bool
	winnerID        int64
	isDraw          bool
	outcome         string
}

func New() engine.GameEngine {
	return &Game{
		nowFunc: time.Now,
	}
}

func IsValidTimeControl(sec int) bool {
	return sec == 180 || sec == 300 || sec == 600
}

func (g *Game) Code() string {
	return GameCode
}

func (g *Game) Init(playerIDs []int64) error {
	if len(playerIDs) != 2 || playerIDs[0] <= 0 || playerIDs[1] <= 0 || playerIDs[0] == playerIDs[1] {
		return ErrInvalidPlayers
	}

	g.game = chess.NewGame(chess.UseNotation(chess.UCINotation{}))
	g.notation = chess.UCINotation{}
	g.whitePlayerID = playerIDs[0]
	g.blackPlayerID = playerIDs[1]
	if g.nowFunc == nil {
		g.nowFunc = time.Now
	}
	g.timeControlSec = DefaultTimeControlSec
	g.whiteTimeMs = int64(DefaultTimeControlSec) * 1000
	g.blackTimeMs = int64(DefaultTimeControlSec) * 1000
	g.turnStartedAtMs = g.nowUnixMs()
	g.finished = false
	g.winnerID = 0
	g.isDraw = false
	g.outcome = ""
	return nil
}

func (g *Game) SetTimeControl(sec int) error {
	if sec == 0 {
		sec = DefaultTimeControlSec
	}
	if !IsValidTimeControl(sec) {
		return engine.ErrInvalidTimeControl
	}
	g.timeControlSec = sec
	initialMs := int64(sec) * 1000
	g.whiteTimeMs = initialMs
	g.blackTimeMs = initialMs
	if g.game != nil && !g.finished {
		g.turnStartedAtMs = g.nowUnixMs()
	} else {
		g.turnStartedAtMs = 0
	}
	return nil
}

func (g *Game) ClockState() (int, int64, int64, int64) {
	return g.timeControlSec, g.whiteTimeMs, g.blackTimeMs, g.turnStartedAtMs
}

func (g *Game) CheckTimeout() (engine.Result, bool) {
	if g.game == nil || g.finished || g.timeControlSec <= 0 || g.turnStartedAtMs <= 0 {
		return engine.Result{}, false
	}
	elapsed := g.nowUnixMs() - g.turnStartedAtMs
	if elapsed < 0 {
		elapsed = 0
	}
	turnPlayer := g.CurrentTurn()
	clock := g.clockForPlayer(turnPlayer)
	if clock == nil {
		return engine.Result{}, false
	}
	if *clock-elapsed <= 0 {
		*clock = 0
		return g.finishOnTimeout(g.opponentOf(turnPlayer)), true
	}
	return engine.Result{}, false
}

func (g *Game) CurrentTurn() int64 {
	if g.game == nil || g.finished {
		return 0
	}
	if g.game.Position().Turn() == chess.White {
		return g.whitePlayerID
	}
	return g.blackPlayerID
}

func (g *Game) ApplyMove(playerID int64, rawPayload json.RawMessage) (engine.Result, error) {
	if g.game == nil {
		return engine.Result{}, ErrInvalidMove
	}
	if g.finished {
		return engine.Result{}, ErrGameFinished
	}
	if playerID != g.CurrentTurn() {
		return engine.Result{}, ErrNotYourTurn
	}

	uci, err := parseMoveUCI(rawPayload)
	if err != nil {
		return engine.Result{}, err
	}

	matched := g.findValidMove(uci)
	if matched == nil {
		return engine.Result{}, ErrInvalidMove
	}

	nowMs := g.nowUnixMs()
	if g.timeControlSec > 0 && g.turnStartedAtMs > 0 {
		elapsed := nowMs - g.turnStartedAtMs
		if elapsed < 0 {
			elapsed = 0
		}
		clock := g.clockForPlayer(playerID)
		if clock != nil {
			remaining := *clock - elapsed
			if remaining <= 0 {
				*clock = 0
				return g.finishOnTimeout(g.opponentOf(playerID)), nil
			}
			*clock = remaining
		}
	}

	if err := g.game.Move(matched); err != nil {
		return engine.Result{}, ErrInvalidMove
	}

	if g.game.Outcome() == chess.NoOutcome {
		eligible := g.game.EligibleDraws()
		if slices.Contains(eligible, chess.FiftyMoveRule) {
			_ = g.game.Draw(chess.FiftyMoveRule)
		} else if slices.Contains(eligible, chess.ThreefoldRepetition) {
			_ = g.game.Draw(chess.ThreefoldRepetition)
		}
	}

	res := g.evaluateOutcome()
	if res.Finished {
		g.turnStartedAtMs = 0
	} else if g.timeControlSec > 0 {
		g.turnStartedAtMs = nowMs
	}
	return res, nil
}

func (g *Game) findValidMove(uci string) *chess.Move {
	pos := g.game.Position()
	for _, move := range g.game.ValidMoves() {
		if g.notation.Encode(pos, move) == uci {
			return move
		}
	}
	return nil
}

func (g *Game) finishOnTimeout(winnerID int64) engine.Result {
	g.finished = true
	g.winnerID = winnerID
	g.isDraw = false
	g.outcome = "timeout"
	g.turnStartedAtMs = 0
	return engine.Result{
		Finished:      true,
		WinnerID:      winnerID,
		WagerEligible: g.moveCount() >= minWagerMoves,
	}
}

func (g *Game) clockForPlayer(playerID int64) *int64 {
	if playerID == g.whitePlayerID {
		return &g.whiteTimeMs
	}
	if playerID == g.blackPlayerID {
		return &g.blackTimeMs
	}
	return nil
}

func (g *Game) opponentOf(playerID int64) int64 {
	if playerID == g.whitePlayerID {
		return g.blackPlayerID
	}
	return g.whitePlayerID
}

func (g *Game) nowUnixMs() int64 {
	if g.nowFunc == nil {
		return time.Now().UnixMilli()
	}
	return g.nowFunc().UnixMilli()
}

func (g *Game) evaluateOutcome() engine.Result {
	outcome := g.game.Outcome()
	if outcome == chess.NoOutcome {
		return engine.Result{}
	}

	g.finished = true
	g.outcome = formatMethod(g.game.Method())
	wagerEligible := g.moveCount() >= minWagerMoves

	switch outcome {
	case chess.WhiteWon:
		g.winnerID = g.whitePlayerID
		return engine.Result{
			Finished:      true,
			WinnerID:      g.whitePlayerID,
			WagerEligible: wagerEligible,
		}
	case chess.BlackWon:
		g.winnerID = g.blackPlayerID
		return engine.Result{
			Finished:      true,
			WinnerID:      g.blackPlayerID,
			WagerEligible: wagerEligible,
		}
	default:
		g.isDraw = true
		return engine.Result{
			Finished:      true,
			IsDraw:        true,
			WagerEligible: wagerEligible,
		}
	}
}

func (g *Game) StateForPlayer(playerID int64) any {
	color := "spectator"
	if playerID == g.whitePlayerID {
		color = "white"
	} else if playerID == g.blackPlayerID {
		color = "black"
	}

	legalMoves := make([]string, 0)
	if g.game != nil && !g.finished && color != "spectator" {
		pos := g.game.Position()
		for _, move := range g.game.ValidMoves() {
			legalMoves = append(legalMoves, g.notation.Encode(pos, move))
		}
	}

	fen := ""
	if g.game != nil {
		fen = g.game.Position().String()
	}

	return PlayerView{
		FEN:                 fen,
		YourColor:           color,
		CurrentTurn:         g.CurrentTurn(),
		LegalMoves:          legalMoves,
		InCheck:             g.isInCheck(),
		MoveCount:           g.moveCount(),
		TimeControlSec:      g.timeControlSec,
		WhiteTimeMs:         g.whiteTimeMs,
		BlackTimeMs:         g.blackTimeMs,
		TurnStartedAtUnixMs: g.turnStartedAtMs,
		Finished:            g.finished,
		WinnerID:            g.winnerID,
		IsDraw:              g.isDraw,
		Outcome:             g.outcome,
	}
}

func (g *Game) Serialize() (json.RawMessage, error) {
	fen := ""
	moves := make([]string, 0)
	if g.game != nil {
		fen = g.game.Position().String()
		for _, move := range g.game.Moves() {
			moves = append(moves, move.String())
		}
	}

	return json.Marshal(serializedState{
		WhitePlayerID:       g.whitePlayerID,
		BlackPlayerID:       g.blackPlayerID,
		FEN:                 fen,
		MoveCount:           g.moveCount(),
		Moves:               moves,
		TimeControlSec:      g.timeControlSec,
		WhiteTimeMs:         g.whiteTimeMs,
		BlackTimeMs:         g.blackTimeMs,
		TurnStartedAtUnixMs: g.turnStartedAtMs,
		Finished:            g.finished,
		WinnerID:            g.winnerID,
		IsDraw:              g.isDraw,
		Outcome:             g.outcome,
	})
}

func (g *Game) isInCheck() bool {
	if g.game == nil {
		return false
	}
	if g.game.Position().Status() == chess.Checkmate {
		return true
	}
	moves := g.game.Moves()
	if len(moves) == 0 {
		return false
	}
	return moves[len(moves)-1].HasTag(chess.Check)
}

func (g *Game) moveCount() int {
	if g.game == nil {
		return 0
	}
	return len(g.game.Moves())
}

func parseMoveUCI(raw json.RawMessage) (string, error) {
	var p movePayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", ErrInvalidMove
	}

	if rawUCI := strings.ToLower(strings.TrimSpace(p.UCI)); rawUCI != "" {
		if len(rawUCI) != 4 && len(rawUCI) != 5 {
			return "", ErrInvalidMove
		}
		from := rawUCI[:2]
		to := rawUCI[2:4]
		promo := ""
		if len(rawUCI) == 5 {
			promo = rawUCI[4:]
		}
		if from == to {
			return "", ErrInvalidMove
		}
		if promo != "" && promo != "q" && promo != "r" && promo != "b" && promo != "n" {
			return "", ErrInvalidMove
		}
		return from + to + promo, nil
	}

	from := strings.ToLower(strings.TrimSpace(p.From))
	to := strings.ToLower(strings.TrimSpace(p.To))
	promo := strings.ToLower(strings.TrimSpace(p.Promotion))

	if len(from) != 2 || len(to) != 2 || from == to {
		return "", ErrInvalidMove
	}
	if promo != "" && promo != "q" && promo != "r" && promo != "b" && promo != "n" {
		return "", ErrInvalidMove
	}

	return from + to + promo, nil
}

func formatMethod(method chess.Method) string {
	switch method {
	case chess.Checkmate:
		return "checkmate"
	case chess.Stalemate:
		return "stalemate"
	case chess.FiftyMoveRule:
		return "fifty_move_rule"
	case chess.InsufficientMaterial:
		return "insufficient_material"
	case chess.ThreefoldRepetition:
		return "threefold_repetition"
	case chess.FivefoldRepetition:
		return "fivefold_repetition"
	case chess.SeventyFiveMoveRule:
		return "seventy_five_move_rule"
	default:
		return ""
	}
}
