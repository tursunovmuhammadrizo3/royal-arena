package bots

import (
	"encoding/json"
	"sort"
	"time"

	"pvp-platform/backend/internal/games/checkers"
)

const checkersInf = 1000000

type checkersMoveScore struct {
	move  checkers.LegalMove
	score int
}

func ChooseCheckersMove(view checkers.PlayerView, mode SkillMode) (json.RawMessage, error) {
	return ChooseCheckersMoveWithBudget(view, mode, defaultAISearchBudget)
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
	depth := 4
	switch mode {
	case SkillApex:
		depth = 5
	case SkillStrong:
		depth = 4
	case SkillGiveback:
		depth = 3
	}

	clock := newSearchClock(budget)
	scored := make([]checkersMoveScore, 0, len(legal))
	for _, mv := range legal {
		if clock.expired() {
			break
		}
		nextBoard, promoted := simulateCheckersMove(view.Board, mv, isWhite)
		val := alphaBetaCheckers(nextBoard, depth-1, -checkersInf, checkersInf, !isWhite, isWhite, clock)
		if clock.aborted {
			break
		}
		if promoted {
			val += 80
		}
		if mv.Capture {
			val += 40
		}
		scored = append(scored, checkersMoveScore{move: mv, score: val})
	}

	if len(scored) == 0 {
		return FallbackCheckersMove(view)
	}

	sort.Slice(scored, func(i, j int) bool {
		return scored[i].score > scored[j].score
	})

	chosen := scored[0].move
	if mode == SkillGiveback && len(scored) > 1 {
		limit := minInt(len(scored), 3)
		best := scored[0].score
		candidates := make([]checkers.LegalMove, 0, limit)
		for i := 1; i < limit; i++ {
			if best-scored[i].score <= 150 {
				candidates = append(candidates, scored[i].move)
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

func alphaBetaCheckers(board [8][8]int8, depth int, alpha int, beta int, turnWhite bool, heroWhite bool, clock *searchClock) int {
	if depth <= 0 || clock.expired() {
		return evaluateCheckersBoard(board, heroWhite)
	}

	moves := generateCheckersMoves(board, turnWhite)
	if len(moves) == 0 {
		if turnWhite == heroWhite {
			return -50000 - depth
		}
		return 50000 + depth
	}

	maximizing := turnWhite == heroWhite
	if maximizing {
		best := -checkersInf
		for _, mv := range moves {
			next, _ := simulateCheckersMove(board, mv, turnWhite)
			val := alphaBetaCheckers(next, depth-1, alpha, beta, !turnWhite, heroWhite, clock)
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
	for _, mv := range moves {
		next, _ := simulateCheckersMove(board, mv, turnWhite)
		val := alphaBetaCheckers(next, depth-1, alpha, beta, !turnWhite, heroWhite, clock)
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

func simulateCheckersMove(board [8][8]int8, mv checkers.LegalMove, isWhite bool) ([8][8]int8, bool) {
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
			if next[r][c] != 0 {
				next[r][c] = 0
				break
			}
			r += dr
			c += dc
		}
	}

	promoted := false
	if isWhite && piece == 1 && tr == 0 {
		piece = 2
		promoted = true
	} else if !isWhite && piece == -1 && tr == 7 {
		piece = -2
		promoted = true
	}
	next[tr][tc] = piece
	return next, promoted
}

func generateCheckersMoves(board [8][8]int8, isWhite bool) []checkers.LegalMove {
	captures := make([]checkers.LegalMove, 0, 8)
	quiet := make([]checkers.LegalMove, 0, 16)

	dirs := [4][2]int{{-1, -1}, {-1, 1}, {1, -1}, {1, 1}}
	for r := 0; r < 8; r++ {
		for c := 0; c < 8; c++ {
			p := board[r][c]
			if p == 0 || (isWhite && p < 0) || (!isWhite && p > 0) {
				continue
			}
			isKing := p == 2 || p == -2

			for _, d := range dirs {
				if isKing {
					foundEnemy := false
					for step := 1; step < 8; step++ {
						nr, nc := r+d[0]*step, c+d[1]*step
						if nr < 0 || nr >= 8 || nc < 0 || nc >= 8 {
							break
						}
						target := board[nr][nc]
						if !foundEnemy {
							if target == 0 {
								quiet = append(quiet, checkers.LegalMove{From: [2]int{r, c}, To: [2]int{nr, nc}, Capture: false})
								continue
							}
							if (isWhite && target > 0) || (!isWhite && target < 0) {
								break
							}
							foundEnemy = true
						} else {
							if target == 0 {
								captures = append(captures, checkers.LegalMove{From: [2]int{r, c}, To: [2]int{nr, nc}, Capture: true})
							} else {
								break
							}
						}
					}
				} else {
					nr, nc := r+d[0], c+d[1]
					jr, jc := r+d[0]*2, c+d[1]*2
					if jr >= 0 && jr < 8 && jc >= 0 && jc < 8 {
						mid := board[nr][nc]
						if mid != 0 && ((isWhite && mid < 0) || (!isWhite && mid > 0)) && board[jr][jc] == 0 {
							captures = append(captures, checkers.LegalMove{From: [2]int{r, c}, To: [2]int{jr, jc}, Capture: true})
						}
					}
					if ((isWhite && d[0] == -1) || (!isWhite && d[0] == 1)) && nr >= 0 && nr < 8 && nc >= 0 && nc < 8 && board[nr][nc] == 0 {
						quiet = append(quiet, checkers.LegalMove{From: [2]int{r, c}, To: [2]int{nr, nc}, Capture: false})
					}
				}
			}
		}
	}

	if len(captures) > 0 {
		return captures
	}
	return quiet
}

func evaluateCheckersBoard(board [8][8]int8, heroWhite bool) int {
	score := 0
	for r := 0; r < 8; r++ {
		for c := 0; c < 8; c++ {
			p := board[r][c]
			if p == 0 {
				continue
			}
			val := 0
			absP := p
			if absP < 0 {
				absP = -absP
			}
			if absP == 2 {
				val = 330
			} else {
				val = 100
				if p > 0 {
					val += (7 - r) * 7
					if r == 7 {
						val += 18
					}
				} else {
					val += r * 7
					if r == 0 {
						val += 18
					}
				}
			}
			if r >= 2 && r <= 5 && c >= 2 && c <= 5 {
				val += 14
			}
			if (p > 0) == heroWhite {
				score += val
			} else {
				score -= val
			}
		}
	}
	return score
}
