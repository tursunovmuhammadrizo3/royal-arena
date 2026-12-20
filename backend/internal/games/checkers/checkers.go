package checkers

import (
	"encoding/json"
	"errors"

	"pvp-platform/backend/internal/games/engine"
)

const (
	GameCode = "checkers"

	boardSize = 8

	pieceEmpty     int8 = 0
	pieceWhiteMan  int8 = 1
	pieceWhiteKing int8 = 2
	pieceBlackMan  int8 = -1
	pieceBlackKing int8 = -2

	minWagerMoves = 6
)

var (
	ErrInvalidPlayers = errors.New("checkers requires exactly 2 distinct players")
	ErrInvalidMove    = errors.New("invalid move")
	ErrNotYourTurn    = errors.New("not your turn")
	ErrGameFinished   = errors.New("game is already finished")
	ErrCaptureNeeded  = errors.New("capture is mandatory")

	allDirections = [4][2]int{
		{-1, -1},
		{-1, 1},
		{1, -1},
		{1, 1},
	}
)

type pos struct {
	r int
	c int
}

type captureMove struct {
	from     pos
	to       pos
	captured pos
}

type movePayload struct {
	From []int `json:"from"`
	To   []int `json:"to"`
}

type serializedState struct {
	Board         [boardSize][boardSize]int8 `json:"board"`
	WhitePlayerID int64                      `json:"white_player_id"`
	BlackPlayerID int64                      `json:"black_player_id"`
	CurrentTurn   int64                      `json:"current_turn"`
	MoveCount     int                        `json:"move_count"`
	InChain       bool                       `json:"in_chain"`
	ForcedPiece   *pos                       `json:"forced_piece,omitempty"`
	Captured      []pos                      `json:"captured,omitempty"`
	Finished      bool                       `json:"finished"`
	WinnerID      int64                      `json:"winner_id,omitempty"`
}

type LegalMove struct {
	From    [2]int `json:"from"`
	To      [2]int `json:"to"`
	Capture bool   `json:"capture"`
}

type PlayerView struct {
	Board            [boardSize][boardSize]int8 `json:"board"`
	WhitePlayerID    int64                      `json:"white_player_id"`
	BlackPlayerID    int64                      `json:"black_player_id"`
	YouAre           string                     `json:"you_are"`
	CurrentTurn      int64                      `json:"current_turn"`
	MoveCount        int                        `json:"move_count"`
	MustCapture      bool                       `json:"must_capture"`
	ForcedPiece      *[2]int                    `json:"forced_piece,omitempty"`
	MustContinueFrom *[2]int                    `json:"must_continue_from,omitempty"`
	LegalMoves       []LegalMove                `json:"legal_moves"`
	Finished         bool                       `json:"finished"`
	WinnerID         int64                      `json:"winner_id,omitempty"`
}

type Game struct {
	board         [boardSize][boardSize]int8
	whitePlayerID int64
	blackPlayerID int64
	currentTurn   int64
	moveCount     int
	inChain       bool
	forcedPiece   pos
	captured      map[pos]bool
	finished      bool
	winnerID      int64
}

func New() engine.GameEngine {
	return &Game{
		captured: make(map[pos]bool),
	}
}

func (g *Game) Code() string {
	return GameCode
}

