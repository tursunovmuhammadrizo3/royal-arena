package chess

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/notnil/chess"

	"pvp-platform/backend/internal/games/engine"
)

func moveJSON(from string, to string, promotion string) json.RawMessage {
	data, _ := json.Marshal(movePayload{
		From:      from,
		To:        to,
		Promotion: promotion,
	})
	return data
}

func newFromFEN(t *testing.T, fen string, whiteID int64, blackID int64) *Game {
	t.Helper()
	fenOpt, err := chess.FEN(fen)
	if err != nil {
		t.Fatalf("parse fen: %v", err)
	}
	return &Game{
		game:          chess.NewGame(chess.UseNotation(chess.UCINotation{}), fenOpt),
		notation:      chess.UCINotation{},
		whitePlayerID: whiteID,
		blackPlayerID: blackID,
	}
}

func TestFoolsMateAndWagerEligibility(t *testing.T) {
	g := New().(*Game)
	if err := g.Init([]int64{1, 2}); err != nil {
		t.Fatalf("init failed: %v", err)
	}

	moves := []struct {
		player int64
		from   string
		to     string
	}{
		{1, "f2", "f3"},
		{2, "e7", "e5"},
		{1, "g2", "g4"},
		{2, "d8", "h4"},
	}

	var lastResState PlayerView
	for i, mv := range moves {
		res, err := g.ApplyMove(mv.player, moveJSON(mv.from, mv.to, ""))
		if err != nil {
			t.Fatalf("move %d failed: %v", i+1, err)
		}
		if i < len(moves)-1 && res.Finished {
			t.Fatalf("game finished prematurely at move %d", i+1)
		}
		if i == len(moves)-1 {
			if !res.Finished || res.WinnerID != 2 || res.IsDraw {
				t.Fatalf("expected black checkmate win, got %+v", res)
			}
			if res.WagerEligible {
				t.Fatalf("expected WagerEligible false at 4 half-moves")
			}
			lastResState = g.StateForPlayer(1).(PlayerView)
		}
	}

	if !lastResState.InCheck || lastResState.Outcome != "checkmate" || lastResState.YourColor != "white" || lastResState.MoveCount != 4 {
		t.Fatalf("unexpected final player view: %+v", lastResState)
	}
	if len(lastResState.LegalMoves) != 0 {
		t.Fatalf("expected no legal moves after checkmate")
	}

	g2 := New().(*Game)
	_ = g2.Init([]int64{1, 2})
	scholars := []struct {
		player int64
		from   string
		to     string
	}{
		{1, "e2", "e4"},
		{2, "e7", "e5"},
		{1, "f1", "c4"},
		{2, "b8", "c6"},
		{1, "d1", "h5"},
		{2, "g8", "f6"},
		{1, "h5", "f7"},
	}
	for i, mv := range scholars {
		res, err := g2.ApplyMove(mv.player, moveJSON(mv.from, mv.to, ""))
		if err != nil {
			t.Fatalf("scholars move %d failed: %v", i+1, err)
		}
		if i == len(scholars)-1 {
			if !res.Finished || res.WinnerID != 1 || res.WagerEligible {
				t.Fatalf("expected white win with WagerEligible false at move 7, got %+v", res)
			}
		}
	}

	g3 := New().(*Game)
	_ = g3.Init([]int64{1, 2})
	eightMoveMate := []struct {
		player int64
		uci    string
	}{
		{1, "a2a3"},
		{2, "e7e5"},
		{1, "c2c3"},
		{2, "d7d5"},
		{1, "f2f3"},
		{2, "b8c6"},
		{1, "g2g4"},
		{2, "d8h4"},
	}
	for i, mv := range eightMoveMate {
		raw, _ := json.Marshal(map[string]string{"uci": mv.uci})
		res, err := g3.ApplyMove(mv.player, raw)
		if err != nil {
			t.Fatalf("eight move mate step %d (%s) failed: %v", i+1, mv.uci, err)
		}
		if i == len(eightMoveMate)-1 {
			if !res.Finished || res.WinnerID != 2 || !res.WagerEligible {
				t.Fatalf("expected black win with WagerEligible true at move 8, got %+v", res)
			}
		}
	}
}

func TestCastlingAndCheckValidation(t *testing.T) {
	g := newFromFEN(t, "r3k2r/8/8/8/8/8/8/R3K2R w KQkq - 0 1", 1, 2)

	res, err := g.ApplyMove(1, moveJSON("e1", "g1", ""))
	if err != nil || res.Finished {
		t.Fatalf("white kingside castle failed: %v", err)
	}
	if !strings.HasPrefix(g.game.Position().String(), "r3k2r/8/8/8/8/8/8/R4RK1 b") {
		t.Fatalf("unexpected FEN after white kingside castle: %s", g.game.Position().String())
	}

	res, err = g.ApplyMove(2, moveJSON("e8", "c8", ""))
	if err != nil || res.Finished {
		t.Fatalf("black queenside castle failed: %v", err)
	}
	if !strings.HasPrefix(g.game.Position().String(), "2kr3r/8/8/8/8/8/8/R4RK1 w") {
		t.Fatalf("unexpected FEN after black queenside castle: %s", g.game.Position().String())
	}

	blocked := newFromFEN(t, "4kr2/8/8/8/8/8/8/4K2R w K - 0 1", 1, 2)
	if _, err := blocked.ApplyMove(1, moveJSON("e1", "g1", "")); !errors.Is(err, ErrInvalidMove) {
		t.Fatalf("expected castling through check rejected, got %v", err)
	}
}

