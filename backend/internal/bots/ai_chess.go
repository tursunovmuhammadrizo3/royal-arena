package bots

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/notnil/chess"

	gamechess "pvp-platform/backend/internal/games/chess"
)

const (
	chessMateScore        = 100000
	chessInf              = 1000000
	defaultAISearchBudget = 1200 * time.Millisecond
)

var pieceValues = map[chess.PieceType]int{
	chess.Pawn:   100,
	chess.Knight: 320,
	chess.Bishop: 330,
	chess.Rook:   500,
	chess.Queen:  900,
	chess.King:   20000,
}

var pawnPST = [64]int{
	0, 0, 0, 0, 0, 0, 0, 0,
	50, 50, 50, 50, 50, 50, 50, 50,
	10, 10, 20, 30, 30, 20, 10, 10,
	5, 5, 10, 27, 27, 10, 5, 5,
	0, 0, 0, 24, 24, 0, 0, 0,
	5, -5, -10, 0, 0, -10, -5, 5,
	5, 10, 10, -22, -22, 10, 10, 5,
	0, 0, 0, 0, 0, 0, 0, 0,
}

var knightPST = [64]int{
	-50, -40, -30, -30, -30, -30, -40, -50,
	-40, -20, 0, 0, 0, 0, -20, -40,
	-30, 0, 10, 15, 15, 10, 0, -30,
	-30, 5, 15, 20, 20, 15, 5, -30,
	-30, 0, 15, 20, 20, 15, 0, -30,
	-30, 5, 10, 15, 15, 10, 5, -30,
	-40, -20, 0, 5, 5, 0, -20, -40,
	-50, -40, -30, -30, -30, -30, -40, -50,
}

var bishopPST = [64]int{
	-20, -10, -10, -10, -10, -10, -10, -20,
	-10, 0, 0, 0, 0, 0, 0, -10,
	-10, 0, 5, 10, 10, 5, 0, -10,
	-10, 5, 5, 10, 10, 5, 5, -10,
	-10, 0, 10, 10, 10, 10, 0, -10,
	-10, 10, 10, 10, 10, 10, 10, -10,
	-10, 5, 0, 0, 0, 0, 5, -10,
	-20, -10, -10, -10, -10, -10, -10, -20,
}

var rookPST = [64]int{
	0, 0, 0, 0, 0, 0, 0, 0,
	5, 10, 10, 10, 10, 10, 10, 5,
	-5, 0, 0, 0, 0, 0, 0, -5,
	-5, 0, 0, 0, 0, 0, 0, -5,
	-5, 0, 0, 0, 0, 0, 0, -5,
	-5, 0, 0, 0, 0, 0, 0, -5,
	-5, 0, 0, 0, 0, 0, 0, -5,
	0, 0, 0, 5, 5, 0, 0, 0,
}

var queenPST = [64]int{
	-20, -10, -10, -5, -5, -10, -10, -20,
	-10, 0, 0, 0, 0, 0, 0, -10,
	-10, 0, 5, 5, 5, 5, 0, -10,
	-5, 0, 5, 5, 5, 5, 0, -5,
	0, 0, 5, 5, 5, 5, 0, -5,
	-10, 5, 5, 5, 5, 5, 0, -10,
	-10, 0, 5, 0, 0, 0, 0, -10,
	-20, -10, -10, -5, -5, -10, -10, -20,
}

var kingMidPST = [64]int{
	-30, -40, -40, -50, -50, -40, -40, -30,
	-30, -40, -40, -50, -50, -40, -40, -30,
	-30, -40, -40, -50, -50, -40, -40, -30,
	-30, -40, -40, -50, -50, -40, -40, -30,
	-20, -30, -30, -40, -40, -30, -30, -20,
	-10, -20, -20, -20, -20, -20, -20, -10,
	20, 20, 0, 0, 0, 0, 20, 20,
	20, 30, 10, 0, 0, 10, 30, 20,
}

type scoredChessMove struct {
	move  *chess.Move
	score int
}

type searchClock struct {
	deadline time.Time
	nodes    int
	aborted  bool
}

func newSearchClock(budget time.Duration) *searchClock {
	if budget <= 0 {
		budget = defaultAISearchBudget
	}
	if budget > 1500*time.Millisecond {
		budget = 1500 * time.Millisecond
	}
	return &searchClock{deadline: time.Now().Add(budget)}
}

func (c *searchClock) expired() bool {
	if c.aborted {
		return true
	}
	c.nodes++
	if c.nodes&63 == 0 && time.Now().After(c.deadline) {
		c.aborted = true
		return true
	}
	return false
}

func ChooseChessMove(view gamechess.PlayerView, mode SkillMode) (json.RawMessage, error) {
	return ChooseChessMoveWithBudget(view, mode, defaultAISearchBudget)
}

