package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/config"
)

type fakeCardGame struct {
	players []int64
	hands   map[int64][]string
	turn    int64
}

func (g *fakeCardGame) Code() string {
	return "fake_cards"
}

func (g *fakeCardGame) Init(playerIDs []int64) error {
	g.players = playerIDs
	g.turn = playerIDs[0]
	g.hands = map[int64][]string{
		playerIDs[0]: {"AS", "KH"},
		playerIDs[1]: {"7C", "8D"},
	}
	return nil
}

func (g *fakeCardGame) ApplyMove(playerID int64, rawPayload json.RawMessage) (Result, error) {
	if playerID != g.turn {
		return Result{}, ErrForbidden
	}
	if len(g.players) == 2 {
		g.turn = opponentOf(g.players, playerID)
	}
	return Result{}, nil
}

func (g *fakeCardGame) CurrentTurn() int64 {
	return g.turn
}

func (g *fakeCardGame) StateForPlayer(playerID int64) any {
	return map[string]any{
		"hand": g.hands[playerID],
	}
}

func (g *fakeCardGame) Serialize() (json.RawMessage, error) {
	return json.Marshal(g.hands)
}

type captureBroadcaster struct {
	mu       sync.Mutex
	messages map[int64][]any
}

func (b *captureBroadcaster) SendToUser(userID int64, payload any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.messages[userID] = append(b.messages[userID], payload)
}

func TestCheckJoinAllowed(t *testing.T) {
	if err := checkJoinAllowed(config.EnvDev, 10, 10, "1.1.1.1", "2.2.2.2"); !errors.Is(err, ErrSelfJoin) {
		t.Fatalf("expected ErrSelfJoin in dev, got %v", err)
	}
	if err := checkJoinAllowed(config.EnvProd, 10, 10, "1.1.1.1", "2.2.2.2"); !errors.Is(err, ErrSelfJoin) {
		t.Fatalf("expected ErrSelfJoin in prod, got %v", err)
	}
	if err := checkJoinAllowed(config.EnvDev, 10, 20, "1.1.1.1", "1.1.1.1"); err != nil {
		t.Fatalf("expected same IP allowed in dev, got %v", err)
	}
	if err := checkJoinAllowed(config.EnvProd, 10, 20, "1.1.1.1", "1.1.1.1"); !errors.Is(err, ErrSameIP) {
		t.Fatalf("expected ErrSameIP in prod, got %v", err)
	}
	if err := checkJoinAllowed(config.EnvProd, 10, 20, "1.1.1.1", "2.2.2.2"); err != nil {
		t.Fatalf("expected different IPs allowed in prod, got %v", err)
	}
}

func TestClientIP(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Forwarded-For", "203.0.113.5, 10.0.0.1")
	req.RemoteAddr = "127.0.0.1:54321"
	if got := ClientIP(req); got != "127.0.0.1" {
		t.Fatalf("expected direct remote addr 127.0.0.1 without trusted proxy, got %q", got)
	}

	reqReal := httptest.NewRequest("GET", "/", nil)
	reqReal.Header.Set("X-Real-IP", "198.51.100.9")
	reqReal.RemoteAddr = "192.0.2.15:9000"
	if got := ClientIP(reqReal); got != "192.0.2.15" {
		t.Fatalf("expected direct remote addr 192.0.2.15 without trusted proxy, got %q", got)
	}

	reqRemote := httptest.NewRequest("GET", "/", nil)
	reqRemote.RemoteAddr = "192.0.2.10:8080"
	if got := ClientIP(reqRemote); got != "192.0.2.10" {
		t.Fatalf("expected 192.0.2.10, got %q", got)
	}
}