func TestEnPassant(t *testing.T) {
	g := New().(*Game)
	_ = g.Init([]int64{1, 2})

	seq := []struct {
		player int64
		from   string
		to     string
	}{
		{1, "e2", "e4"},
		{2, "a7", "a6"},
		{1, "e4", "e5"},
		{2, "d7", "d5"},
	}
	for _, mv := range seq {
		if _, err := g.ApplyMove(mv.player, moveJSON(mv.from, mv.to, "")); err != nil {
			t.Fatalf("setup move %s%s failed: %v", mv.from, mv.to, err)
		}
	}

	view := g.StateForPlayer(1).(PlayerView)
	if !slices.Contains(view.LegalMoves, "e5d6") {
		t.Fatalf("expected e5d6 en passant in legal moves: %v", view.LegalMoves)
	}

	if _, err := g.ApplyMove(1, moveJSON("e5", "d6", "")); err != nil {
		t.Fatalf("en passant failed: %v", err)
	}
	if g.game.Position().Board().Piece(chess.D5) != chess.NoPiece {
		t.Fatalf("expected captured pawn removed from d5")
	}
	if g.game.Position().Board().Piece(chess.D6) != chess.WhitePawn {
		t.Fatalf("expected white pawn on d6")
	}
}

func TestPromotion(t *testing.T) {
	g := newFromFEN(t, "4k3/P7/8/8/8/8/8/4K3 w - - 0 1", 1, 2)

	if _, err := g.ApplyMove(1, moveJSON("a7", "a8", "x")); !errors.Is(err, ErrInvalidMove) {
		t.Fatalf("expected invalid promotion rejected, got %v", err)
	}

	if _, err := g.ApplyMove(1, moveJSON("a7", "a8", "q")); err != nil {
		t.Fatalf("queen promotion failed: %v", err)
	}
	if g.game.Position().Board().Piece(chess.A8) != chess.WhiteQueen {
		t.Fatalf("expected white queen on a8")
	}
}

func TestStalemate(t *testing.T) {
	g := newFromFEN(t, "7k/5Q2/6K1/8/8/8/8/8 w - - 0 1", 1, 2)
	res, err := g.ApplyMove(1, moveJSON("f7", "g6", ""))
	if err == nil {
		t.Fatalf("expected illegal move onto own king rejected")
	}

	g2 := newFromFEN(t, "7k/5Q2/5K2/8/8/8/8/8 w - - 0 1", 1, 2)
	res, err = g2.ApplyMove(1, moveJSON("f7", "g6", ""))
	if err != nil {
		t.Fatalf("stalemate move failed: %v", err)
	}
	if !res.Finished || !res.IsDraw || res.WinnerID != 0 {
		t.Fatalf("expected stalemate draw, got %+v", res)
	}
	view := g2.StateForPlayer(2).(PlayerView)
	if view.Outcome != "stalemate" || view.YourColor != "black" {
		t.Fatalf("unexpected stalemate view: %+v", view)
	}
}

func TestInsufficientMaterialAndFiftyMoveRule(t *testing.T) {
	gIns := newFromFEN(t, "4k3/8/8/8/8/8/4p3/4K3 w - - 0 1", 1, 2)
	res, err := gIns.ApplyMove(1, moveJSON("e1", "e2", ""))
	if err != nil {
		t.Fatalf("capture last piece failed: %v", err)
	}
	if !res.Finished || !res.IsDraw {
		t.Fatalf("expected insufficient material draw, got %+v", res)
	}
	if view := gIns.StateForPlayer(1).(PlayerView); view.Outcome != "insufficient_material" {
		t.Fatalf("expected insufficient_material outcome, got %q", view.Outcome)
	}

	g50 := newFromFEN(t, "4k3/8/8/8/8/8/4R3/4K3 w - - 99 60", 1, 2)
	res50, err := g50.ApplyMove(1, moveJSON("e2", "d2", ""))
	if err != nil {
		t.Fatalf("50th move failed: %v", err)
	}
	if !res50.Finished || !res50.IsDraw {
		t.Fatalf("expected fifty-move rule draw, got %+v", res50)
	}
	if view := g50.StateForPlayer(1).(PlayerView); view.Outcome != "fifty_move_rule" {
		t.Fatalf("expected fifty_move_rule outcome, got %q", view.Outcome)
	}

	gRep := New().(*Game)
	_ = gRep.Init([]int64{1, 2})
	cycle := []struct {
		player int64
		uci    string
	}{
		{1, "g1f3"},
		{2, "g8f6"},
		{1, "f3g1"},
		{2, "f6g8"},
		{1, "g1f3"},
		{2, "g8f6"},
		{1, "f3g1"},
		{2, "f6g8"},
	}
	for i, mv := range cycle {
		raw, _ := json.Marshal(map[string]string{"uci": mv.uci})
		res, err := gRep.ApplyMove(mv.player, raw)
		if err != nil {
			t.Fatalf("repetition move %d failed: %v", i+1, err)
		}
		if i == len(cycle)-1 {
			if !res.Finished || !res.IsDraw {
				t.Fatalf("expected threefold repetition draw, got %+v", res)
			}
		}
	}
	if view := gRep.StateForPlayer(1).(PlayerView); view.Outcome != "threefold_repetition" {
		t.Fatalf("expected threefold_repetition outcome, got %q", view.Outcome)
	}
}