func ChooseChessMoveWithBudget(view gamechess.PlayerView, mode SkillMode, budget time.Duration) (json.RawMessage, error) {
	fenOpt, err := chess.FEN(view.FEN)
	if err != nil {
		return FallbackChessMove(view)
	}
	g := chess.NewGame(fenOpt)
	pos := g.Position()
	moves := pos.ValidMoves()
	if len(moves) == 0 {
		return FallbackChessMove(view)
	}
	if len(moves) == 1 {
		uci := strings.ToLower(chess.UCINotation{}.Encode(pos, moves[0]))
		if len(view.LegalMoves) > 0 && !slices.Contains(view.LegalMoves, uci) {
			return FallbackChessMove(view)
		}
		return json.Marshal(map[string]string{"uci": uci})
	}

	depth := 3
	useQuiescence := false
	switch mode {
	case SkillApex:
		depth = 4
		useQuiescence = true
	case SkillStrong:
		depth = 3
	case SkillGiveback:
		depth = 2
	}

	remainingMs := view.WhiteTimeMs
	if view.YourColor == "black" {
		remainingMs = view.BlackTimeMs
	}
	if remainingMs > 0 && remainingMs < 20000 && depth > 2 {
		depth = 2
		useQuiescence = false
	}

	ordered := orderChessMoves(pos, moves)
	clock := newSearchClock(budget)
	maximizing := pos.Turn() == chess.White
	scored := make([]scoredChessMove, 0, len(ordered))
	alpha := -chessInf

	for _, mv := range ordered {
		if clock.expired() {
			break
		}
		nextPos := pos.Update(mv)
		val := alphaBetaChess(nextPos, depth-1, -chessInf, chessInf, !maximizing, useQuiescence, 1, clock)
		if clock.aborted {
			break
		}
		if !maximizing {
			val = -val
		}
		if val > alpha {
			alpha = val
		}
		scored = append(scored, scoredChessMove{move: mv, score: val})
	}

	if len(scored) == 0 {
		return encodeBestLegalChessMove(pos, ordered, view.LegalMoves)
	}

	sort.Slice(scored, func(i, j int) bool {
		return scored[i].score > scored[j].score
	})

	chosen := scored[0].move
	if mode == SkillGiveback && len(scored) > 1 {
		limit := minInt(len(scored), 4)
		best := scored[0].score
		candidates := make([]*chess.Move, 0, limit)
		for i := 1; i < limit; i++ {
			if best-scored[i].score <= 220 {
				candidates = append(candidates, scored[i].move)
			}
		}
		if len(candidates) > 0 {
			idx, _ := cryptoRoll(int64(len(candidates)))
			chosen = candidates[idx]
		}
	}

	uci := strings.ToLower(chess.UCINotation{}.Encode(pos, chosen))
	if len(view.LegalMoves) > 0 && !slices.Contains(view.LegalMoves, uci) {
		return FallbackChessMove(view)
	}
	return json.Marshal(map[string]string{"uci": uci})
}

func FallbackChessMove(view gamechess.PlayerView) (json.RawMessage, error) {
	if len(view.LegalMoves) > 0 {
		return json.Marshal(map[string]string{"uci": view.LegalMoves[0]})
	}
	fenOpt, err := chess.FEN(view.FEN)
	if err != nil {
		return json.Marshal(map[string]string{})
	}
	pos := chess.NewGame(fenOpt).Position()
	moves := pos.ValidMoves()
	if len(moves) == 0 {
		return json.Marshal(map[string]string{})
	}
	ordered := orderChessMoves(pos, moves)
	uci := strings.ToLower(chess.UCINotation{}.Encode(pos, ordered[0]))
	return json.Marshal(map[string]string{"uci": uci})
}

func encodeBestLegalChessMove(pos *chess.Position, ordered []*chess.Move, legalMoves []string) (json.RawMessage, error) {
	notation := chess.UCINotation{}
	for _, mv := range ordered {
		uci := strings.ToLower(notation.Encode(pos, mv))
		if len(legalMoves) == 0 || slices.Contains(legalMoves, uci) {
			return json.Marshal(map[string]string{"uci": uci})
		}
	}
	if len(legalMoves) > 0 {
		return json.Marshal(map[string]string{"uci": legalMoves[0]})
	}
	return json.Marshal(map[string]string{})
}

