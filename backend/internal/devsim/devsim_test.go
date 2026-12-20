package devsim

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/config"
	"pvp-platform/backend/internal/games/bura"
	"pvp-platform/backend/internal/games/checkers"
	chessgame "pvp-platform/backend/internal/games/chess"
	"pvp-platform/backend/internal/games/engine"
	"pvp-platform/backend/internal/games/poker"
)

func TestSeederMissingFileAndProdDisabled(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	missingPath := filepath.Join(t.TempDir(), "does_not_exist.json")

	prodSeeder := NewSeeder(nil, nil, missingPath, config.EnvProd, true, logger)
	if err := prodSeeder.Seed(context.Background()); err != nil {
		t.Fatalf("expected prod seeder silent no-op, got %v", err)
	}
	res, err := prodSeeder.ResetOpenLobbyTables(context.Background(), nil)
	if err != nil || res.Status != "disabled" {
		t.Fatalf("expected disabled reset in prod, got res=%+v err=%v", res, err)
	}

	devOffSeeder := NewSeeder(nil, nil, missingPath, config.EnvDev, false, logger)
	if err := devOffSeeder.Seed(context.Background()); err != nil {
		t.Fatalf("expected disabled dev seeder silent no-op, got %v", err)
	}

	devMissingSeeder := NewSeeder(nil, nil, missingPath, config.EnvDev, true, logger)
	if err := devMissingSeeder.Seed(context.Background()); err != nil {
		t.Fatalf("expected missing seed file silent no-op, got %v", err)
	}
}

func TestFakeSeedJSONIfPresent(t *testing.T) {
	seedPath := filepath.Join("..", "..", "..", "devdata", "fake_seed.json")
	raw, err := os.ReadFile(seedPath)
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("devdata/fake_seed.json not present")
	}
	if err != nil {
		t.Fatalf("read fake_seed.json: %v", err)
	}

	var data SeedData
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatalf("parse fake_seed.json: %v", err)
	}

	expectedBots := []string{
		"Rustam_Pro", "Aziz_88", "Jasur_77", "Malika_Q", "Bekzod_T",
		"Sardor_UZ", "Diyor_K", "Shahzoda", "Timur_S", "Nodir_95",
	}
	if len(data.Bots) != len(expectedBots) {
		t.Fatalf("expected %d bots, got %d", len(expectedBots), len(data.Bots))
	}
	botSet := make(map[string]bool, len(data.Bots))
	for _, b := range data.Bots {
		if !slices.Contains(expectedBots, b.Username) {
			t.Fatalf("unexpected bot username %q", b.Username)
		}
		if b.ELORating < 1150 || b.ELORating > 1520 {
			t.Fatalf("bot %s elo %d outside 1150..1520", b.Username, b.ELORating)
		}
		bal, err := decimal.NewFromString(b.Balance)
		if err != nil || !bal.Equal(decimal.NewFromInt(500)) {
			t.Fatalf("bot %s expected 500 TON balance, got %s", b.Username, b.Balance)
		}
		botSet[b.Username] = true
	}

	if len(data.OpenTables) != 6 {
		t.Fatalf("expected 6 open tables, got %d", len(data.OpenTables))
	}
	gameCounts := map[string]int{}
	stakesSeen := map[string]bool{}
	for _, ot := range data.OpenTables {
		if !botSet[ot.Creator] {
			t.Fatalf("open table %s creator %s not in bots", ot.Key, ot.Creator)
		}
		gameCounts[ot.GameCode]++
		st, err := decimal.NewFromString(ot.StakeAmount)
		if err != nil {
			t.Fatalf("invalid open table stake %s", ot.StakeAmount)
		}
		stakesSeen[st.String()] = true
	}
	for _, code := range []string{"checkers", "bura", "chess"} {
		if gameCounts[code] != 2 {
			t.Fatalf("expected 2 open tables for %s, got %d", code, gameCounts[code])
		}
	}
	for _, stake := range []string{"0.5", "1", "2", "5"} {
		if !stakesSeen[stake] {
			t.Fatalf("expected stake %s TON in open tables", stake)
		}
	}

	tableLimits := map[string]struct {
		maxSeats int
		wantBots int
	}{
		"Toshkent Micro #1": {maxSeats: 5, wantBots: 3},
		"Samarqand Low #2":  {maxSeats: 5, wantBots: 3},
		"Grand Ring #1":     {maxSeats: 9, wantBots: 6},
		"VIP Ring #2":       {maxSeats: 9, wantBots: 5},
	}
	seatCounts := map[string]int{}
	usedSeats := map[string]map[int]bool{}
	usedBots := map[string]map[string]bool{}
	for _, ps := range data.PokerSeats {
		lim, ok := tableLimits[ps.TableName]
		if !ok {
			t.Fatalf("unknown poker table %q", ps.TableName)
		}
		if ps.SeatIndex < 0 || ps.SeatIndex >= lim.maxSeats {
			t.Fatalf("invalid seat index %d for %s", ps.SeatIndex, ps.TableName)
		}
		if usedSeats[ps.TableName] == nil {
			usedSeats[ps.TableName] = map[int]bool{}
			usedBots[ps.TableName] = map[string]bool{}
		}
		if usedSeats[ps.TableName][ps.SeatIndex] {
			t.Fatalf("duplicate seat %d on %s", ps.SeatIndex, ps.TableName)
		}
		if usedBots[ps.TableName][ps.Username] {
			t.Fatalf("duplicate bot %s on %s", ps.Username, ps.TableName)
		}
		if !botSet[ps.Username] {
			t.Fatalf("unknown poker bot %s", ps.Username)
		}
		usedSeats[ps.TableName][ps.SeatIndex] = true
		usedBots[ps.TableName][ps.Username] = true
		seatCounts[ps.TableName]++
	}
	for name, lim := range tableLimits {
		if seatCounts[name] != lim.wantBots {
			t.Fatalf("table %s expected %d bots, got %d", name, lim.wantBots, seatCounts[name])
		}
	}

	if len(data.Tournaments) != 2 {
		t.Fatalf("expected 2 tournaments, got %d", len(data.Tournaments))
	}
	if len(data.ManualWithdrawals) != 2 {
		t.Fatalf("expected 2 manual withdrawals, got %d", len(data.ManualWithdrawals))
	}
	if len(data.FinishedMatches) == 0 || len(data.FinishedPokerHands) == 0 {
		t.Fatalf("expected finished matches and poker hands for leaderboard history")
	}
}