func TestChessCumulativeClocksAndFlagFall(t *testing.T) {
	current := time.Unix(1700000000, 0)
	for _, tcSec := range []int{180, 300, 600} {
		g := New().(*Game)
		g.nowFunc = func() time.Time { return current }
		if err := g.Init([]int64{10, 20}); err != nil {
			t.Fatalf("init failed: %v", err)
		}
		if err := g.SetTimeControl(tcSec); err != nil {
			t.Fatalf("set time control %d failed: %v", tcSec, err)
		}
		wantMs := int64(tcSec) * 1000
		view := g.StateForPlayer(10).(PlayerView)
		if view.TimeControlSec != tcSec || view.WhiteTimeMs != wantMs || view.BlackTimeMs != wantMs || view.TurnStartedAtUnixMs != current.UnixMilli() {
			t.Fatalf("unexpected initial clock view for %ds: %+v", tcSec, view)
		}

		current = current.Add(12500 * time.Millisecond)
		if _, err := g.ApplyMove(10, moveJSON("e2", "e4", "")); err != nil {
			t.Fatalf("white move failed: %v", err)
		}
		afterWhite := g.StateForPlayer(20).(PlayerView)
		if afterWhite.WhiteTimeMs != wantMs-12500 || afterWhite.BlackTimeMs != wantMs || afterWhite.TurnStartedAtUnixMs != current.UnixMilli() {
			t.Fatalf("unexpected clock after white move: %+v", afterWhite)
		}

		current = current.Add(4500 * time.Millisecond)
		if _, err := g.ApplyMove(20, moveJSON("e7", "e5", "")); err != nil {
			t.Fatalf("black move failed: %v", err)
		}
		afterBlack := g.StateForPlayer(10).(PlayerView)
		if afterBlack.WhiteTimeMs != wantMs-12500 || afterBlack.BlackTimeMs != wantMs-4500 || afterBlack.TurnStartedAtUnixMs != current.UnixMilli() {
			t.Fatalf("unexpected clock after black move: %+v", afterBlack)
		}
	}

	gInvalid := New().(*Game)
	_ = gInvalid.Init([]int64{1, 2})
	if err := gInvalid.SetTimeControl(30); !errors.Is(err, engine.ErrInvalidTimeControl) {
		t.Fatalf("expected ErrInvalidTimeControl for 30s, got %v", err)
	}

	gFlag := New().(*Game)
	now := time.Unix(1700001000, 0)
	gFlag.nowFunc = func() time.Time { return now }
	_ = gFlag.Init([]int64{1, 2})
	if err := gFlag.SetTimeControl(180); err != nil {
		t.Fatalf("set 180s failed: %v", err)
	}

	now = now.Add(180001 * time.Millisecond)
	res, err := gFlag.ApplyMove(1, moveJSON("e2", "e4", ""))
	if err != nil {
		t.Fatalf("expected flag fall result without error, got %v", err)
	}
	if !res.Finished || res.WinnerID != 2 || res.IsDraw {
		t.Fatalf("expected black win on white flag fall, got %+v", res)
	}
	specView := gFlag.StateForPlayer(0).(PlayerView)
	if specView.YourColor != "spectator" || len(specView.LegalMoves) != 0 || specView.WhiteTimeMs != 0 || specView.Outcome != "timeout" || specView.TurnStartedAtUnixMs != 0 {
		t.Fatalf("unexpected post-timeout spectator view: %+v", specView)
	}

	gCheck := New().(*Game)
	now2 := time.Unix(1700002000, 0)
	gCheck.nowFunc = func() time.Time { return now2 }
	_ = gCheck.Init([]int64{1, 2})
	_ = gCheck.SetTimeControl(300)
	if _, timedOut := gCheck.CheckTimeout(); timedOut {
		t.Fatalf("expected no timeout at start")
	}
	now2 = now2.Add(300 * time.Second)
	checkRes, timedOut := gCheck.CheckTimeout()
	if !timedOut || !checkRes.Finished || checkRes.WinnerID != 2 {
		t.Fatalf("expected CheckTimeout win for black, got (%+v, %v)", checkRes, timedOut)
	}
}
