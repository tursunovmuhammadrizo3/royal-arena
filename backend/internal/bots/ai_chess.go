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
	defaultAISearchBudget = 1800 * time.Millisecond
	maxChessSearchPly     = 16
)

var pieceValues = map[chess.PieceType]int{
	chess.Pawn:   100,
	chess.Knight: 320,
	chess.Bishop: 335,
	chess.Rook:   500,
	chess.Queen:  920,
	chess.King:   20000,
}

var pawnPST = [64]int{
	0, 0, 0, 0, 0, 0, 0, 0,
	50, 50, 50, 50, 50, 50, 50, 50,
	12, 12, 22, 32, 32, 22, 12, 12,
	6, 6, 12, 28, 28, 12, 6, 6,
	0, 2, 6, 26, 26, 6, 2, 0,
	5, -4, -8, 2, 2, -8, -4, 5,
	5, 10, 10, -22, -22, 10, 10, 5,
	0, 0, 0, 0, 0, 0, 0, 0,
}

var knightPST = [64]int{
	-50, -40, -30, -30, -30, -30, -40, -50,
	-40, -20, 0, 0, 0, 0, -20, -40,
	-30, 0, 12, 16, 16, 12, 0, -30,
	-30, 6, 16, 22, 22, 16, 6, -30,
	-30, 2, 16, 22, 22, 16, 2, -30,
	-30, 6, 12, 16, 16, 12, 6, -30,
	-40, -20, 0, 6, 6, 0, -20, -40,
	-50, -40, -30, -30, -30, -30, -40, -50,
}

var bishopPST = [64]int{
	-20, -10, -10, -10, -10, -10, -10, -20,
	-10, 2, 0, 0, 0, 0, 2, -10,
	-10, 0, 6, 12, 12, 6, 0, -10,
	-10, 6, 6, 12, 12, 6, 6, -10,
	-10, 2, 12, 12, 12, 12, 2, -10,
	-10, 10, 10, 10, 10, 10, 10, -10,
	-10, 6, 0, 0, 0, 0, 6, -10,
	-20, -10, -10, -10, -10, -10, -10, -20,
}

var rookPST = [64]int{
	0, 0, 0, 0, 0, 0, 0, 0,
	6, 12, 12, 12, 12, 12, 12, 6,
	-4, 0, 0, 0, 0, 0, 0, -4,
	-4, 0, 0, 0, 0, 0, 0, -4,
	-4, 0, 0, 0, 0, 0, 0, -4,
	-4, 0, 0, 0, 0, 0, 0, -4,
	-4, 0, 0, 0, 0, 0, 0, -4,
	0, 0, 2, 8, 8, 2, 0, 0,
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
	20, 32, 12, 0, 0, 12, 32, 20,
}

var kingEndPST = [64]int{
	-50, -40, -30, -20, -20, -30, -40, -50,
	-30, -20, -10, 0, 0, -10, -20, -30,
	-30, -10, 20, 30, 30, 20, -10, -30,
	-30, -10, 30, 40, 40, 30, -10, -30,
	-30, -10, 30, 40, 40, 30, -10, -30,
	-30, -10, 20, 30, 30, 20, -10, -30,
	-30, -30, 0, 0, 0, 0, -30, -30,
	-50, -30, -30, -30, -30, -30, -30, -50,
}

