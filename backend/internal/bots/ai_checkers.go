package bots

import (
	"encoding/json"
	"sort"
	"time"

	"pvp-platform/backend/internal/games/checkers"
)

const (
	checkersInf                 = 1000000
	defaultCheckersSearchBudget = 1500 * time.Millisecond
)

type checkersMoveScore struct {
	move  checkers.LegalMove
	score int
}

type checkersStep struct {
	move     checkers.LegalMove
	captured [2]int
	hasCap   bool
}

func ChooseCheckersMove(view checkers.PlayerView, mode SkillMode) (json.RawMessage, error) {
	return ChooseCheckersMoveWithBudget(view, mode, defaultCheckersSearchBudget)
}

func ChooseCheckersMoveWithBudget(view checkers.PlayerView, mode SkillMode, budget time.Duration) (json.RawMessage, error) {
	legal := filterCheckersLegalMoves(view)
	if len(legal) == 0 {
		return json.Marshal(map[string]any{})
	}
	if len(legal) == 1 {
		return encodeCheckersMove(legal[0])
	}

	isWhite := view.YouAre == "white"
	var depths []int
	switch mode {
	case SkillApex:
		depths = []int{2, 4, 6, 8}
	case SkillStrong:
		depths = []int{2, 4, 6}
	case SkillGiveback:
		depths = []int{2, 3}
	default:
		depths = []int{2, 4, 6, 8}
	}

	clock := newSearchClock(budget)
	var completedBest *checkers.LegalMove
	var completedScores []checkersMoveScore
	var firstIterPartial []checkersMoveScore
	var pvMove *checkers.LegalMove

	for iterIdx, depth := range depths {
		if iterIdx > 0 && clock.expired() {
			break
		}
		ordered := orderCheckersLegalMoves(view.Board, legal, isWhite, pvMove)
		iterScores := make([]checkersMoveScore, 0, len(ordered))
		alpha := -checkersInf
		beta := checkersInf
		abortedThisDepth := false

		for _, mv := range ordered {
			if iterIdx > 0 && clock.expired() {
				abortedThisDepth = true
				break
			}
			var blocked [8][8]bool
			nextBoard, nextForced, nextTurnWhite := applyCheckersStep(view.Board, &blocked, mv, isWhite)
			val := alphaBetaCheckers(nextBoard, blocked, nextForced, depth-1, alpha, beta, nextTurnWhite, isWhite, clock)
			if iterIdx > 0 && clock.aborted {
				abortedThisDepth = true
				break
			}
			if val > alpha {
				alpha = val
			}
			iterScores = append(iterScores, checkersMoveScore{move: mv, score: val})
		}

		if iterIdx == 0 && len(iterScores) > 0 {
			firstIterPartial = iterScores
		}
		if abortedThisDepth || len(iterScores) == 0 {
			break
		}

		sort.SliceStable(iterScores, func(i, j int) bool {
			return iterScores[i].score > iterScores[j].score
		})
		completedScores = iterScores
		bestCopy := iterScores[0].move
		completedBest = &bestCopy
		pvCopy := iterScores[0].move
		pvMove = &pvCopy
		if iterScores[0].score >= 49000 {
			break
		}
	}

	var chosen checkers.LegalMove
	if completedBest != nil {
		chosen = *completedBest
	} else if len(firstIterPartial) > 0 {
		sort.SliceStable(firstIterPartial, func(i, j int) bool {
			return firstIterPartial[i].score > firstIterPartial[j].score
		})
		chosen = firstIterPartial[0].move
	} else {
		return FallbackCheckersMove(view)
	}

	if mode == SkillGiveback && len(completedScores) > 1 {
		limit := minInt(len(completedScores), 3)
		best := completedScores[0].score
		candidates := make([]checkers.LegalMove, 0, limit)
		for i := 1; i < limit; i++ {
			if best-completedScores[i].score <= 150 {
				candidates = append(candidates, completedScores[i].move)
			}
		}
		if len(candidates) > 0 {
			idx, _ := cryptoRoll(int64(len(candidates)))
			chosen = candidates[idx]
		}
	}

	if !containsCheckersMove(legal, chosen) {
		return FallbackCheckersMove(view)
	}
	return encodeCheckersMove(chosen)
}

