package retention

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"pvp-platform/backend/internal/auth"
)

type Handler struct {
	service *Service
	logger  *slog.Logger
}

type tickerResponse struct {
	Items []TickerItem `json:"items"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func NewHandler(service *Service, logger *slog.Logger) *Handler {
	return &Handler{
		service: service,
		logger:  logger,
	}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux, requirePlayerAuth func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/activity/ticker", requirePlayerAuth(http.HandlerFunc(h.handleTicker)))
	mux.Handle("GET /api/v1/leaderboard", requirePlayerAuth(http.HandlerFunc(h.handleLeaderboard)))
	mux.Handle("GET /api/v1/quests", requirePlayerAuth(http.HandlerFunc(h.handleListQuests)))
	mux.Handle("POST /api/v1/quests/{id}/claim", requirePlayerAuth(http.HandlerFunc(h.handleClaimQuest)))
}

func (h *Handler) handleTicker(w http.ResponseWriter, r *http.Request) {
	limit := defaultTickerLimit
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > maxTickerLimit {
			writeError(w, http.StatusBadRequest, "invalid limit")
			return
		}
		limit = parsed
	}

	items, err := h.service.GetActivityTicker(r.Context(), limit)
	if err != nil {
		h.logger.Error("get_activity_ticker_failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, tickerResponse{Items: items})
}

func (h *Handler) handleLeaderboard(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	resp, err := h.service.GetLeaderboard(r.Context(), user.ID, r.URL.Query().Get("period"))
	if err != nil {
		if errors.Is(err, ErrInvalidPeriod) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		h.logger.Error("get_leaderboard_failed", "user_id", user.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleListQuests(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	resp, err := h.service.ListQuests(r.Context(), user.ID)
	if err != nil {
		h.logger.Error("list_quests_failed", "user_id", user.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleClaimQuest(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	questID, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil || questID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid quest id")
		return
	}

	item, err := h.service.ClaimQuest(r.Context(), user.ID, questID)
	if err != nil {
		switch {
		case errors.Is(err, ErrQuestNotFound):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, ErrQuestAlreadyClaimed), errors.Is(err, ErrQuestNotCompleted):
			writeError(w, http.StatusConflict, err.Error())
		default:
			h.logger.Error("claim_quest_failed", "user_id", user.ID, "quest_id", questID, "error", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
		}
		return
	}

	writeJSON(w, http.StatusOK, item)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