func TestBroadcastStateIsolatedPerPlayer(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	manager := NewMatchManager(nil, nil, Config{AppEnv: config.EnvDev}, logger)
	broadcaster := &captureBroadcaster{messages: make(map[int64][]any)}
	manager.SetBroadcaster(broadcaster)

	game := &fakeCardGame{}
	if err := game.Init([]int64{101, 202}); err != nil {
		t.Fatalf("init game: %v", err)
	}

	am := &activeMatch{
		id:               7,
		gameCode:         game.Code(),
		playerIDs:        []int64{101, 202},
		game:             game,
		disconnectTimers: make(map[int64]*time.Timer),
		disconnectGen:    make(map[int64]uint64),
	}

	am.mu.Lock()
	manager.broadcastStateLocked(am)
	am.mu.Unlock()

	p1Raw, err := json.Marshal(broadcaster.messages[101][0])
	if err != nil {
		t.Fatalf("marshal p1 state: %v", err)
	}
	p2Raw, err := json.Marshal(broadcaster.messages[202][0])
	if err != nil {
		t.Fatalf("marshal p2 state: %v", err)
	}

	p1Text := string(p1Raw)
	p2Text := string(p2Raw)
	if !strings.Contains(p1Text, "AS") || strings.Contains(p1Text, "7C") {
		t.Fatalf("player 1 view leaked hidden cards: %s", p1Text)
	}
	if !strings.Contains(p2Text, "7C") || strings.Contains(p2Text, "AS") {
		t.Fatalf("player 2 view leaked hidden cards: %s", p2Text)
	}
}

func TestDisconnectTimerCanceledOnReconnect(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	manager := NewMatchManager(nil, nil, Config{
		AppEnv:          config.EnvDev,
		TurnTimeout:     5 * time.Second,
		DisconnectGrace: 200 * time.Millisecond,
	}, logger)
	broadcaster := &captureBroadcaster{messages: make(map[int64][]any)}
	manager.SetBroadcaster(broadcaster)

	game := &fakeCardGame{}
	_ = game.Init([]int64{1, 2})
	am := &activeMatch{
		id:               99,
		gameCode:         game.Code(),
		playerIDs:        []int64{1, 2},
		game:             game,
		disconnectTimers: make(map[int64]*time.Timer),
		disconnectGen:    make(map[int64]uint64),
	}
	manager.registerActiveMatch(am)
	defer manager.Stop()

	manager.HandleConnect(1)
	manager.HandleDisconnect(1)

	am.mu.Lock()
	_, hasTimer := am.disconnectTimers[1]
	am.mu.Unlock()
	if !hasTimer {
		t.Fatalf("expected disconnect timer started for user 1")
	}

	manager.HandleConnect(1)

	am.mu.Lock()
	_, hasTimer = am.disconnectTimers[1]
	am.mu.Unlock()
	if hasTimer {
		t.Fatalf("expected disconnect timer canceled on reconnect")
	}

	time.Sleep(250 * time.Millisecond)
	if manager.getActiveMatch(99) == nil {
		t.Fatalf("expected match still active after reconnect")
	}
}

func TestGenerateRNGCommitmentAndInviteCode(t *testing.T) {
	initial := json.RawMessage(`{"deck":["AS","KH"],"turn":1}`)
	seed1, hash1, err := generateRNGCommitment(initial)
	if err != nil {
		t.Fatalf("generate rng commitment 1: %v", err)
	}
	seed2, hash2, err := generateRNGCommitment(initial)
	if err != nil {
		t.Fatalf("generate rng commitment 2: %v", err)
	}
	if len(hash1) != 64 || hash1 == hash2 || seed1 == seed2 {
		t.Fatalf("expected unique 64-char sha256 hashes, got %q and %q", hash1, hash2)
	}
	sum := sha256.Sum256([]byte(seed1))
	if hex.EncodeToString(sum[:]) != hash1 {
		t.Fatalf("hash does not match sha256(seed)")
	}

	code, err := generateInviteCode()
	if err != nil {
		t.Fatalf("generate invite code: %v", err)
	}
	if len(code) != inviteCodeLength {
		t.Fatalf("expected invite code length %d, got %d", inviteCodeLength, len(code))
	}
	for _, ch := range code {
		if !strings.ContainsRune(inviteCodeAlphabet, ch) {
			t.Fatalf("unexpected character %q in invite code %q", ch, code)
		}
	}
}