func FallbackCheckersMove(view checkers.PlayerView) (json.RawMessage, error) {
	legal := filterCheckersLegalMoves(view)
	if len(legal) == 0 {
		return json.Marshal(map[string]any{})
	}
	for _, mv := range legal {
		if mv.Capture {
			return encodeCheckersMove(mv)
		}
	}
	return encodeCheckersMove(legal[0])
}

func filterCheckersLegalMoves(view checkers.PlayerView) []checkers.LegalMove {
	if len(view.LegalMoves) == 0 {
		return nil
	}
	forced := view.MustContinueFrom
	if forced == nil {
		forced = view.ForcedPiece
	}
	if forced == nil {
		return view.LegalMoves
	}
	filtered := make([]checkers.LegalMove, 0, len(view.LegalMoves))
	for _, mv := range view.LegalMoves {
		if mv.From == *forced {
			filtered = append(filtered, mv)
		}
	}
	if len(filtered) > 0 {
		return filtered
	}
	return view.LegalMoves
}

func containsCheckersMove(moves []checkers.LegalMove, target checkers.LegalMove) bool {
	for _, mv := range moves {
		if mv.From == target.From && mv.To == target.To {
			return true
		}
	}
	return false
}

func encodeCheckersMove(mv checkers.LegalMove) (json.RawMessage, error) {
	return json.Marshal(map[string]any{
		"from": []int{mv.From[0], mv.From[1]},
		"to":   []int{mv.To[0], mv.To[1]},
	})
}

func orderCheckersLegalMoves(board [8][8]int8, moves []checkers.LegalMove, isWhite bool, pvMove *checkers.LegalMove) []checkers.LegalMove {
	scored := make([]checkersMoveScore, len(moves))
	for i, mv := range moves {
		s := 0
		if pvMove != nil && mv.From == pvMove.From && mv.To == pvMove.To {
			s += 10000
		}
		if mv.Capture {
			s += 2000
		}
		piece := board[mv.From[0]][mv.From[1]]
		if isWhite && piece == 1 && mv.To[0] == 0 {
			s += 1200
		} else if !isWhite && piece == -1 && mv.To[0] == 7 {
			s += 1200
		}
		if mv.To[0] >= 2 && mv.To[0] <= 5 && mv.To[1] >= 2 && mv.To[1] <= 5 {
			s += 30
		}
		scored[i] = checkersMoveScore{move: mv, score: s}
	}
	sort.Slice(scored, func(i, j int) bool {
		return scored[i].score > scored[j].score
	})
	out := make([]checkers.LegalMove, len(scored))
	for i, item := range scored {
		out[i] = item.move
	}
	return out
}