func alphaBetaChess(pos *chess.Position, depth int, alpha int, beta int, maximizing bool, useQuiescence bool, ply int, clock *searchClock) int {
	if clock.expired() {
		return evaluateChessPosition(pos)
	}
	status := pos.Status()
	if status == chess.Checkmate {
		if maximizing {
			return -chessMateScore + ply
		}
		return chessMateScore - ply
	}
	if status == chess.Stalemate || status == chess.DrawOffer || status == chess.InsufficientMaterial || status == chess.FiftyMoveRule || status == chess.ThreefoldRepetition {
		return 0
	}
	if depth <= 0 {
		if useQuiescence {
			return quiescenceChess(pos, alpha, beta, maximizing, 2, clock)
		}
		return evaluateChessPosition(pos)
	}

	moves := orderChessMoves(pos, pos.ValidMoves())
	if len(moves) == 0 {
		return evaluateChessPosition(pos)
	}

	if maximizing {
		best := -chessInf
		for _, mv := range moves {
			val := alphaBetaChess(pos.Update(mv), depth-1, alpha, beta, false, useQuiescence, ply+1, clock)
			if val > best {
				best = val
			}
			if best > alpha {
				alpha = best
			}
			if alpha >= beta || clock.aborted {
				break
			}
		}
		return best
	}

	best := chessInf
	for _, mv := range moves {
		val := alphaBetaChess(pos.Update(mv), depth-1, alpha, beta, true, useQuiescence, ply+1, clock)
		if val < best {
			best = val
		}
		if best < beta {
			beta = best
		}
		if alpha >= beta || clock.aborted {
			break
		}
	}
	return best
}

func quiescenceChess(pos *chess.Position, alpha int, beta int, maximizing bool, qDepth int, clock *searchClock) int {
	standPat := evaluateChessPosition(pos)
	if qDepth <= 0 || clock.expired() {
		return standPat
	}

	if maximizing {
		if standPat >= beta {
			return beta
		}
		if alpha < standPat {
			alpha = standPat
		}
		for _, mv := range pos.ValidMoves() {
			if !mv.HasTag(chess.Capture) && mv.Promo() == chess.NoPieceType {
				continue
			}
			score := quiescenceChess(pos.Update(mv), alpha, beta, false, qDepth-1, clock)
			if score >= beta {
				return beta
			}
			if score > alpha {
				alpha = score
			}
			if clock.aborted {
				break
			}
		}
		return alpha
	}

	if standPat <= alpha {
		return alpha
	}
	if beta > standPat {
		beta = standPat
	}
	for _, mv := range pos.ValidMoves() {
		if !mv.HasTag(chess.Capture) && mv.Promo() == chess.NoPieceType {
			continue
		}
		score := quiescenceChess(pos.Update(mv), alpha, beta, true, qDepth-1, clock)
		if score <= alpha {
			return alpha
		}
		if score < beta {
			beta = score
		}
		if clock.aborted {
			break
		}
	}
	return beta
}

func orderChessMoves(pos *chess.Position, moves []*chess.Move) []*chess.Move {
	board := pos.Board()
	scored := make([]scoredChessMove, len(moves))
	for i, mv := range moves {
		s := 0
		if mv.HasTag(chess.Capture) {
			victim := board.Piece(mv.S2())
			attacker := board.Piece(mv.S1())
			s += 1000 + pieceValues[victim.Type()] - pieceValues[attacker.Type()]/10
		}
		if mv.Promo() != chess.NoPieceType {
			s += pieceValues[mv.Promo()]
		}
		if mv.HasTag(chess.Check) {
			s += 250
		}
		scored[i] = scoredChessMove{move: mv, score: s}
	}
	sort.Slice(scored, func(i, j int) bool {
		return scored[i].score > scored[j].score
	})
	ordered := make([]*chess.Move, len(moves))
	for i, item := range scored {
		ordered[i] = item.move
	}
	return ordered
}

func evaluateChessPosition(pos *chess.Position) int {
	board := pos.Board()
	sqMap := board.SquareMap()
	score := 0
	for sq, piece := range sqMap {
		if piece == chess.NoPiece {
			continue
		}
		val := pieceValues[piece.Type()] + pstScore(piece, sq)
		file := int(sq.File())
		rank := int(sq.Rank())
		if (file == 3 || file == 4) && (rank == 3 || rank == 4) {
			val += 15
		}
		if piece.Color() == chess.White {
			score += val
		} else {
			score -= val
		}
	}
	return score
}

func pstScore(piece chess.Piece, sq chess.Square) int {
	file := int(sq.File())
	rank := int(sq.Rank())
	var idx int
	if piece.Color() == chess.White {
		idx = (7-rank)*8 + file
	} else {
		idx = rank*8 + file
	}
	if idx < 0 || idx >= 64 {
		return 0
	}
	switch piece.Type() {
	case chess.Pawn:
		return pawnPST[idx]
	case chess.Knight:
		return knightPST[idx]
	case chess.Bishop:
		return bishopPST[idx]
	case chess.Rook:
		return rookPST[idx]
	case chess.Queen:
		return queenPST[idx]
	case chess.King:
		return kingMidPST[idx]
	default:
		return 0
	}
}

func minInt(a int, b int) int {
	if a < b {
		return a
	}
	return b
}