func TestStateMessageIncludesRNGSeedHashNotSeed(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	manager := NewMatchManager(nil, nil, Config{AppEnv: config.EnvDev}, logger)
	broadcaster := &captureBroadcaster{messages: make(map[int64][]any)}
	manager.SetBroadcaster(broadcaster)

	game := &fakeCardGame{}
	_ = game.Init([]int64{101, 202})

	am := &activeMatch{
		id:               12,
		gameCode:         game.Code(),
		playerIDs:        []int64{101, 202},
		game:             game,
		rngSeed:          "top-secret-seed-value",
		rngSeedHash:      "deadbeefhash",
		disconnectTimers: make(map[int64]*time.Timer),
		disconnectGen:    make(map[int64]uint64),
	}

	am.mu.Lock()
	manager.broadcastStateLocked(am)
	am.mu.Unlock()

	raw, err := json.Marshal(broadcaster.messages[101][0])
	if err != nil {
		t.Fatalf("marshal state message: %v", err)
	}
	text := string(raw)
	if !strings.Contains(text, "deadbeefhash") {
		t.Fatalf("expected rng_seed_hash in state message: %s", text)
	}
	if strings.Contains(text, "top-secret-seed-value") {
		t.Fatalf("rng_seed leaked in state message: %s", text)
	}
}

func TestOnMatchTurnAndSubmitBotMovePipeline(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	devManager := NewMatchManager(nil, nil, Config{AppEnv: config.EnvDev}, logger)
	broadcaster := &captureBroadcaster{messages: make(map[int64][]any)}
	devManager.SetBroadcaster(broadcaster)

	var (
		cbMatchID  int64
		cbGameCode string
		cbTurnID   int64
		cbView     any
	)
	devManager.SetOnMatchTurn(func(matchID int64, gameCode string, turnUserID int64, eng GameEngine) {
		cbMatchID = matchID
		cbGameCode = gameCode
		cbTurnID = turnUserID
		cbView = eng.StateForPlayer(turnUserID)
		if _, err := eng.ApplyMove(turnUserID, json.RawMessage(`{}`)); !errors.Is(err, ErrForbidden) {
			t.Errorf("expected immutable snapshot ApplyMove rejected, got %v", err)
		}
	})

	game := &fakeCardGame{}
	_ = game.Init([]int64{10, 20})
	am := &activeMatch{
		id:               55,
		gameCode:         game.Code(),
		playerIDs:        []int64{10, 20},
		game:             game,
		rngSeedHash:      "abc123",
		disconnectTimers: make(map[int64]*time.Timer),
		disconnectGen:    make(map[int64]uint64),
	}
	devManager.registerActiveMatch(am)
	defer devManager.Stop()

	if err := devManager.SubmitBotMove(context.Background(), 55, 10, json.RawMessage(`{}`)); err != nil {
		t.Fatalf("expected bot move accepted in dev, got %v", err)
	}
	if cbMatchID != 55 || cbGameCode != "fake_cards" || cbTurnID != 20 {
		t.Fatalf("unexpected OnMatchTurn callback args: match=%d game=%s turn=%d", cbMatchID, cbGameCode, cbTurnID)
	}
	rawView, _ := json.Marshal(cbView)
	if !strings.Contains(string(rawView), "7C") || strings.Contains(string(rawView), "AS") {
		t.Fatalf("snapshot state leaked wrong player's cards: %s", string(rawView))
	}
	if len(broadcaster.messages[10]) != 1 || len(broadcaster.messages[20]) != 1 {
		t.Fatalf("expected move broadcast to both players")
	}

	prodManager := NewMatchManager(nil, nil, Config{AppEnv: config.EnvProd}, logger)
	turnCalled := false
	tableCalled := false
	prodManager.SetOnMatchTurn(func(int64, string, int64, GameEngine) {
		turnCalled = true
	})
	prodManager.SetOnTableCreated(func(int64, string, int64, decimal.Decimal) {
		tableCalled = true
	})
	prodManager.notifyMatchTurn(55, "fake_cards", 20, newTurnSnapshot(game, 20, json.RawMessage(`{}`)))
	prodManager.notifyTableCreated(55, "fake_cards", 10, decimal.RequireFromString("1.0"))
	if turnCalled || tableCalled {
		t.Fatalf("expected dev callbacks strictly disabled in prod")
	}
	if err := prodManager.SubmitBotMove(context.Background(), 55, 20, json.RawMessage(`{}`)); !errors.Is(err, ErrBotSimulationDisabled) {
		t.Fatalf("expected ErrBotSimulationDisabled in prod, got %v", err)
	}
}

