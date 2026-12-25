package ws

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"pvp-platform/backend/internal/games/engine"
)

const (
	writeWait      = 10 * time.Second
	pongWait       = 60 * time.Second
	pingPeriod     = 25 * time.Second
	maxMessageSize = 16 << 10
	sendBufferSize = 64
)

type PokerHandler interface {
	JoinTable(ctx context.Context, tableID int64, userID int64) error
	LeaveTable(ctx context.Context, tableID int64, userID int64) error
	ApplyAction(ctx context.Context, tableID int64, userID int64, payload json.RawMessage) error
}

type inboundMessage struct {
	Type    string          `json:"type"`
	MatchID int64           `json:"match_id"`
	TableID int64           `json:"table_id"`
	Payload json.RawMessage `json:"payload"`
}

type errorEnvelope struct {
	Type    string `json:"type"`
	MatchID int64  `json:"match_id,omitempty"`
	TableID int64  `json:"table_id,omitempty"`
	Error   string `json:"error"`
}

type pongEnvelope struct {
	Type string `json:"type"`
}

type onlineCountEnvelope struct {
	Type  string `json:"type"`
	Count int    `json:"count"`
}

type lobbyUpdatedEnvelope struct {
	Type     string `json:"type"`
	GameCode string `json:"game_code,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

type Client struct {
	hub        *Hub
	conn       *websocket.Conn
	userID     int64
	send       chan []byte
	spectating map[int64]struct{}
}

type Hub struct {
	manager *engine.MatchManager
	logger  *slog.Logger

	mu      sync.RWMutex
	poker   PokerHandler
	clients map[int64]map[*Client]struct{}
}

func NewHub(manager *engine.MatchManager, logger *slog.Logger) *Hub {
	return &Hub{
		manager: manager,
		logger:  logger,
		clients: make(map[int64]map[*Client]struct{}),
	}
}

func (h *Hub) SetPokerHandler(handler PokerHandler) {
	h.mu.Lock()
	h.poker = handler
	h.mu.Unlock()
}

func (h *Hub) getPokerHandler() PokerHandler {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.poker
}

func (h *Hub) OnlineCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

func (h *Hub) BroadcastAll(payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		h.logger.Error("ws_broadcast_marshal_failed", "error", err)
		return
	}

	h.mu.RLock()
	for userID, userClients := range h.clients {
		for client := range userClients {
			select {
			case client.send <- data:
			default:
				h.logger.Warn("ws_slow_client_disconnected", "user_id", userID)
				if client.conn != nil {
					_ = client.conn.Close()
				}
			}
		}
	}
	h.mu.RUnlock()
}

func (h *Hub) BroadcastOnlineCount() {
	h.BroadcastAll(onlineCountEnvelope{
		Type:  "online_count",
		Count: h.OnlineCount(),
	})
}

func (h *Hub) BroadcastLobbyUpdated(gameCode string, reason string) {
	h.BroadcastAll(lobbyUpdatedEnvelope{
		Type:     "lobby_updated",
		GameCode: gameCode,
		Reason:   reason,
	})
}

func (h *Hub) SendToUser(userID int64, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		h.logger.Error("ws_marshal_failed", "user_id", userID, "error", err)
		return
	}

	h.mu.RLock()
	userClients := h.clients[userID]
	for client := range userClients {
		select {
		case client.send <- data:
		default:
			h.logger.Warn("ws_slow_client_disconnected", "user_id", userID)
			if client.conn != nil {
				_ = client.conn.Close()
			}
		}
	}
	h.mu.RUnlock()
}

func (h *Hub) Close() {
	h.mu.Lock()
	for userID, userClients := range h.clients {
		for client := range userClients {
			close(client.send)
			if client.conn != nil {
				_ = client.conn.Close()
			}
		}
		delete(h.clients, userID)
	}
	h.mu.Unlock()
}

func (h *Hub) register(client *Client) bool {
	countChanged := false
	h.mu.Lock()
	if h.clients[client.userID] == nil {
		h.clients[client.userID] = make(map[*Client]struct{})
		countChanged = true
	}
	h.clients[client.userID][client] = struct{}{}
	h.mu.Unlock()

	if h.manager != nil {
		h.manager.HandleConnect(client.userID)
	}
	return countChanged
}

func (h *Hub) unregister(client *Client) (bool, bool) {
	removed := false
	countChanged := false
	var unspectateMatchIDs []int64
	h.mu.Lock()
	userClients := h.clients[client.userID]
	if userClients != nil {
		if _, exists := userClients[client]; exists {
			delete(userClients, client)
			close(client.send)
			removed = true
			for matchID := range client.spectating {
				if !hasOtherSpectatingClientLocked(userClients, matchID) {
					unspectateMatchIDs = append(unspectateMatchIDs, matchID)
				}
			}
			clear(client.spectating)
		}
		if len(userClients) == 0 {
			delete(h.clients, client.userID)
			countChanged = true
		}
	}
	h.mu.Unlock()

	if removed && h.manager != nil {
		for _, matchID := range unspectateMatchIDs {
			h.manager.UnspectateMatch(matchID, client.userID)
		}
		h.manager.HandleDisconnect(client.userID)
	}
	return removed, countChanged
}

func (h *Hub) addClientSpectating(client *Client, matchID int64) {
	h.mu.Lock()
	if client.spectating == nil {
		client.spectating = make(map[int64]struct{})
	}
	client.spectating[matchID] = struct{}{}
	h.mu.Unlock()
}

func (h *Hub) removeClientSpectating(client *Client, matchID int64) bool {
	shouldUnspectate := false
	h.mu.Lock()
	delete(client.spectating, matchID)
	userClients := h.clients[client.userID]
	if !hasOtherSpectatingClientLocked(userClients, matchID) {
		shouldUnspectate = true
	}
	h.mu.Unlock()
	return shouldUnspectate
}

func hasOtherSpectatingClientLocked(userClients map[*Client]struct{}, matchID int64) bool {
	for other := range userClients {
		if _, ok := other.spectating[matchID]; ok {
			return true
		}
	}
	return false
}

func (c *Client) sendJSON(payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}

	c.hub.mu.RLock()
	if c.hub.clients[c.userID] != nil {
		if _, exists := c.hub.clients[c.userID][c]; exists {
			select {
			case c.send <- data:
			default:
				_ = c.conn.Close()
			}
		}
	}
	c.hub.mu.RUnlock()
}

func (c *Client) readPump() {
	defer func() {
		_, countChanged := c.hub.unregister(c)
		if countChanged {
			c.hub.BroadcastOnlineCount()
		}
		if c.conn != nil {
			_ = c.conn.Close()
		}
	}()

	c.conn.SetReadLimit(maxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(pongWait))
	})

	for {
		_, raw, err := c.conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				c.hub.logger.Warn("ws_read_error", "user_id", c.userID, "error", err)
			}
			return
		}

		c.handleMessage(raw)
	}
}

func (c *Client) handleMessage(raw []byte) {
	var msg inboundMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		c.sendJSON(errorEnvelope{Type: "error", Error: "invalid message format"})
		return
	}

	switch msg.Type {
	case "ping":
		if c.conn != nil {
			_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
		}
		c.sendJSON(pongEnvelope{Type: "pong"})
	case "join_match":
		if msg.MatchID <= 0 {
			c.sendJSON(errorEnvelope{Type: "error", Error: "match_id is required"})
			return
		}
		if c.hub.manager == nil {
			c.sendJSON(errorEnvelope{Type: "error", MatchID: msg.MatchID, Error: "match manager unavailable"})
			return
		}
		if err := c.hub.manager.JoinMatch(msg.MatchID, c.userID); err != nil {
			c.sendJSON(errorEnvelope{Type: "error", MatchID: msg.MatchID, Error: err.Error()})
		}
	case "spectate_match":
		if msg.MatchID <= 0 {
			c.sendJSON(errorEnvelope{Type: "error", Error: "match_id is required"})
			return
		}
		if c.hub.manager == nil {
			c.sendJSON(errorEnvelope{Type: "error", MatchID: msg.MatchID, Error: "match manager unavailable"})
			return
		}
		if err := c.hub.manager.SpectateMatch(msg.MatchID, c.userID); err != nil {
			c.sendJSON(errorEnvelope{Type: "error", MatchID: msg.MatchID, Error: err.Error()})
			return
		}
		c.hub.addClientSpectating(c, msg.MatchID)
	case "unspectate_match":
		if msg.MatchID <= 0 {
			c.sendJSON(errorEnvelope{Type: "error", Error: "match_id is required"})
			return
		}
		if c.hub.manager == nil {
			c.sendJSON(errorEnvelope{Type: "error", MatchID: msg.MatchID, Error: "match manager unavailable"})
			return
		}
		if c.hub.removeClientSpectating(c, msg.MatchID) {
			c.hub.manager.UnspectateMatch(msg.MatchID, c.userID)
		}
	case "move":
		if msg.MatchID <= 0 {
			c.sendJSON(errorEnvelope{Type: "error", Error: "match_id is required"})
			return
		}
		if c.hub.manager == nil {
			c.sendJSON(errorEnvelope{Type: "error", MatchID: msg.MatchID, Error: "match manager unavailable"})
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := c.hub.manager.SubmitMove(ctx, msg.MatchID, c.userID, msg.Payload)
		cancel()
		if err != nil {
			c.sendJSON(errorEnvelope{Type: "error", MatchID: msg.MatchID, Error: err.Error()})
		}
	case "forfeit":
		if msg.MatchID <= 0 {
			c.sendJSON(errorEnvelope{Type: "error", Error: "match_id is required"})
			return
		}
		if c.hub.manager == nil {
			c.sendJSON(errorEnvelope{Type: "error", MatchID: msg.MatchID, Error: "match manager unavailable"})
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := c.hub.manager.ForfeitMatch(ctx, msg.MatchID, c.userID)
		cancel()
		if err != nil {
			c.sendJSON(errorEnvelope{Type: "error", MatchID: msg.MatchID, Error: err.Error()})
		}
	case "join_poker_table", "leave_poker_table", "poker_action":
		c.handlePokerMessage(msg)
	default:
		c.sendJSON(errorEnvelope{Type: "error", MatchID: msg.MatchID, TableID: msg.TableID, Error: "unknown message type"})
	}
}

func (c *Client) handlePokerMessage(msg inboundMessage) {
	if msg.TableID <= 0 {
		c.sendJSON(errorEnvelope{Type: "error", Error: "table_id is required"})
		return
	}
	poker := c.hub.getPokerHandler()
	if poker == nil {
		c.sendJSON(errorEnvelope{Type: "error", TableID: msg.TableID, Error: "poker handler unavailable"})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var err error
	switch msg.Type {
	case "join_poker_table":
		err = poker.JoinTable(ctx, msg.TableID, c.userID)
	case "leave_poker_table":
		err = poker.LeaveTable(ctx, msg.TableID, c.userID)
	case "poker_action":
		err = poker.ApplyAction(ctx, msg.TableID, c.userID, msg.Payload)
	}
	if err != nil {
		c.sendJSON(errorEnvelope{Type: "error", TableID: msg.TableID, Error: err.Error()})
	}
}

func (c *Client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()

	for {
		select {
		case message, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, nil)
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, message); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