func (g *Game) Init(playerIDs []int64) error {
	if len(playerIDs) != 2 || playerIDs[0] <= 0 || playerIDs[1] <= 0 || playerIDs[0] == playerIDs[1] {
		return ErrInvalidPlayers
	}

	g.board = initialBoard()
	g.whitePlayerID = playerIDs[0]
	g.blackPlayerID = playerIDs[1]
	g.currentTurn = playerIDs[0]
	g.moveCount = 0
	g.inChain = false
	g.forcedPiece = pos{}
	g.captured = make(map[pos]bool)
	g.finished = false
	g.winnerID = 0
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

	from, to, err := parseMovePayload(rawPayload)
	if err != nil {
		return engine.Result{}, err
	}

	side := g.sideForPlayer(playerID)
	if side == 0 {
		return engine.Result{}, ErrNotYourTurn
	}

	if g.inChain && from != g.forcedPiece {
		return engine.Result{}, ErrInvalidMove
	}

	piece := g.board[from.r][from.c]
	if !belongsToSide(piece, side) {
		return engine.Result{}, ErrInvalidMove
	}

	if g.inChain || g.sideHasCapture(side) {
		capMove, ok := g.findLegalCapture(from, to)
		if !ok {
			if !g.inChain && g.isLegalSimpleMove(from, to, piece) {
				return engine.Result{}, ErrCaptureNeeded
			}
			return engine.Result{}, ErrInvalidMove
		}
		return g.applyCapture(playerID, side, capMove), nil
	}

	if !g.isLegalSimpleMove(from, to, piece) {
		return engine.Result{}, ErrInvalidMove
	}

	g.board[from.r][from.c] = pieceEmpty
	g.board[to.r][to.c] = maybePromote(piece, to.r)
	return g.endTurn(playerID, side), nil
}

func (g *Game) applyCapture(playerID int64, side int8, move captureMove) engine.Result {
	moved := maybePromote(g.board[move.from.r][move.from.c], move.to.r)
	g.board[move.from.r][move.from.c] = pieceEmpty
	g.board[move.to.r][move.to.c] = moved
	g.captured[move.captured] = true

	if g.hasCaptureFrom(move.to, g.captured) {
		g.inChain = true
		g.forcedPiece = move.to
		return engine.Result{}
	}

	for capturedPos := range g.captured {
		g.board[capturedPos.r][capturedPos.c] = pieceEmpty
	}
	clear(g.captured)
	g.inChain = false
	g.forcedPiece = pos{}

	return g.endTurn(playerID, side)
}

func (g *Game) endTurn(playerID int64, side int8) engine.Result {
	g.moveCount++
	opponentSide := -side
	if !g.sideHasPieces(opponentSide) || !g.sideHasLegalMove(opponentSide) {
		g.finished = true
		g.winnerID = playerID
		return engine.Result{
			Finished:      true,
			WinnerID:      playerID,
			WagerEligible: g.moveCount >= minWagerMoves,
		}
	}

	if opponentSide == 1 {
		g.currentTurn = g.whitePlayerID
	} else {
		g.currentTurn = g.blackPlayerID
	}
	return engine.Result{}
}

func (g *Game) StateForPlayer(playerID int64) any {
	role := "spectator"
	if playerID == g.whitePlayerID {
		role = "white"
	} else if playerID == g.blackPlayerID {
		role = "black"
	}

	var forced *[2]int
	var mustContinue *[2]int
	if g.inChain {
		fp := [2]int{g.forcedPiece.r, g.forcedPiece.c}
		mc := [2]int{g.forcedPiece.r, g.forcedPiece.c}
		forced = &fp
		mustContinue = &mc
	}

	mustCapture := false
	legalMoves := make([]LegalMove, 0)
	if !g.finished {
		turnSide := g.sideForPlayer(g.currentTurn)
		if g.inChain {
			mustCapture = true
		} else {
			mustCapture = g.sideHasCapture(turnSide)
		}
		if playerID == g.currentTurn {
			legalMoves = g.legalMovesForSide(turnSide, mustCapture)
		}
	}

	return PlayerView{
		Board:            g.board,
		WhitePlayerID:    g.whitePlayerID,
		BlackPlayerID:    g.blackPlayerID,
		YouAre:           role,
		CurrentTurn:      g.CurrentTurn(),
		MoveCount:        g.moveCount,
		MustCapture:      mustCapture,
		ForcedPiece:      forced,
		MustContinueFrom: mustContinue,
		LegalMoves:       legalMoves,
		Finished:         g.finished,
		WinnerID:         g.winnerID,
	}
}

