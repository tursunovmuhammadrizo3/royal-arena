package ws

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pvp-platform/backend/internal/config"
	"pvp-platform/backend/internal/games/bura"
	"pvp-platform/backend/internal/games/engine"
)

type fakePokerHandler struct {
	joinedTable int64
	joinedUser  int64
	leftTable   int64
	leftUser    int64
	actionTable int64
	actionUser  int64
	actionBody  string
	err         error
}

func (f *fakePokerHandler) JoinTable(_ context.Context, tableID int64, userID int64) error {
	f.joinedTable = tableID
	f.joinedUser = userID
	return f.err
}

func (f *fakePokerHandler) LeaveTable(_ context.Context, tableID int64, userID int64) error {
	f.leftTable = tableID
	f.leftUser = userID
	return f.err
}

func (f *fakePokerHandler) ApplyAction(_ context.Context, tableID int64, userID int64, payload json.RawMessage) error {
	f.actionTable = tableID
	f.actionUser = userID
	f.actionBody = string(payload)
	return f.err
}

func TestIsOriginAllowed(t *testing.T) {
	origins := []string{"https://tma.example.com", "http://localhost:4200"}
	if !isOriginAllowed("", origins, false) {
		t.Fatalf("expected empty origin allowed")
	}
	if !isOriginAllowed("https://tma.example.com", origins, false) {
		t.Fatalf("expected configured origin allowed")
	}
	if isOriginAllowed("https://evil.example.com", origins, false) {
		t.Fatalf("expected foreign origin rejected")
	}
	if !isOriginAllowed("https://any.example.com", []string{"*"}, true) {
		t.Fatalf("expected wildcard origin allowed")
	}
}

func TestHandleWSMissingToken(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := NewHub(nil, logger)
	handler := NewHandler(hub, nil, nil, logger)

	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	rec := httptest.NewRecorder()
	handler.handleWS(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing token, got %d", rec.Code)
	}
}

func TestHubSendToUserIsolation(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := NewHub(nil, logger)
	c1 := &Client{hub: hub, userID: 1, send: make(chan []byte, 4)}
	c2 := &Client{hub: hub, userID: 2, send: make(chan []byte, 4)}
	hub.register(c1)
	hub.register(c2)

	hub.SendToUser(1, map[string]string{"secret": "user1-card"})

	select {
	case msg := <-c1.send:
		if !strings.Contains(string(msg), "user1-card") {
			t.Fatalf("unexpected payload for user 1: %s", string(msg))
		}
	default:
		t.Fatalf("expected message delivered to user 1")
	}

	select {
	case msg := <-c2.send:
		t.Fatalf("user 2 received user 1 payload: %s", string(msg))
	default:
	}
}

func TestPingPeriodIs25Seconds(t *testing.T) {
	if pingPeriod != 25*time.Second {
		t.Fatalf("expected 25s heartbeat pingPeriod, got %s", pingPeriod)
	}
}

func TestOnlineCountMultipleTabsAndBroadcast(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := NewHub(nil, logger)

	c1a := &Client{hub: hub, userID: 1, send: make(chan []byte, 4)}
	c1b := &Client{hub: hub, userID: 1, send: make(chan []byte, 4)}
	c2 := &Client{hub: hub, userID: 2, send: make(chan []byte, 4)}

	if changed := hub.register(c1a); !changed || hub.OnlineCount() != 1 {
		t.Fatalf("expected count 1 changed=true, got count=%d changed=%v", hub.OnlineCount(), changed)
	}
	if changed := hub.register(c1b); changed || hub.OnlineCount() != 1 {
		t.Fatalf("expected second tab same user count=1 changed=false, got count=%d changed=%v", hub.OnlineCount(), changed)
	}
	if changed := hub.register(c2); !changed || hub.OnlineCount() != 2 {
		t.Fatalf("expected count 2 changed=true, got count=%d changed=%v", hub.OnlineCount(), changed)
	}

	hub.BroadcastOnlineCount()
	for _, ch := range []chan []byte{c1a.send, c1b.send, c2.send} {
		select {
		case msg := <-ch:
			if !strings.Contains(string(msg), `"type":"online_count"`) || !strings.Contains(string(msg), `"count":2`) {
				t.Fatalf("unexpected online_count payload: %s", string(msg))
			}
		default:
			t.Fatalf("expected online_count broadcast delivered")
		}
	}

	if _, changed := hub.unregister(c1a); changed || hub.OnlineCount() != 2 {
		t.Fatalf("expected count still 2 after closing 1 of 2 tabs")
	}
	if _, changed := hub.unregister(c1b); !changed || hub.OnlineCount() != 1 {
		t.Fatalf("expected count 1 after closing last tab for user 1")
	}
}