func TestChooseCheckersMovePrefersCaptureAndPlaysValidMove(t *testing.T) {
	view := checkers.PlayerView{
		YouAre: "white",
		LegalMoves: []checkers.LegalMove{
			{From: [2]int{5, 0}, To: [2]int{4, 1}, Capture: false},
			{From: [2]int{5, 2}, To: [2]int{3, 4}, Capture: true},
		},
	}
	raw, ok := chooseCheckersMove(view)
	if !ok {
		t.Fatalf("expected checkers move")
	}
	var mv struct {
		From [2]int `json:"from"`
		To   [2]int `json:"to"`
	}
	if err := json.Unmarshal(raw, &mv); err != nil {
		t.Fatalf("unmarshal checkers move: %v", err)
	}
	if mv.From != [2]int{5, 2} || mv.To != [2]int{3, 4} {
		t.Fatalf("expected capture move [5,2]->[3,4], got %+v", mv)
	}

	game := checkers.New()
	if err := game.Init([]int64{10, 20}); err != nil {
		t.Fatalf("init checkers: %v", err)
	}
	startView := game.StateForPlayer(10).(checkers.PlayerView)
	moveRaw, ok := chooseCheckersMove(startView)
	if !ok {
		t.Fatalf("expected valid opening checkers move")
	}
	if _, err := game.ApplyMove(10, moveRaw); err != nil {
		t.Fatalf("bot checkers move rejected: %v (payload=%s)", err, string(moveRaw))
	}
}