func (g *Game) Serialize() (json.RawMessage, error) {
	state := serializedState{
		Board:         g.board,
		WhitePlayerID: g.whitePlayerID,
		BlackPlayerID: g.blackPlayerID,
		CurrentTurn:   g.currentTurn,
		MoveCount:     g.moveCount,
		InChain:       g.inChain,
		Finished:      g.finished,
		WinnerID:      g.winnerID,
	}
	if g.inChain {
		fp := g.forcedPiece
		state.ForcedPiece = &fp
	}
	if len(g.captured) > 0 {
		state.Captured = make([]pos, 0, len(g.captured))
		for p := range g.captured {
			state.Captured = append(state.Captured, p)
		}
	}
	return json.Marshal(state)
}

func (g *Game) findLegalCapture(from pos, to pos) (captureMove, bool) {
	for _, move := range g.captureMovesFrom(from, g.captured) {
		if move.to == to {
			return move, true
		}
	}
	return captureMove{}, false
}

func (g *Game) captureMovesFrom(from pos, blocked map[pos]bool) []captureMove {
	piece := g.board[from.r][from.c]
	if piece == pieceEmpty {
		return nil
	}
	side := sideOf(piece)
	if isKing(piece) {
		return g.kingCapturesFrom(from, side, blocked)
	}
	return g.manCapturesFrom(from, side, blocked)
}

func (g *Game) manCapturesFrom(from pos, side int8, blocked map[pos]bool) []captureMove {
	moves := make([]captureMove, 0)
	for _, dir := range allDirections {
		enemy := pos{r: from.r + dir[0], c: from.c + dir[1]}
		land := pos{r: from.r + 2*dir[0], c: from.c + 2*dir[1]}
		if !inBounds(land.r, land.c) {
			continue
		}
		if g.board[land.r][land.c] != pieceEmpty {
			continue
		}
		if blocked[enemy] || !isEnemy(g.board[enemy.r][enemy.c], side) {
			continue
		}
		moves = append(moves, captureMove{from: from, to: land, captured: enemy})
	}
	return moves
}

func (g *Game) kingCapturesFrom(from pos, side int8, blocked map[pos]bool) []captureMove {
	moves := make([]captureMove, 0)
	for _, dir := range allDirections {
		r, c := from.r+dir[0], from.c+dir[1]
		for inBounds(r, c) && g.board[r][c] == pieceEmpty {
			r += dir[0]
			c += dir[1]
		}
		if !inBounds(r, c) {
			continue
		}

		enemy := pos{r: r, c: c}
		if blocked[enemy] || !isEnemy(g.board[enemy.r][enemy.c], side) {
			continue
		}

		continuing := make([]captureMove, 0)
		stopping := make([]captureMove, 0)

		lr, lc := enemy.r+dir[0], enemy.c+dir[1]
		for inBounds(lr, lc) && g.board[lr][lc] == pieceEmpty {
			land := pos{r: lr, c: lc}
			move := captureMove{from: from, to: land, captured: enemy}
			if g.captureContinues(move, blocked) {
				continuing = append(continuing, move)
			} else {
				stopping = append(stopping, move)
			}
			lr += dir[0]
			lc += dir[1]
		}

		if len(continuing) > 0 {
			moves = append(moves, continuing...)
		} else {
			moves = append(moves, stopping...)
		}
	}
	return moves
}

func (g *Game) captureContinues(move captureMove, blocked map[pos]bool) bool {
	originalFrom := g.board[move.from.r][move.from.c]
	g.board[move.from.r][move.from.c] = pieceEmpty
	g.board[move.to.r][move.to.c] = maybePromote(originalFrom, move.to.r)
	wasBlocked := blocked[move.captured]
	blocked[move.captured] = true

	continues := g.hasCaptureFrom(move.to, blocked)

	if !wasBlocked {
		delete(blocked, move.captured)
	}
	g.board[move.to.r][move.to.c] = pieceEmpty
	g.board[move.from.r][move.from.c] = originalFrom
	return continues
}