var chessOpeningBook = map[string][]string{
	"rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq":                  {"e2e4", "d2d4", "g1f3", "c2c4"},
	"rnbqkbnr/pppppppp/8/8/4P3/8/PPPP1PPP/RNBQKBNR b KQkq":                {"e7e5", "c7c5", "e7e6", "c7c6"},
	"rnbqkbnr/pppppppp/8/8/3P4/8/PPP1PPPP/RNBQKBNR b KQkq":                {"d7d5", "g8f6"},
	"rnbqkbnr/pppppppp/8/8/2P5/8/PP1PPPPP/RNBQKBNR b KQkq":                {"e7e5", "c7c5", "g8f6"},
	"rnbqkbnr/pppppppp/8/8/8/5N2/PPPPPPPP/RNBQKB1R b KQkq":                {"d7d5", "g8f6", "c7c5"},
	"rnbqkbnr/pppp1ppp/8/4p3/4P3/8/PPPP1PPP/RNBQKBNR w KQkq":              {"g1f3"},
	"rnbqkbnr/pppp1ppp/8/4p3/4P3/5N2/PPPP1PPP/RNBQKB1R b KQkq":            {"b8c6"},
	"r1bqkbnr/pppp1ppp/2n5/4p3/4P3/5N2/PPPP1PPP/RNBQKB1R w KQkq":          {"f1b5", "f1c4"},
	"r1bqkbnr/pppp1ppp/2n5/1B2p3/4P3/5N2/PPPP1PPP/RNBQK2R b KQkq":         {"a7a6", "g8f6"},
	"r1bqkbnr/pppp1ppp/2n5/4p3/2B1P3/5N2/PPPP1PPP/RNBQK2R b KQkq":         {"f8c5", "g8f6"},
	"r1bqk1nr/pppp1ppp/2n5/2b1p3/2B1P3/5N2/PPPP1PPP/RNBQK2R w KQkq":       {"c2c3", "e1g1", "d2d3"},
	"rnbqkbnr/pp1ppppp/8/2p5/4P3/8/PPPP1PPP/RNBQKBNR w KQkq":              {"g1f3"},
	"rnbqkbnr/pp1ppppp/8/2p5/4P3/5N2/PPPP1PPP/RNBQKB1R b KQkq":            {"d7d6", "b8c6", "e7e6"},
	"rnbqkbnr/pp2pppp/3p4/2p5/4P3/5N2/PPPP1PPP/RNBQKB1R w KQkq":           {"d2d4"},
	"rnbqkbnr/pp2pppp/3p4/2p5/3PP3/5N2/PPP2PPP/RNBQKB1R b KQkq":           {"c5d4"},
	"rnbqkbnr/ppp1pppp/8/3p4/3P4/8/PPP1PPPP/RNBQKBNR w KQkq":              {"c2c4"},
	"rnbqkbnr/ppp1pppp/8/3p4/2PP4/8/PP2PPPP/RNBQKBNR b KQkq":              {"e7e6", "c7c6"},
	"rnbqkbnr/ppp2ppp/4p3/3p4/2PP4/8/PP2PPPP/RNBQKBNR w KQkq":             {"b1c3", "g1f3"},
	"rnbqkbnr/pp2pppp/2p5/3p4/2PP4/8/PP2PPPP/RNBQKBNR w KQkq":             {"g1f3", "b1c3"},
	"rnbqkbnr/pppp1ppp/4p3/8/4P3/8/PPPP1PPP/RNBQKBNR w KQkq":              {"d2d4"},
	"rnbqkbnr/pppp1ppp/4p3/8/3PP3/8/PPP2PPP/RNBQKBNR b KQkq":              {"d7d5"},
	"rnbqkbnr/pp1ppppp/2p5/8/4P3/8/PPPP1PPP/RNBQKBNR w KQkq":              {"d2d4"},
	"rnbqkbnr/pp1ppppp/2p5/8/3PP3/8/PPP2PPP/RNBQKBNR b KQkq":              {"d7d5"},
	"rnbqkb1r/pppppppp/5n2/8/3P4/8/PPP1PPPP/RNBQKBNR w KQkq":              {"c2c4", "g1f3"},
	"rnbqkb1r/pppppppp/5n2/8/2PP4/8/PP2PPPP/RNBQKBNR b KQkq":              {"e7e6", "g7g6"},
	"r1bqkbnr/1ppp1ppp/p1n5/4p3/B3P3/5N2/PPPP1PPP/RNBQK2R b KQkq":         {"g8f6"},
	"r1bqkb1r/1ppp1ppp/p1n2n2/4p3/B3P3/5N2/PPPP1PPP/RNBQK2R w KQkq":       {"e1g1"},
}

