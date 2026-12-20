package checkers

import (
	"encoding/json"
	"errors"
	"testing"
)

func moveJSON(fromR, fromC, toR, toC int) json.RawMessage {
	data, _ := json.Marshal(map[string][2]int{
		"from": {fromR, fromC},
		"to":   {toR, toC},
	})
	return data
}

func newCustomGame(whiteID int64, blackID int64, board [boardSize][boardSize]int8, turn int64) *Game {
	g := New().(*Game)
	g.board = board
	g.whitePlayerID = whiteID
	g.blackPlayerID = blackID
	g.currentTurn = turn
	return g
}

func TestInitAndNormalMove(t *testing.T) {
	g := New().(*Game)
	if err := g.Init([]int64{10, 20}); err != nil {
		t.Fatalf("init failed: %v", err)
	}

	whiteCount := 0
	blackCount := 0
	for r := range boardSize {
		for c := range boardSize {
			switch g.board[r][c] {
			case pieceWhiteMan:
				whiteCount++
				if (r+c)%2 != 1 {
					t.Fatalf("white piece on light square (%d,%d)", r, c)
				}
			case pieceBlackMan:
				blackCount++
				if (r+c)%2 != 1 {
					t.Fatalf("black piece on light square (%d,%d)", r, c)
				}
			}
		}
	}
	if whiteCount != 12 || blackCount != 12 {
		t.Fatalf("expected 12 pieces each, got white=%d black=%d", whiteCount, blackCount)
	}

	if _, err := g.ApplyMove(20, moveJSON(2, 1, 3, 0)); !errors.Is(err, ErrNotYourTurn) {
		t.Fatalf("expected ErrNotYourTurn, got %v", err)
	}

	res, err := g.ApplyMove(10, moveJSON(5, 0, 4, 1))
	if err != nil {
		t.Fatalf("expected valid white move, got %v", err)
	}
	if res.Finished || g.CurrentTurn() != 20 {
		t.Fatalf("expected turn switched to 20, got finished=%v turn=%d", res.Finished, g.CurrentTurn())
	}
	if g.board[5][0] != pieceEmpty || g.board[4][1] != pieceWhiteMan {
		t.Fatalf("board not updated properly")
	}

	if _, err := g.ApplyMove(20, moveJSON(2, 1, 1, 0)); !errors.Is(err, ErrInvalidMove) {
		t.Fatalf("expected backward man move rejected, got %v", err)
	}
}

func TestMandatoryAndBackwardCapture(t *testing.T) {
	var b [boardSize][boardSize]int8
	b[4][3] = pieceWhiteMan
	b[5][2] = pieceBlackMan
	b[6][5] = pieceWhiteMan
	b[0][1] = pieceBlackMan

	g := newCustomGame(1, 2, b, 1)

	if _, err := g.ApplyMove(1, moveJSON(6, 5, 5, 4)); !errors.Is(err, ErrCaptureNeeded) {
		t.Fatalf("expected ErrCaptureNeeded, got %v", err)
	}

	res, err := g.ApplyMove(1, moveJSON(4, 3, 6, 1))
	if err != nil {
		t.Fatalf("expected backward capture valid, got %v", err)
	}
	if res.Finished {
		t.Fatalf("expected game still active")
	}
	if g.board[5][2] != pieceEmpty || g.board[6][1] != pieceWhiteMan {
		t.Fatalf("backward capture board state mismatch")
	}
}

func TestMultiJumpChainAndTurnRetention(t *testing.T) {
	var b [boardSize][boardSize]int8
	b[6][1] = pieceWhiteMan
	b[5][2] = pieceBlackMan
	b[3][4] = pieceBlackMan
	b[6][7] = pieceWhiteMan
	b[0][7] = pieceBlackMan

	g := newCustomGame(1, 2, b, 1)

	res, err := g.ApplyMove(1, moveJSON(6, 1, 4, 3))
	if err != nil {
		t.Fatalf("first jump failed: %v", err)
	}
	if res.Finished || g.CurrentTurn() != 1 || !g.inChain {
		t.Fatalf("expected chain active with turn kept on player 1")
	}

	if _, err := g.ApplyMove(1, moveJSON(6, 7, 5, 6)); !errors.Is(err, ErrInvalidMove) {
		t.Fatalf("expected switching piece mid-chain rejected, got %v", err)
	}

	res, err = g.ApplyMove(1, moveJSON(4, 3, 2, 5))
	if err != nil {
		t.Fatalf("second jump failed: %v", err)
	}
	if res.Finished || g.CurrentTurn() != 2 || g.inChain {
		t.Fatalf("expected chain finished and turn switched to player 2")
	}
	if g.board[5][2] != pieceEmpty || g.board[3][4] != pieceEmpty || g.board[2][5] != pieceWhiteMan {
		t.Fatalf("multi-jump board cleanup failed")
	}
}