func (g *Game) hasCaptureFrom(from pos, blocked map[pos]bool) bool {
	piece := g.board[from.r][from.c]
	if piece == pieceEmpty {
		return false
	}
	side := sideOf(piece)
	for _, dir := range allDirections {
		if isKing(piece) {
			r, c := from.r+dir[0], from.c+dir[1]
			for inBounds(r, c) && g.board[r][c] == pieceEmpty {
				r += dir[0]
				c += dir[1]
			}
			if !inBounds(r, c) {
				continue
			}
			enemy := pos{r: r, c: c}
			if blocked[enemy] || !isEnemy(g.board[enemy.r][enemy.c], side) {
				continue
			}
			land := pos{r: enemy.r + dir[0], c: enemy.c + dir[1]}
			if inBounds(land.r, land.c) && g.board[land.r][land.c] == pieceEmpty {
				return true
			}
			continue
		}

		enemy := pos{r: from.r + dir[0], c: from.c + dir[1]}
		land := pos{r: from.r + 2*dir[0], c: from.c + 2*dir[1]}
		if !inBounds(land.r, land.c) || g.board[land.r][land.c] != pieceEmpty {
			continue
		}
		if !blocked[enemy] && isEnemy(g.board[enemy.r][enemy.c], side) {
			return true
		}
	}
	return false
}

func (g *Game) isLegalSimpleMove(from pos, to pos, piece int8) bool {
	if !inBounds(to.r, to.c) || g.board[to.r][to.c] != pieceEmpty {
		return false
	}

	dr := to.r - from.r
	dc := to.c - from.c
	if dr == 0 || dc == 0 || abs(dr) != abs(dc) {
		return false
	}

	if !isKing(piece) {
		forward := -1
		if sideOf(piece) == -1 {
			forward = 1
		}
		return dr == forward && abs(dc) == 1
	}

	stepR := sign(dr)
	stepC := sign(dc)
	r, c := from.r+stepR, from.c+stepC
	for r != to.r || c != to.c {
		if g.board[r][c] != pieceEmpty {
			return false
		}
		r += stepR
		c += stepC
	}
	return true
}

func (g *Game) sideHasCapture(side int8) bool {
	emptyBlocked := map[pos]bool{}
	for r := range boardSize {
		for c := range boardSize {
			if belongsToSide(g.board[r][c], side) && g.hasCaptureFrom(pos{r: r, c: c}, emptyBlocked) {
				return true
			}
		}
	}
	return false
}

func (g *Game) legalMovesForSide(side int8, mustCapture bool) []LegalMove {
	moves := make([]LegalMove, 0)
	if side == 0 {
		return moves
	}
	if g.inChain {
		for _, capMove := range g.captureMovesFrom(g.forcedPiece, g.captured) {
			moves = append(moves, LegalMove{
				From:    [2]int{capMove.from.r, capMove.from.c},
				To:      [2]int{capMove.to.r, capMove.to.c},
				Capture: true,
			})
		}
		return moves
	}
	if mustCapture {
		for r := range boardSize {
			for c := range boardSize {
				from := pos{r: r, c: c}
				if !belongsToSide(g.board[r][c], side) {
					continue
				}
				for _, capMove := range g.captureMovesFrom(from, g.captured) {
					moves = append(moves, LegalMove{
						From:    [2]int{capMove.from.r, capMove.from.c},
						To:      [2]int{capMove.to.r, capMove.to.c},
						Capture: true,
					})
				}
			}
		}
		return moves
	}
	for r := range boardSize {
		for c := range boardSize {
			piece := g.board[r][c]
			if !belongsToSide(piece, side) {
				continue
			}
			for _, dir := range allDirections {
				if !isKing(piece) {
					forward := -1
					if side == -1 {
						forward = 1
					}
					if dir[0] != forward {
						continue
					}
					nr, nc := r+dir[0], c+dir[1]
					if inBounds(nr, nc) && g.board[nr][nc] == pieceEmpty {
						moves = append(moves, LegalMove{
							From: [2]int{r, c},
							To:   [2]int{nr, nc},
						})
					}
					continue
				}
				nr, nc := r+dir[0], c+dir[1]
				for inBounds(nr, nc) && g.board[nr][nc] == pieceEmpty {
					moves = append(moves, LegalMove{
						From: [2]int{r, c},
						To:   [2]int{nr, nc},
					})
					nr += dir[0]
					nc += dir[1]
				}
			}
		}
	}
	return moves
}