type scoredChessMove struct {
	move  *chess.Move
	score int
}

type killerTable [maxChessSearchPly][2]string

func (k *killerTable) record(ply int, uci string) {
	if ply < 0 || ply >= maxChessSearchPly || uci == "" {
		return
	}
	if k[ply][0] == uci {
		return
	}
	k[ply][1] = k[ply][0]
	k[ply][0] = uci
}

func (k *killerTable) matches(ply int, uci string) int {
	if ply < 0 || ply >= maxChessSearchPly || uci == "" {
		return 0
	}
	if k[ply][0] == uci {
		return 2
	}
	if k[ply][1] == uci {
		return 1
	}
	return 0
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
	if budget > defaultAISearchBudget {
		budget = defaultAISearchBudget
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

	notation := chess.UCINotation{}
	if len(moves) == 1 {
		uci := strings.ToLower(notation.Encode(pos, moves[0]))
		if len(view.LegalMoves) > 0 && !slices.Contains(view.LegalMoves, uci) {
			return FallbackChessMove(view)
		}
		return json.Marshal(map[string]string{"uci": uci})
	}

	if mode != SkillGiveback && view.MoveCount <= 6 {
		if bookUCI, ok := lookupOpeningBookMove(pos, view.FEN, moves, view.LegalMoves); ok {
			return json.Marshal(map[string]string{"uci": bookUCI})
		}
	}

	maxDepth := 5
	maxQDepth := 4
	switch mode {
	case SkillApex:
		maxDepth = 5
		maxQDepth = 4
	case SkillStrong:
		maxDepth = 4
		maxQDepth = 3
	case SkillGiveback:
		maxDepth = 2
		maxQDepth = 0
	}

	remainingMs := view.WhiteTimeMs
	if view.YourColor == "black" {
		remainingMs = view.BlackTimeMs
	}
	if remainingMs > 0 && remainingMs < 15000 {
		if maxDepth > 3 {
			maxDepth = 3
		}
		if budget > 500*time.Millisecond {
			budget = 500 * time.Millisecond
		}
	} else if remainingMs > 0 && remainingMs < 35000 && maxDepth > 4 {
		maxDepth = 4
		if budget > 1000*time.Millisecond {
			budget = 1000 * time.Millisecond
		}
	}

	clock := newSearchClock(budget)
	maximizing := pos.Turn() == chess.White
	killers := &killerTable{}
	pvMoveUCI := ""
	var completedBest *chess.Move
	var completedScores []scoredChessMove
	var firstIterPartial []scoredChessMove

	for depth := 1; depth <= maxDepth; depth++ {
		if depth > 1 && clock.expired() {
			break
		}
		ordered := orderChessMoves(pos, moves, pvMoveUCI, killers, 0)
		iterScores := make([]scoredChessMove, 0, len(ordered))
		alpha := -chessInf
		beta := chessInf
		abortedThisDepth := false

		for _, mv := range ordered {
			if depth > 1 && clock.expired() {
				abortedThisDepth = true
				break
			}
			nextPos := pos.Update(mv)
			var rawScore int
			if maximizing {
				rawScore = alphaBetaChess(nextPos, depth-1, alpha, beta, false, maxQDepth, 1, killers, clock)
			} else {
				rawScore = alphaBetaChess(nextPos, depth-1, -beta, -alpha, true, maxQDepth, 1, killers, clock)
			}
			if depth > 1 && clock.aborted {
				abortedThisDepth = true
				break
			}
			heroScore := rawScore
			if !maximizing {
				heroScore = -rawScore
			}
			if heroScore > alpha {
				alpha = heroScore
			}
			iterScores = append(iterScores, scoredChessMove{move: mv, score: heroScore})
			if heroScore >= chessMateScore-maxChessSearchPly {
				break
			}
		}

		if depth == 1 && len(iterScores) > 0 {
			firstIterPartial = iterScores
		}
		if abortedThisDepth || len(iterScores) == 0 {
			break
		}

		sort.SliceStable(iterScores, func(i, j int) bool {
			return iterScores[i].score > iterScores[j].score
		})
		completedScores = iterScores
		completedBest = iterScores[0].move
		pvMoveUCI = strings.ToLower(notation.Encode(pos, completedBest))

		if iterScores[0].score >= chessMateScore-maxChessSearchPly {
			break
		}
	}

	chosen := completedBest
	if chosen == nil && len(firstIterPartial) > 0 {
		sort.SliceStable(firstIterPartial, func(i, j int) bool {
			return firstIterPartial[i].score > firstIterPartial[j].score
		})
		chosen = firstIterPartial[0].move
	}
	if chosen == nil {
		ordered := orderChessMoves(pos, moves, "", nil, 0)
		return encodeBestLegalChessMove(pos, ordered, view.LegalMoves)
	}

	if mode == SkillGiveback && len(completedScores) > 1 {
		limit := minInt(len(completedScores), 4)
		best := completedScores[0].score
		candidates := make([]*chess.Move, 0, limit)
		for i := 1; i < limit; i++ {
			if best-completedScores[i].score <= 220 {
				candidates = append(candidates, completedScores[i].move)
			}
		}
		if len(candidates) > 0 {
			idx, _ := cryptoRoll(int64(len(candidates)))
			chosen = candidates[idx]
		}
	}

	uci := strings.ToLower(notation.Encode(pos, chosen))
	if len(view.LegalMoves) > 0 && !slices.Contains(view.LegalMoves, uci) {
		return FallbackChessMove(view)
	}
	return json.Marshal(map[string]string{"uci": uci})
}

func lookupOpeningBookMove(pos *chess.Position, fen string, moves []*chess.Move, legalMoves []string) (string, bool) {
	fields := strings.Fields(strings.TrimSpace(fen))
	if len(fields) < 3 {
		return "", false
	}
	key := fields[0] + " " + fields[1] + " " + fields[2]
	candidates, ok := chessOpeningBook[key]
	if !ok || len(candidates) == 0 {
		return "", false
	}
	notation := chess.UCINotation{}
	valid := make(map[string]struct{}, len(moves))
	for _, mv := range moves {
		uci := strings.ToLower(notation.Encode(pos, mv))
		if len(legalMoves) == 0 || slices.Contains(legalMoves, uci) {
			valid[uci] = struct{}{}
		}
	}
	matching := make([]string, 0, len(candidates))
	for _, cand := range candidates {
		if _, exists := valid[cand]; exists {
			matching = append(matching, cand)
		}
	}
	if len(matching) == 0 {
		return "", false
	}
	idx, _ := cryptoRoll(int64(len(matching)))
	return matching[idx], true
}

func FallbackChessMove(view gamechess.PlayerView) (json.RawMessage, error) {
	fenOpt, err := chess.FEN(view.FEN)
	if err == nil {
		pos := chess.NewGame(fenOpt).Position()
		moves := pos.ValidMoves()
		if len(moves) > 0 {
			ordered := orderChessMoves(pos, moves, "", nil, 0)
			return encodeBestLegalChessMove(pos, ordered, view.LegalMoves)
		}
	}
	if len(view.LegalMoves) > 0 {
		return json.Marshal(map[string]string{"uci": view.LegalMoves[0]})
	}
	return json.Marshal(map[string]string{})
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

func alphaBetaChess(pos *chess.Position, depth int, alpha int, beta int, maximizing bool, maxQDepth int, ply int, killers *killerTable, clock *searchClock) int {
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
		if maxQDepth > 0 {
			return quiescenceChess(pos, alpha, beta, maximizing, maxQDepth, clock)
		}
		return evaluateChessPosition(pos)
	}

	moves := orderChessMoves(pos, pos.ValidMoves(), "", killers, ply)
	if len(moves) == 0 {
		return evaluateChessPosition(pos)
	}
	notation := chess.UCINotation{}

	if maximizing {
		best := -chessInf
		for _, mv := range moves {
			val := alphaBetaChess(pos.Update(mv), depth-1, alpha, beta, false, maxQDepth, ply+1, killers, clock)
			if val > best {
				best = val
			}
			if best > alpha {
				alpha = best
			}
			if alpha >= beta {
				if !mv.HasTag(chess.Capture) && mv.Promo() == chess.NoPieceType && killers != nil {
					killers.record(ply, strings.ToLower(notation.Encode(pos, mv)))
				}
				break
			}
			if clock.aborted {
				break
			}
		}
		return best
	}

	best := chessInf
	for _, mv := range moves {
		val := alphaBetaChess(pos.Update(mv), depth-1, alpha, beta, true, maxQDepth, ply+1, killers, clock)
		if val < best {
			best = val
		}
		if best < beta {
			beta = best
		}
		if alpha >= beta {
			if !mv.HasTag(chess.Capture) && mv.Promo() == chess.NoPieceType && killers != nil {
				killers.record(ply, strings.ToLower(notation.Encode(pos, mv)))
			}
			break
		}
		if clock.aborted {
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
		tactical := orderTacticalMoves(pos)
		for _, mv := range tactical {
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
	tactical := orderTacticalMoves(pos)
	for _, mv := range tactical {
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

func orderTacticalMoves(pos *chess.Position) []*chess.Move {
	moves := pos.ValidMoves()
	board := pos.Board()
	scored := make([]scoredChessMove, 0, len(moves)/2+1)
	for _, mv := range moves {
		if !mv.HasTag(chess.Capture) && mv.Promo() == chess.NoPieceType {
			continue
		}
		s := 0
		if mv.HasTag(chess.Capture) {
			victim := board.Piece(mv.S2())
			attacker := board.Piece(mv.S1())
			s += pieceValues[victim.Type()]*10 - pieceValues[attacker.Type()]
		}
		if mv.Promo() != chess.NoPieceType {
			s += pieceValues[mv.Promo()] * 10
		}
		scored = append(scored, scoredChessMove{move: mv, score: s})
	}
	sort.Slice(scored, func(i, j int) bool {
		return scored[i].score > scored[j].score
	})
	out := make([]*chess.Move, len(scored))
	for i, item := range scored {
		out[i] = item.move
	}
	return out
}

func orderChessMoves(pos *chess.Position, moves []*chess.Move, pvMoveUCI string, killers *killerTable, ply int) []*chess.Move {
	board := pos.Board()
	notation := chess.UCINotation{}
	scored := make([]scoredChessMove, len(moves))
	for i, mv := range moves {
		s := 0
		uci := ""
		if pvMoveUCI != "" || killers != nil {
			uci = strings.ToLower(notation.Encode(pos, mv))
		}
		if pvMoveUCI != "" && uci == pvMoveUCI {
			s += 100000
		}
		if mv.HasTag(chess.Capture) {
			victim := board.Piece(mv.S2())
			attacker := board.Piece(mv.S1())
			s += 10000 + pieceValues[victim.Type()]*10 - pieceValues[attacker.Type()]
		}
		if mv.Promo() != chess.NoPieceType {
			s += 9000 + pieceValues[mv.Promo()]*10
		}
		if mv.HasTag(chess.Check) {
			s += 3000
		}
		if killers != nil && !mv.HasTag(chess.Capture) && mv.Promo() == chess.NoPieceType {
			switch killers.matches(ply, uci) {
			case 2:
				s += 5000
			case 1:
				s += 4500
			}
		}
		if mv.HasTag(chess.KingSideCastle) || mv.HasTag(chess.QueenSideCastle) {
			s += 600
		}
		destFile := int(mv.S2().File())
		destRank := int(mv.S2().Rank())
		if (destFile == 3 || destFile == 4) && (destRank == 3 || destRank == 4) {
			s += 40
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
	nonPawnMaterial := 0
	whiteBishops := 0
	blackBishops := 0
	whiteKingSq := chess.NoSquare
	blackKingSq := chess.NoSquare
	var whitePawns [8]int
	var blackPawns [8]int

	for sq, piece := range sqMap {
		if piece == chess.NoPiece {
			continue
		}
		pt := piece.Type()
		if pt != chess.Pawn && pt != chess.King {
			nonPawnMaterial += pieceValues[pt]
		}
		if pt == chess.Bishop {
			if piece.Color() == chess.White {
				whiteBishops++
			} else {
				blackBishops++
			}
		} else if pt == chess.King {
			if piece.Color() == chess.White {
				whiteKingSq = sq
			} else {
				blackKingSq = sq
			}
		} else if pt == chess.Pawn {
			f := int(sq.File())
			r := int(sq.Rank())
			if piece.Color() == chess.White {
				if r > whitePawns[f] {
					whitePawns[f] = r
				}
			} else {
				if blackPawns[f] == 0 || r < blackPawns[f] {
					blackPawns[f] = r
				}
			}
		}
	}

	isEndgame := nonPawnMaterial <= 2600
	score := 0

	for sq, piece := range sqMap {
		if piece == chess.NoPiece {
			continue
		}
		val := pieceValues[piece.Type()] + pstScore(piece, sq, isEndgame)
		file := int(sq.File())
		rank := int(sq.Rank())
		if (file == 3 || file == 4) && (rank == 3 || rank == 4) {
			val += 18
		}
		if piece.Type() == chess.Pawn {
			val += passedPawnBonus(piece.Color(), file, rank, whitePawns, blackPawns)
		}
		if piece.Color() == chess.White {
			score += val
		} else {
			score -= val
		}
	}

	if whiteBishops >= 2 {
		score += 30
	}
	if blackBishops >= 2 {
		score -= 30
	}
	if !isEndgame {
		score += kingSafetyScore(whiteKingSq, chess.White, whitePawns)
		score -= kingSafetyScore(blackKingSq, chess.Black, blackPawns)
	}
	return score
}

func passedPawnBonus(color chess.Color, file int, rank int, whitePawns [8]int, blackPawns [8]int) int {
	if color == chess.White {
		for df := -1; df <= 1; df++ {
			nf := file + df
			if nf >= 0 && nf < 8 && blackPawns[nf] > rank {
				return 0
			}
		}
		return rank * 12
	}
	for df := -1; df <= 1; df++ {
		nf := file + df
		if nf >= 0 && nf < 8 && whitePawns[nf] > 0 && whitePawns[nf] < rank {
			return 0
		}
	}
	return (7 - rank) * 12
}

func kingSafetyScore(kingSq chess.Square, color chess.Color, ownPawns [8]int) int {
	if kingSq == chess.NoSquare {
		return 0
	}
	file := int(kingSq.File())
	rank := int(kingSq.Rank())
	bonus := 0
	if color == chess.White && rank <= 1 {
		for df := -1; df <= 1; df++ {
			nf := file + df
			if nf < 0 || nf > 7 {
				continue
			}
			if ownPawns[nf] == 1 || ownPawns[nf] == 2 {
				bonus += 15
			} else {
				bonus -= 20
			}
		}
	} else if color == chess.Black && rank >= 6 {
		for df := -1; df <= 1; df++ {
			nf := file + df
			if nf < 0 || nf > 7 {
				continue
			}
			if ownPawns[nf] == 6 || ownPawns[nf] == 5 {
				bonus += 15
			} else {
				bonus -= 20
			}
		}
	}
	return bonus
}

func pstScore(piece chess.Piece, sq chess.Square, isEndgame bool) int {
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
		if isEndgame {
			return kingEndPST[idx]
		}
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