func TestImmediatePromotionMidChainAndFlyingKing(t *testing.T) {
	var b [boardSize][boardSize]int8
	b[2][1] = pieceWhiteMan
	b[1][2] = pieceBlackMan
	b[2][5] = pieceBlackMan
	b[5][0] = pieceBlackMan

	g := newCustomGame(1, 2, b, 1)

	res, err := g.ApplyMove(1, moveJSON(2, 1, 0, 3))
	if err != nil {
		t.Fatalf("promotion jump failed: %v", err)
	}
	if g.board[0][3] != pieceWhiteKing {
		t.Fatalf("expected immediate promotion to white king, got %d", g.board[0][3])
	}
	if !g.inChain || g.CurrentTurn() != 1 || res.Finished {
		t.Fatalf("expected promoted king to continue capture chain")
	}

	res, err = g.ApplyMove(1, moveJSON(0, 3, 4, 7))
	if err != nil {
		t.Fatalf("flying king continuation capture failed: %v", err)
	}
	if res.Finished || g.inChain || g.CurrentTurn() != 2 {
		t.Fatalf("expected chain completed and turn switched to 2")
	}
	if g.board[1][2] != pieceEmpty || g.board[2][5] != pieceEmpty || g.board[4][7] != pieceWhiteKing {
		t.Fatalf("unexpected board after flying king chain")
	}
}

func TestFlyingKingMustChooseContinuingLanding(t *testing.T) {
	var b [boardSize][boardSize]int8
	b[5][0] = pieceWhiteKing
	b[3][2] = pieceBlackMan
	b[3][6] = pieceBlackMan
	b[7][6] = pieceBlackMan

	g := newCustomGame(1, 2, b, 1)

	if _, err := g.ApplyMove(1, moveJSON(5, 0, 2, 3)); !errors.Is(err, ErrInvalidMove) {
		t.Fatalf("expected non-continuing landing square rejected, got %v", err)
	}

	res, err := g.ApplyMove(1, moveJSON(5, 0, 1, 4))
	if err != nil {
		t.Fatalf("expected continuing landing square accepted, got %v", err)
	}
	if !g.inChain || g.CurrentTurn() != 1 || res.Finished {
		t.Fatalf("expected king chain to continue from (1,4)")
	}
}

func TestWinDetectionAndWagerEligibility(t *testing.T) {
	var b [boardSize][boardSize]int8
	b[4][3] = pieceWhiteMan
	b[3][4] = pieceBlackMan

	g := newCustomGame(1, 2, b, 1)
	g.moveCount = 2

	res, err := g.ApplyMove(1, moveJSON(4, 3, 2, 5))
	if err != nil {
		t.Fatalf("winning capture failed: %v", err)
	}
	if !res.Finished || res.WinnerID != 1 || res.IsDraw {
		t.Fatalf("expected player 1 win, got %+v", res)
	}
	if res.WagerEligible {
		t.Fatalf("expected WagerEligible false when move_count < 6")
	}

	g2 := newCustomGame(1, 2, b, 1)
	g2.moveCount = 5
	res2, err := g2.ApplyMove(1, moveJSON(4, 3, 2, 5))
	if err != nil {
		t.Fatalf("winning capture failed: %v", err)
	}
	if !res2.Finished || res2.WinnerID != 1 || !res2.WagerEligible {
		t.Fatalf("expected win with WagerEligible true at move_count=6, got %+v", res2)
	}

	var noMoveBoard [boardSize][boardSize]int8
	noMoveBoard[7][0] = pieceBlackMan
	noMoveBoard[6][1] = pieceWhiteMan
	noMoveBoard[5][2] = pieceWhiteMan
	noMoveBoard[2][3] = pieceWhiteMan
	gNoMove := newCustomGame(1, 2, noMoveBoard, 1)
	resNoMove, err := gNoMove.ApplyMove(1, moveJSON(2, 3, 1, 4))
	if err != nil {
		t.Fatalf("move leading to stalemate-loss failed: %v", err)
	}
	if !resNoMove.Finished || resNoMove.WinnerID != 1 {
		t.Fatalf("expected player 1 win when black has no legal moves, got %+v", resNoMove)
	}
}