func (g *Game) sideHasPieces(side int8) bool {
	for r := range boardSize {
		for c := range boardSize {
			if belongsToSide(g.board[r][c], side) {
				return true
			}
		}
	}
	return false
}

func (g *Game) sideHasLegalMove(side int8) bool {
	if g.sideHasCapture(side) {
		return true
	}
	for r := range boardSize {
		for c := range boardSize {
			piece := g.board[r][c]
			if !belongsToSide(piece, side) {
				continue
			}
			for _, dir := range allDirections {
				if !isKing(piece) {
					forward := -1
					if side == -1 {
						forward = 1
					}
					if dir[0] != forward {
						continue
					}
				}
				nr, nc := r+dir[0], c+dir[1]
				if inBounds(nr, nc) && g.board[nr][nc] == pieceEmpty {
					return true
				}
			}
		}
	}
	return false
}

func (g *Game) sideForPlayer(playerID int64) int8 {
	if playerID == g.whitePlayerID {
		return 1
	}
	if playerID == g.blackPlayerID {
		return -1
	}
	return 0
}

func initialBoard() [boardSize][boardSize]int8 {
	var b [boardSize][boardSize]int8
	for r := range 3 {
		for c := range boardSize {
			if (r+c)%2 == 1 {
				b[r][c] = pieceBlackMan
			}
		}
	}
	for r := 5; r < boardSize; r++ {
		for c := range boardSize {
			if (r+c)%2 == 1 {
				b[r][c] = pieceWhiteMan
			}
		}
	}
	return b
}

func parseMovePayload(raw json.RawMessage) (pos, pos, error) {
	var p movePayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return pos{}, pos{}, ErrInvalidMove
	}
	if len(p.From) != 2 || len(p.To) != 2 {
		return pos{}, pos{}, ErrInvalidMove
	}
	from := pos{r: p.From[0], c: p.From[1]}
	to := pos{r: p.To[0], c: p.To[1]}
	if !inBounds(from.r, from.c) || !inBounds(to.r, to.c) || from == to {
		return pos{}, pos{}, ErrInvalidMove
	}
	return from, to, nil
}

func maybePromote(piece int8, row int) int8 {
	if piece == pieceWhiteMan && row == 0 {
		return pieceWhiteKing
	}
	if piece == pieceBlackMan && row == boardSize-1 {
		return pieceBlackKing
	}
	return piece
}

func belongsToSide(piece int8, side int8) bool {
	return side != 0 && sideOf(piece) == side
}

func isEnemy(piece int8, side int8) bool {
	return piece != pieceEmpty && sideOf(piece) == -side
}

func sideOf(piece int8) int8 {
	if piece > 0 {
		return 1
	}
	if piece < 0 {
		return -1
	}
	return 0
}

func isKing(piece int8) bool {
	return piece == pieceWhiteKing || piece == pieceBlackKing
}

func inBounds(r int, c int) bool {
	return r >= 0 && r < boardSize && c >= 0 && c < boardSize
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func sign(v int) int {
	if v < 0 {
		return -1
	}
	return 1
}