func TestSpectatorReceivesZeroViewAndCannotAct(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	manager := NewMatchManager(nil, nil, Config{AppEnv: config.EnvDev, TurnTimeout: 30 * time.Second}, logger)
	broadcaster := &captureBroadcaster{messages: make(map[int64][]any)}
	manager.SetBroadcaster(broadcaster)

	game := &fakeCardGame{}
	_ = game.Init([]int64{101, 202})
	am := &activeMatch{
		id:               77,
		gameCode:         game.Code(),
		playerIDs:        []int64{101, 202},
		game:             game,
		spectators:       make(map[int64]struct{}),
		disconnectTimers: make(map[int64]*time.Timer),
		disconnectGen:    make(map[int64]uint64),
	}
	manager.registerActiveMatch(am)
	defer manager.Stop()

	if err := manager.SpectateMatch(77, 999); err != nil {
		t.Fatalf("spectate failed: %v", err)
	}
	if len(broadcaster.messages[999]) != 1 {
		t.Fatalf("expected spectator to receive initial state")
	}
	raw, _ := json.Marshal(broadcaster.messages[999][0])
	if strings.Contains(string(raw), "AS") || strings.Contains(string(raw), "7C") {
		t.Fatalf("spectator leaked private card data: %s", string(raw))
	}

	if err := manager.SubmitMove(context.Background(), 77, 999, json.RawMessage(`{}`)); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected spectator move forbidden, got %v", err)
	}
	if err := manager.ForfeitMatch(context.Background(), 77, 999); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected spectator forfeit forbidden, got %v", err)
	}

	if err := manager.SubmitMove(context.Background(), 77, 101, json.RawMessage(`{}`)); err != nil {
		t.Fatalf("player move failed: %v", err)
	}
	if len(broadcaster.messages[999]) != 2 {
		t.Fatalf("expected spectator to receive live update after move, got %d", len(broadcaster.messages[999]))
	}

	manager.UnspectateMatch(77, 999)
	if err := manager.SubmitMove(context.Background(), 77, 202, json.RawMessage(`{}`)); err != nil {
		t.Fatalf("second player move failed: %v", err)
	}
	if len(broadcaster.messages[999]) != 2 {
		t.Fatalf("expected unspectated user to stop receiving updates, got %d", len(broadcaster.messages[999]))
	}
}

func TestNormalizeTimeControlAndNetPayout(t *testing.T) {
	if got, err := normalizeTimeControl("chess", 0); err != nil || got != 300 {
		t.Fatalf("expected chess default 300, got (%d, %v)", got, err)
	}
	for _, valid := range []int{180, 300, 600} {
		if got, err := normalizeTimeControl("chess", valid); err != nil || got != valid {
			t.Fatalf("expected chess %d accepted, got (%d, %v)", valid, got, err)
		}
	}
	if _, err := normalizeTimeControl("chess", 30); !errors.Is(err, ErrInvalidTimeControl) {
		t.Fatalf("expected 30s rejected for chess, got %v", err)
	}
	if got, err := normalizeTimeControl("checkers", 0); err != nil || got != 0 {
		t.Fatalf("expected checkers 0, got (%d, %v)", got, err)
	}
	pot, net := calculatePotAndNetPayout(decimal.RequireFromString("10"), decimal.RequireFromString("6"))
	if pot != "20.000000000" || net != "18.800000000" {
		t.Fatalf("unexpected pot/net: %s / %s", pot, net)
	}
}

func TestEngineMinStakeAndTableTakenErrorMappings(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewHandler(NewMatchManager(nil, nil, Config{AppEnv: config.EnvProd}, logger), logger)

	recMin := httptest.NewRecorder()
	h.handleError(recMin, "min_stake_test", ErrMinStake)
	if recMin.Code != 400 || !strings.Contains(recMin.Body.String(), "Minimal stavka 0.1 TON") {
		t.Fatalf("expected 400 Minimal stavka 0.1 TON, got code=%d body=%s", recMin.Code, recMin.Body.String())
	}

	recTaken := httptest.NewRecorder()
	h.handleError(recTaken, "table_taken_test", ErrTableTaken)
	if recTaken.Code != 409 {
		t.Fatalf("expected 409 for ErrTableTaken, got code=%d body=%s", recTaken.Code, recTaken.Body.String())
	}
}