func TestMustContinueFromAndLegalMoves(t *testing.T) {
	var b [boardSize][boardSize]int8
	b[6][1] = pieceWhiteMan
	b[5][2] = pieceBlackMan
	b[3][4] = pieceBlackMan
	b[0][7] = pieceBlackMan

	g := newCustomGame(1, 2, b, 1)
	if _, err := g.ApplyMove(1, moveJSON(6, 1, 4, 3)); err != nil {
		t.Fatalf("first jump failed: %v", err)
	}

	view := g.StateForPlayer(1).(PlayerView)
	if view.MustContinueFrom == nil || *view.MustContinueFrom != [2]int{4, 3} {
		t.Fatalf("expected must_continue_from [4 3], got %v", view.MustContinueFrom)
	}
	if view.ForcedPiece == nil || *view.ForcedPiece != [2]int{4, 3} {
		t.Fatalf("expected forced_piece [4 3], got %v", view.ForcedPiece)
	}
	if len(view.LegalMoves) != 1 || view.LegalMoves[0].To != [2]int{2, 5} || !view.LegalMoves[0].Capture {
		t.Fatalf("expected single continuation capture move to [2 5], got %+v", view.LegalMoves)
	}
	oppView := g.StateForPlayer(2).(PlayerView)
	if len(oppView.LegalMoves) != 0 {
		t.Fatalf("expected empty legal moves for waiting player, got %+v", oppView.LegalMoves)
	}
}

func TestFlyingKingSimpleMoveAndBlockedCapturedPiece(t *testing.T) {
	var b [boardSize][boardSize]int8
	b[7][0] = pieceWhiteKing
	b[0][7] = pieceBlackMan

	g := newCustomGame(1, 2, b, 1)
	view := g.StateForPlayer(1).(PlayerView)
	foundLong := false
	for _, mv := range view.LegalMoves {
		if mv.From == [2]int{7, 0} && mv.To == [2]int{2, 5} && !mv.Capture {
			foundLong = true
		}
	}
	if !foundLong {
		t.Fatalf("expected flying king simple move (7,0)->(2,5) in legal moves: %+v", view.LegalMoves)
	}

	res, err := g.ApplyMove(1, moveJSON(7, 0, 2, 5))
	if err != nil || res.Finished || g.board[2][5] != pieceWhiteKing {
		t.Fatalf("expected flying king simple move valid, err=%v res=%+v", err, res)
	}

	var loopBoard [boardSize][boardSize]int8
	loopBoard[5][2] = pieceWhiteKing
	loopBoard[4][3] = pieceBlackMan
	loopBoard[2][3] = pieceBlackMan
	loopBoard[1][0] = pieceBlackMan
	gLoop := newCustomGame(1, 2, loopBoard, 1)
	if _, err := gLoop.ApplyMove(1, moveJSON(5, 2, 3, 4)); err != nil {
		t.Fatalf("first jump failed: %v", err)
	}
	if _, err := gLoop.ApplyMove(1, moveJSON(3, 4, 1, 2)); err != nil {
		t.Fatalf("second jump failed: %v", err)
	}
	if gLoop.board[4][3] != pieceEmpty || gLoop.board[2][3] != pieceEmpty {
		t.Fatalf("expected captured pieces cleared after chain")
	}
	if gLoop.board[1][0] != pieceBlackMan {
		t.Fatalf("expected untouched black piece to remain")
	}
}