func TestPingPongMessage(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := NewHub(nil, logger)
	client := &Client{hub: hub, userID: 7, send: make(chan []byte, 4)}
	hub.register(client)

	client.handleMessage([]byte(`{"type":"ping"}`))
	select {
	case msg := <-client.send:
		if string(msg) != `{"type":"pong"}` {
			t.Fatalf("expected pong envelope, got %s", string(msg))
		}
	default:
		t.Fatalf("expected pong message")
	}
}

func TestPokerWSMessagesRouting(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := NewHub(nil, logger)
	client := &Client{hub: hub, userID: 42, send: make(chan []byte, 8)}
	hub.register(client)

	client.handleMessage([]byte(`{"type":"join_poker_table","table_id":5}`))
	select {
	case msg := <-client.send:
		if !strings.Contains(string(msg), "poker handler unavailable") {
			t.Fatalf("expected unavailable error when poker handler unset, got %s", string(msg))
		}
	default:
		t.Fatalf("expected error response when poker handler unset")
	}

	poker := &fakePokerHandler{}
	hub.SetPokerHandler(poker)

	client.handleMessage([]byte(`{"type":"join_poker_table","table_id":5}`))
	client.handleMessage([]byte(`{"type":"poker_action","table_id":5,"payload":{"action":"raise","amount":"1.5"}}`))
	client.handleMessage([]byte(`{"type":"leave_poker_table","table_id":5}`))

	if poker.joinedTable != 5 || poker.joinedUser != 42 {
		t.Fatalf("join_poker_table not routed properly: table=%d user=%d", poker.joinedTable, poker.joinedUser)
	}
	if poker.actionTable != 5 || poker.actionUser != 42 || !strings.Contains(poker.actionBody, `"raise"`) {
		t.Fatalf("poker_action not routed properly: table=%d user=%d payload=%s", poker.actionTable, poker.actionUser, poker.actionBody)
	}
	if poker.leftTable != 5 || poker.leftUser != 42 {
		t.Fatalf("leave_poker_table not routed properly: table=%d user=%d", poker.leftTable, poker.leftUser)
	}

	client.handleMessage([]byte(`{"type":"poker_action","table_id":0,"payload":{"action":"fold"}}`))
	select {
	case msg := <-client.send:
		if !strings.Contains(string(msg), "table_id is required") {
			t.Fatalf("expected table_id validation error, got %s", string(msg))
		}
	default:
		t.Fatalf("expected validation error for missing table_id")
	}

	poker.err = errors.New("not your turn")
	client.handleMessage([]byte(`{"type":"poker_action","table_id":5,"payload":{"action":"fold"}}`))
	select {
	case msg := <-client.send:
		if !strings.Contains(string(msg), "not your turn") || !strings.Contains(string(msg), `"table_id":5`) {
			t.Fatalf("expected forwarded poker error, got %s", string(msg))
		}
	default:
		t.Fatalf("expected error message from poker handler")
	}
}

func TestSpectateMatchWSFlowAndBuraPrivacy(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	manager := engine.NewMatchManager(nil, nil, engine.Config{AppEnv: config.EnvDev, TurnTimeout: 30 * time.Second}, logger)
	manager.RegisterGame(bura.New)
	hub := NewHub(manager, logger)
	manager.SetBroadcaster(hub)

	p1 := &Client{hub: hub, userID: 10, send: make(chan []byte, 8)}
	p2 := &Client{hub: hub, userID: 20, send: make(chan []byte, 8)}
	spec := &Client{hub: hub, userID: 99, send: make(chan []byte, 8)}
	hub.register(p1)
	hub.register(p2)
	hub.register(spec)
	defer hub.Close()
	defer manager.Stop()

	spec.handleMessage([]byte(`{"type":"spectate_match","match_id":0}`))
	select {
	case msg := <-spec.send:
		if !strings.Contains(string(msg), "match_id is required") {
			t.Fatalf("expected match_id validation error, got %s", string(msg))
		}
	default:
		t.Fatalf("expected error for missing match_id")
	}

	spec.handleMessage([]byte(`{"type":"spectate_match","match_id":555}`))
	select {
	case msg := <-spec.send:
		if !strings.Contains(string(msg), "match not found") {
			t.Fatalf("expected match not found error, got %s", string(msg))
		}
	default:
		t.Fatalf("expected error for unknown match")
	}

	buraGame := bura.New()
	if err := buraGame.Init([]int64{10, 20}); err != nil {
		t.Fatalf("init bura: %v", err)
	}
	specView := buraGame.StateForPlayer(0).(bura.PlayerView)
	if len(specView.Hand) != 0 || specView.OwnPoints != 0 || specView.OpponentCardCount != 0 || specView.CanDeclareBura {
		t.Fatalf("expected bura spectator view to hide hands, got %+v", specView)
	}
	if specView.TrumpCard == "" || specView.DeckCount <= 0 {
		t.Fatalf("expected public trump and deck_count visible to spectator, got %+v", specView)
	}

	spec.handleMessage([]byte(`{"type":"unspectate_match","match_id":555}`))
}