func TestChooseBuraMoveLogicAndEngineAcceptance(t *testing.T) {
	buraView := bura.PlayerView{
		Phase:          "attack",
		TrumpSuit:      "S",
		Hand:           []string{"6S", "10S", "AS"},
		CanDeclareBura: true,
	}
	raw, ok := chooseBuraMove(buraView)
	if !ok {
		t.Fatalf("expected declare_bura payload")
	}
	var act map[string]any
	_ = json.Unmarshal(raw, &act)
	if act["action"] != "declare_bura" {
		t.Fatalf("expected declare_bura, got %v", act)
	}

	winView := bura.PlayerView{
		Phase:     "attack",
		TrumpSuit: "H",
		Hand:      []string{"6S", "7C", "8D"},
		OwnPoints: 31,
	}
	raw, ok = chooseBuraMove(winView)
	if !ok {
		t.Fatalf("expected declare_win payload")
	}
	act = nil
	_ = json.Unmarshal(raw, &act)
	if act["action"] != "declare_win" {
		t.Fatalf("expected declare_win, got %v", act)
	}

	beatView := bura.PlayerView{
		Phase:       "defend",
		TrumpSuit:   "S",
		AttackCards: []string{"JH"},
		Hand:        []string{"KH", "AS", "6C"},
	}
	raw, ok = chooseBuraMove(beatView)
	if !ok {
		t.Fatalf("expected defend beat payload")
	}
	var def struct {
		Action string   `json:"action"`
		Cards  []string `json:"cards"`
		Take   bool     `json:"take"`
	}
	_ = json.Unmarshal(raw, &def)
	if def.Action != "defend" || !def.Take || len(def.Cards) != 1 || def.Cards[0] != "KH" {
		t.Fatalf("expected cheapest beating card KH with take=true, got %+v", def)
	}

	loseView := bura.PlayerView{
		Phase:       "defend",
		TrumpSuit:   "S",
		AttackCards: []string{"AS"},
		Hand:        []string{"10H", "6C", "KC"},
	}
	raw, ok = chooseBuraMove(loseView)
	if !ok {
		t.Fatalf("expected defend discard payload")
	}
	def = struct {
		Action string   `json:"action"`
		Cards  []string `json:"cards"`
		Take   bool     `json:"take"`
	}{}
	_ = json.Unmarshal(raw, &def)
	if def.Action != "defend" || def.Take || len(def.Cards) != 1 || def.Cards[0] != "6C" {
		t.Fatalf("expected lowest discard 6C with take=false, got %+v", def)
	}

	game := bura.New()
	if err := game.Init([]int64{10, 20}); err != nil {
		t.Fatalf("init bura: %v", err)
	}
	for range 20 {
		turn := game.CurrentTurn()
		if turn == 0 {
			break
		}
		pv := game.StateForPlayer(turn).(bura.PlayerView)
		payload, ok := chooseBuraMove(pv)
		if !ok {
			t.Fatalf("bura bot returned no move for state %+v", pv)
		}
		res, err := game.ApplyMove(turn, payload)
		if err != nil {
			t.Fatalf("bura bot move rejected: %v payload=%s view=%+v", err, string(payload), pv)
		}
		if res.Finished {
			return
		}
	}
}

func TestChooseChessMoveFindsMateAndPlaysLegal(t *testing.T) {
	mateFEN := "6k1/5Q2/6K1/8/8/8/8/8 w - - 0 1"
	best, ok := selectBestChessUCI(mateFEN, []string{"f7g7", "f7f8", "f7e7"})
	if !ok || best != "f7g7" {
		t.Fatalf("expected mate move f7g7, got %q (ok=%v)", best, ok)
	}

	game := chessgame.New()
	if err := game.Init([]int64{10, 20}); err != nil {
		t.Fatalf("init chess: %v", err)
	}
	startView := game.StateForPlayer(10).(chessgame.PlayerView)
	raw, ok := chooseChessMove(startView)
	if !ok {
		t.Fatalf("expected chess move")
	}
	if _, err := game.ApplyMove(10, raw); err != nil {
		t.Fatalf("chess bot move rejected: %v payload=%s", err, string(raw))
	}
}

