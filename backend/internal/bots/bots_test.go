package bots

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/games/bura"
	"pvp-platform/backend/internal/games/checkers"
	"pvp-platform/backend/internal/games/chess"
	"pvp-platform/backend/internal/games/poker"
)

func TestDefaultPersonasUniqueAndClean(t *testing.T) {
	personas := DefaultPersonas()
	if len(personas) != 100 {
		t.Fatalf("expected 100 personas, got %d", len(personas))
	}

	seen := make(map[string]struct{}, len(personas))
	for _, p := range personas {
		lower := strings.ToLower(p.Username)
		if lower == "" {
			t.Fatalf("empty persona username")
		}
		if _, dup := seen[lower]; dup {
			t.Fatalf("duplicate persona username: %s", p.Username)
		}
		seen[lower] = struct{}{}

		for _, forbidden := range []string{"bot", "test", "demo"} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("persona username %q contains forbidden word %q", p.Username, forbidden)
			}
		}
		if p.EloRating < 1080 || p.EloRating > 1740 {
			t.Fatalf("persona %s ELO %d out of range", p.Username, p.EloRating)
		}
		if p.MinThinkMs <= 0 || p.MaxThinkMs <= p.MinThinkMs {
			t.Fatalf("persona %s invalid think range %d..%d", p.Username, p.MinThinkMs, p.MaxThinkMs)
		}
		if len(p.PreferredGames) == 0 {
			t.Fatalf("persona %s has no preferred games", p.Username)
		}
	}
}

func TestGivebackEligibilityAndZeroDeficit(t *testing.T) {
	now := time.Now().UTC()
	settings := defaultBotSettings()
	basePool := PoolState{
		AvailableGivebackPool: decimal.RequireFromString("10.0"),
		RecoveryDebt:          decimal.Zero,
	}
	baseHuman := HumanProfile{
		UserID:          101,
		NetProfitVsBots: decimal.RequireFromString("-2.0"),
	}
	exposure := decimal.RequireFromString("1.0")

	if !isGivebackEligible(basePool, baseHuman, settings, exposure, now) {
		t.Fatalf("expected giveback eligible on baseline valid state")
	}

	debtPool := basePool
	debtPool.RecoveryDebt = decimal.RequireFromString("0.5")
	if isGivebackEligible(debtPool, baseHuman, settings, exposure, now) {
		t.Fatalf("expected giveback blocked when recovery_debt > 0")
	}

	tooLarge := decimal.RequireFromString("3.0")
	if isGivebackEligible(basePool, baseHuman, settings, tooLarge, now) {
		t.Fatalf("expected giveback blocked when exposure exceeds 25%% single giveback cap")
	}

	winnerHuman := baseHuman
	winnerHuman.NetProfitVsBots = decimal.RequireFromString("0.1")
	if isGivebackEligible(basePool, winnerHuman, settings, exposure, now) {
		t.Fatalf("expected giveback blocked when human net profit > 0")
	}

	recent := now.Add(-15 * time.Minute)
	cooldownHuman := baseHuman
	cooldownHuman.LastGivebackAt = &recent
	if isGivebackEligible(basePool, cooldownHuman, settings, exposure, now) {
		t.Fatalf("expected giveback blocked within 45m cooldown")
	}

	future := now.Add(2 * time.Hour)
	sharkHuman := baseHuman
	sharkHuman.SharkBlockedUntil = &future
	if isGivebackEligible(basePool, sharkHuman, settings, exposure, now) {
		t.Fatalf("expected giveback blocked for shark-blocked user")
	}
}

func TestChessCheckersBuraPokerAIEngines(t *testing.T) {
	chessView := chess.PlayerView{
		FEN:        "rnbqkbnr/pppppppp/8/8/4P3/8/PPPP1PPP/RNBQKBNR b KQkq - 0 1",
		YourColor:  "black",
		LegalMoves: []string{"e7e5", "c7c5"},
	}
	for _, mode := range []SkillMode{SkillApex, SkillStrong, SkillGiveback} {
		raw, err := ChooseChessMove(chessView, mode)
		if err != nil {
			t.Fatalf("chess AI failed in mode %s: %v", mode, err)
		}
		var out map[string]string
		if err := json.Unmarshal(raw, &out); err != nil || out["uci"] == "" {
			t.Fatalf("invalid chess move JSON in mode %s: %s", mode, string(raw))
		}
	}

	var board [8][8]int8
	board[5][0] = 1
	board[2][1] = -1
	checkersView := checkers.PlayerView{
		Board:  board,
		YouAre: "white",
		LegalMoves: []checkers.LegalMove{
			{From: [2]int{5, 0}, To: [2]int{4, 1}, Capture: false},
			{From: [2]int{5, 0}, To: [2]int{4, 1}, Capture: false},
		},
	}
	rawCheckers, err := ChooseCheckersMove(checkersView, SkillApex)
	if err != nil || !strings.Contains(string(rawCheckers), "from") {
		t.Fatalf("checkers AI failed: err=%v raw=%s", err, string(rawCheckers))
	}

	buraView := bura.PlayerView{
		Phase:     "attack",
		TrumpSuit: "H",
		Hand:      []string{"AS", "10S", "7C"},
		OwnPoints: 12,
	}
	rawBura, err := ChooseBuraMove(buraView, SkillApex)
	if err != nil || !strings.Contains(string(rawBura), "attack") {
		t.Fatalf("bura AI failed: err=%v raw=%s", err, string(rawBura))
	}

	pokerView := poker.TableView{
		BigBlind:   "0.10",
		CurrentBet: "0.20",
		MinRaise:   "0.20",
		PotTotal:   "0.50",
		Seats: []poker.SeatView{
			{
				SeatIndex: 0,
				Occupied:  true,
				UserID:    55,
				Stack:     "10.00",
				StreetBet: "0.10",
				HoleCards: []string{"AS", "KS"},
			},
		},
	}
	dec := ChoosePokerAction(pokerView, 55, SkillApex, 75)
	if dec.Action != "call" && dec.Action != "raise" {
		t.Fatalf("expected aggressive action with AKs, got %s", dec.Action)
	}
}

func TestPokerSeatViewHidesIsBot(t *testing.T) {
	seat := poker.SeatView{
		SeatIndex: 1,
		Occupied:  true,
		UserID:    99,
		Username:  "dmitry_k",
		IsBot:     true,
	}
	raw, err := json.Marshal(seat)
	if err != nil {
		t.Fatalf("marshal seat view: %v", err)
	}
	if strings.Contains(string(raw), "is_bot") {
		t.Fatalf("player-facing SeatView leaked is_bot: %s", string(raw))
	}
}
