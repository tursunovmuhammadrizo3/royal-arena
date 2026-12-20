package ws

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/gorilla/websocket"

	"pvp-platform/backend/internal/auth"
)

type Handler struct {
	hub         *Hub
	authService *auth.Service
	upgrader    websocket.Upgrader
	logger      *slog.Logger
}

type httpErrorResponse struct {
	Error string `json:"error"`
}

func NewHandler(hub *Hub, authService *auth.Service, allowedOrigins []string, logger *slog.Logger) *Handler {
	allowAll := slices.Contains(allowedOrigins, "*")
	return &Handler{
		hub:         hub,
		authService: authService,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 1024,
			CheckOrigin: func(r *http.Request) bool {
				return isOriginAllowed(r.Header.Get("Origin"), allowedOrigins, allowAll)
			},
		},
		logger: logger,
	}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /ws", h.handleWS)
}

func (h *Handler) handleWS(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if token == "" {
		writeHTTPError(w, http.StatusUnauthorized, "missing token")
		return
	}

	user, err := h.authService.VerifyPlayerToken(r.Context(), token)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrNotConfigured):
			writeHTTPError(w, http.StatusServiceUnavailable, "authentication not configured")
		case errors.Is(err, auth.ErrUserBlocked):
			writeHTTPError(w, http.StatusForbidden, "account is blocked")
		default:
			writeHTTPError(w, http.StatusUnauthorized, "invalid or expired token")
		}
		return
	}

	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		h.logger.Warn("ws_upgrade_failed", "user_id", user.ID, "error", err)
		return
	}

	client := &Client{
		hub:    h.hub,
		conn:   conn,
		userID: user.ID,
		send:   make(chan []byte, sendBufferSize),
	}

	countChanged := h.hub.register(client)
	if countChanged {
		h.hub.BroadcastOnlineCount()
	} else {
		client.sendJSON(onlineCountEnvelope{
			Type:  "online_count",
			Count: h.hub.OnlineCount(),
		})
	}
	go client.writePump()
	client.readPump()
}

func isOriginAllowed(rawOrigin string, allowedOrigins []string, allowAll bool) bool {
	origin := strings.TrimSpace(rawOrigin)
	if origin == "" || allowAll {
		return true
	}
	return slices.Contains(allowedOrigins, origin)
}

func writeHTTPError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(httpErrorResponse{Error: message})
}