func TestDecidePokerActionAndBustedRebuy(t *testing.T) {
	strongState := poker.TableView{
		HandActive:    true,
		BigBlind:      "0.100000000",
		PotTotal:      "0.500000000",
		ToCall:        "0.200000000",
		MinRaiseTotal: "0.400000000",
		MaxRaiseTotal: "5.000000000",
		CanCheck:      false,
		CanRaise:      true,
		HeroSeatIndex: 0,
		Seats: []poker.SeatView{
			{SeatIndex: 0, Occupied: true, IsBot: true, UserID: 1, HoleCards: []string{"AS", "AH"}},
		},
	}
	action, amount := decidePokerAction(strongState, 10)
	if action != "raise" {
		t.Fatalf("expected raise with pocket aces, got %s", action)
	}
	if amount.LessThan(decimal.RequireFromString("0.4")) || amount.GreaterThan(decimal.RequireFromString("5.0")) {
		t.Fatalf("raise amount %s out of bounds", amount.String())
	}

	weakBigBet := poker.TableView{
		HandActive:    true,
		BigBlind:      "0.100000000",
		PotTotal:      "0.800000000",
		ToCall:        "0.600000000",
		CanCheck:      false,
		CanRaise:      false,
		HeroSeatIndex: 0,
		Seats: []poker.SeatView{
			{SeatIndex: 0, Occupied: true, IsBot: true, UserID: 1, HoleCards: []string{"2C", "7D"}},
		},
	}
	action, _ = decidePokerAction(weakBigBet, 90)
	if action != "fold" {
		t.Fatalf("expected fold with 2c7d facing big bet, got %s", action)
	}

	checkState := poker.TableView{
		HandActive:    true,
		BigBlind:      "0.100000000",
		PotTotal:      "0.200000000",
		ToCall:        "0.000000000",
		CanCheck:      true,
		CanRaise:      false,
		HeroSeatIndex: 0,
		Seats: []poker.SeatView{
			{SeatIndex: 0, Occupied: true, IsBot: true, UserID: 1, HoleCards: []string{"4C", "9D"}},
		},
	}
	action, _ = decidePokerAction(checkState, 50)
	if action != "check" {
		t.Fatalf("expected check when free, got %s", action)
	}
}

func TestHandlerRoutesDisabledOutsideDevSimulation(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	passAuth := func(next http.Handler) http.Handler { return next }

	prodMux := http.NewServeMux()
	NewHandler(nil, nil, nil, nil, nil, config.EnvProd, true, logger).RegisterRoutes(prodMux, passAuth)

	for _, path := range []string{"/api/v1/dev/tournaments/1/fill-bots", "/api/v1/dev/reset-sim"} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		rec := httptest.NewRecorder()
		prodMux.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 in prod for %s, got %d", path, rec.Code)
		}
	}

	devOffMux := http.NewServeMux()
	NewHandler(nil, nil, nil, nil, nil, config.EnvDev, false, logger).RegisterRoutes(devOffMux, passAuth)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/dev/reset-sim", nil)
	rec := httptest.NewRecorder()
	devOffMux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when DEV_SIMULATION=false, got %d", rec.Code)
	}
}

func TestPokerBotSimulatorLifecycleAndRace(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr := poker.NewManager(nil, nil, poker.ManagerConfig{
		AppEnv:        config.EnvDev,
		NextHandDelay: time.Hour,
	}, logger)
	sim := NewPokerBotSimulator(context.Background(), nil, nil, mgr, PokerBotConfig{
		MinActionDelay: 5 * time.Millisecond,
		MaxActionDelay: 10 * time.Millisecond,
		RebuyDelay:     5 * time.Millisecond,
	}, logger)
	defer sim.Stop()
	defer mgr.Stop()

	mgr.SetOnPokerTurn(sim.OnPokerTurn)
	mgr.SetOnPokerHandFinished(sim.OnPokerHandFinished)

	matchSim := NewMatchBotSimulator(context.Background(), nil, nil, engine.NewMatchManager(nil, nil, engine.Config{
		AppEnv: config.EnvDev,
	}, logger), MatchBotConfig{
		AutoJoinDelay: 5 * time.Millisecond,
		MinMoveDelay:  5 * time.Millisecond,
		MaxMoveDelay:  10 * time.Millisecond,
	}, logger)
	defer matchSim.Stop()

	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sim.OnPokerTurn(1, int64(idx+1), poker.TableView{
				HeroSeatIndex: 0,
				Seats:         []poker.SeatView{{SeatIndex: 0, Occupied: true, IsBot: true, UserID: int64(idx + 1)}},
			})
			sim.OnPokerHandFinished(1, poker.TableView{
				MinBuyIn: "1.0",
				MaxBuyIn: "5.0",
				Seats:    []poker.SeatView{{SeatIndex: 0, Occupied: true, IsBot: true, UserID: int64(idx + 1), Stack: "0.000000000"}},
			})
			matchSim.OnTableCreated(int64(idx+1), "checkers", int64(idx+100), decimal.NewFromInt(1))
			matchSim.OnMatchTurn(int64(idx+1), "checkers", int64(idx+200), nil)
		}(i)
	}
	wg.Wait()
	time.Sleep(25 * time.Millisecond)
}