func alphaBetaCheckers(board [8][8]int8, blocked [8][8]bool, forced *[2]int, depth int, alpha int, beta int, turnWhite bool, heroWhite bool, clock *searchClock) int {
	if (depth <= 0 && forced == nil) || clock.expired() {
		return evaluateCheckersBoard(board, heroWhite)
	}

	var steps []checkersStep
	if forced != nil {
		steps = generateCheckersCapturesFrom(board, blocked, forced[0], forced[1], turnWhite)
		if len(steps) == 0 {
			clearBlocked := clearBlockedPieces(board, blocked)
			var emptyBlocked [8][8]bool
			return alphaBetaCheckers(clearBlocked, emptyBlocked, nil, depth-1, alpha, beta, !turnWhite, heroWhite, clock)
		}
	} else {
		steps = generateCheckersSteps(board, turnWhite)
		if len(steps) == 0 {
			if turnWhite == heroWhite {
				return -50000 - depth
			}
			return 50000 + depth
		}
	}

	maximizing := turnWhite == heroWhite
	if maximizing {
		best := -checkersInf
		for _, st := range steps {
			nextBlocked := blocked
			nextBoard, nextForced, nextTurnWhite := applyCheckersStep(board, &nextBlocked, st.move, turnWhite)
			nextDepth := depth - 1
			if nextForced != nil {
				nextDepth = depth
			}
			val := alphaBetaCheckers(nextBoard, nextBlocked, nextForced, nextDepth, alpha, beta, nextTurnWhite, heroWhite, clock)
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

	best := checkersInf
	for _, st := range steps {
		nextBlocked := blocked
		nextBoard, nextForced, nextTurnWhite := applyCheckersStep(board, &nextBlocked, st.move, turnWhite)
		nextDepth := depth - 1
		if nextForced != nil {
			nextDepth = depth
		}
		val := alphaBetaCheckers(nextBoard, nextBlocked, nextForced, nextDepth, alpha, beta, nextTurnWhite, heroWhite, clock)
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

func applyCheckersStep(board [8][8]int8, blocked *[8][8]bool, mv checkers.LegalMove, isWhite bool) ([8][8]int8, *[2]int, bool) {
	next := board
	fr, fc := mv.From[0], mv.From[1]
	tr, tc := mv.To[0], mv.To[1]
	piece := next[fr][fc]
	next[fr][fc] = 0

	if mv.Capture {
		dr := 1
		if tr < fr {
			dr = -1
		}
		dc := 1
		if tc < fc {
			dc = -1
		}
		r, c := fr+dr, fc+dc
		for r != tr && c != tc {
			if next[r][c] != 0 && !blocked[r][c] {
				blocked[r][c] = true
				break
			}
			r += dr
			c += dc
		}
	}

	if isWhite && piece == 1 && tr == 0 {
		piece = 2
	} else if !isWhite && piece == -1 && tr == 7 {
		piece = -2
	}
	next[tr][tc] = piece

	if mv.Capture {
		followUps := generateCheckersCapturesFrom(next, *blocked, tr, tc, isWhite)
		if len(followUps) > 0 {
			f := [2]int{tr, tc}
			return next, &f, isWhite
		}
		next = clearBlockedPieces(next, *blocked)
		*blocked = [8][8]bool{}
	}

	return next, nil, !isWhite
}

func clearBlockedPieces(board [8][8]int8, blocked [8][8]bool) [8][8]int8 {
	out := board
	for r := 0; r < 8; r++ {
		for c := 0; c < 8; c++ {
			if blocked[r][c] {
				out[r][c] = 0
			}
		}
	}
	return out
}

func generateCheckersSteps(board [8][8]int8, isWhite bool) []checkersStep {
	var emptyBlocked [8][8]bool
	captures := make([]checkersStep, 0, 8)
	quiet := make([]checkersStep, 0, 16)
	dirs := [4][2]int{{-1, -1}, {-1, 1}, {1, -1}, {1, 1}}

	for r := 0; r < 8; r++ {
		for c := 0; c < 8; c++ {
			p := board[r][c]
			if p == 0 || (isWhite && p < 0) || (!isWhite && p > 0) {
				continue
			}
			pieceCaps := generateCheckersCapturesFrom(board, emptyBlocked, r, c, isWhite)
			if len(pieceCaps) > 0 {
				captures = append(captures, pieceCaps...)
				continue
			}
			if len(captures) > 0 {
				continue
			}
			isKing := p == 2 || p == -2
			for _, d := range dirs {
				if !isKing {
					if (isWhite && d[0] != -1) || (!isWhite && d[0] != 1) {
						continue
					}
					nr, nc := r+d[0], c+d[1]
					if nr >= 0 && nr < 8 && nc >= 0 && nc < 8 && board[nr][nc] == 0 {
						quiet = append(quiet, checkersStep{
							move: checkers.LegalMove{From: [2]int{r, c}, To: [2]int{nr, nc}, Capture: false},
						})
					}
					continue
				}
				for step := 1; step < 8; step++ {
					nr, nc := r+d[0]*step, c+d[1]*step
					if nr < 0 || nr >= 8 || nc < 0 || nc >= 8 || board[nr][nc] != 0 {
						break
					}
					quiet = append(quiet, checkersStep{
						move: checkers.LegalMove{From: [2]int{r, c}, To: [2]int{nr, nc}, Capture: false},
					})
				}
			}
		}
	}

	if len(captures) > 0 {
		return captures
	}
	return quiet
}

func generateCheckersCapturesFrom(board [8][8]int8, blocked [8][8]bool, r int, c int, isWhite bool) []checkersStep {
	p := board[r][c]
	if p == 0 || (isWhite && p < 0) || (!isWhite && p > 0) {
		return nil
	}
	isKing := p == 2 || p == -2
	dirs := [4][2]int{{-1, -1}, {-1, 1}, {1, -1}, {1, 1}}
	caps := make([]checkersStep, 0, 4)

	for _, d := range dirs {
		if isKing {
			er, ec := r+d[0], c+d[1]
			for er >= 0 && er < 8 && ec >= 0 && ec < 8 && board[er][ec] == 0 {
				er += d[0]
				ec += d[1]
			}
			if er < 0 || er >= 8 || ec < 0 || ec >= 8 || blocked[er][ec] {
				continue
			}
			target := board[er][ec]
			if (isWhite && target > 0) || (!isWhite && target < 0) {
				continue
			}
			var continuing []checkersStep
			var stopping []checkersStep
			lr, lc := er+d[0], ec+d[1]
			for lr >= 0 && lr < 8 && lc >= 0 && lc < 8 && board[lr][lc] == 0 {
				st := checkersStep{
					move:     checkers.LegalMove{From: [2]int{r, c}, To: [2]int{lr, lc}, Capture: true},
					captured: [2]int{er, ec},
					hasCap:   true,
				}
				nextBoard := board
				nextBoard[r][c] = 0
				nextBoard[lr][lc] = p
				nextBlocked := blocked
				nextBlocked[er][ec] = true
				if len(generateCheckersCapturesFrom(nextBoard, nextBlocked, lr, lc, isWhite)) > 0 {
					continuing = append(continuing, st)
				} else {
					stopping = append(stopping, st)
				}
				lr += d[0]
				lc += d[1]
			}
			if len(continuing) > 0 {
				caps = append(caps, continuing...)
			} else {
				caps = append(caps, stopping...)
			}
			continue
		}

		er, ec := r+d[0], c+d[1]
		lr, lc := r+d[0]*2, c+d[1]*2
		if lr < 0 || lr >= 8 || lc < 0 || lc >= 8 || blocked[er][ec] {
			continue
		}
		mid := board[er][ec]
		if mid != 0 && ((isWhite && mid < 0) || (!isWhite && mid > 0)) && board[lr][lc] == 0 {
			caps = append(caps, checkersStep{
				move:     checkers.LegalMove{From: [2]int{r, c}, To: [2]int{lr, lc}, Capture: true},
				captured: [2]int{er, ec},
				hasCap:   true,
			})
		}
	}
	return caps
}

func evaluateCheckersBoard(board [8][8]int8, heroWhite bool) int {
	score := 0
	heroMob := 0
	oppMob := 0
	for r := 0; r < 8; r++ {
		for c := 0; c < 8; c++ {
			p := board[r][c]
			if p == 0 {
				continue
			}
			isWhite := p > 0
			absP := p
			if absP < 0 {
				absP = -absP
			}
			val := 0
			mob := pieceMobility(board, r, c, p)
			if absP == 2 {
				val = 360 + mob*6
			} else {
				val = 100
				if isWhite {
					val += (7 - r) * 8
					if r == 7 {
						val += 28
					}
				} else {
					val += r * 8
					if r == 0 {
						val += 28
					}
				}
				if mob == 0 {
					if (isWhite && r != 7) || (!isWhite && r != 0) {
						val -= 24
					}
				} else {
					val += mob * 4
				}
			}
			if r >= 2 && r <= 5 && c >= 2 && c <= 5 {
				val += 18
			} else if c == 0 || c == 7 {
				val -= 4
			}
			if isWhite == heroWhite {
				score += val
				heroMob += mob
			} else {
				score -= val
				oppMob += mob
			}
		}
	}
	score += (heroMob - oppMob) * 5
	return score
}

func pieceMobility(board [8][8]int8, r int, c int, p int8) int {
	isWhite := p > 0
	isKing := p == 2 || p == -2
	count := 0
	dirs := [4][2]int{{-1, -1}, {-1, 1}, {1, -1}, {1, 1}}
	for _, d := range dirs {
		if !isKing && ((isWhite && d[0] != -1) || (!isWhite && d[0] != 1)) {
			continue
		}
		nr, nc := r+d[0], c+d[1]
		if nr >= 0 && nr < 8 && nc >= 0 && nc < 8 && board[nr][nc] == 0 {
			count++
		}
	}
	return count
}
