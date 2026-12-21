package marketing

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"pvp-platform/backend/internal/auth"
)

const (
	defaultHistoryLimit = 20
	maxHistoryLimit     = 100
)

type Handler struct {
	service *Service
	logger  *slog.Logger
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
	mux.Handle("GET /api/v1/referrals/stats", requirePlayerAuth(http.HandlerFunc(h.handleReferralStats)))
	mux.Handle("GET /api/v1/referrals/invites", requirePlayerAuth(http.HandlerFunc(h.handleReferralInvites)))
	mux.Handle("GET /api/v1/cashback/history", requirePlayerAuth(http.HandlerFunc(h.handleCashbackHistory)))
}

func (h *Handler) handleReferralStats(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	stats, err := h.service.GetReferralStats(r.Context(), user.ID)
	if err != nil {
		h.logger.Error("get_referral_stats_failed", "user_id", user.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, stats)
}

func (h *Handler) handleReferralInvites(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	limit, err := parseQueryInt(r.URL.Query().Get("limit"), defaultHistoryLimit, 1, maxHistoryLimit)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid limit")
		return
	}
	offset, err := parseQueryInt(r.URL.Query().Get("offset"), 0, 0, 1000000)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid offset")
		return
	}

	invites, err := h.service.ListReferralInvites(r.Context(), user.ID, limit, offset)
	if err != nil {
		h.logger.Error("get_referral_invites_failed", "user_id", user.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, invites)
}

func (h *Handler) handleCashbackHistory(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	limit, err := parseQueryInt(r.URL.Query().Get("limit"), defaultHistoryLimit, 1, maxHistoryLimit)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid limit")
		return
	}

	offset, err := parseQueryInt(r.URL.Query().Get("offset"), 0, 0, 1000000)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid offset")
		return
	}

	history, err := h.service.ListCashbackHistory(r.Context(), user.ID, limit, offset)
	if err != nil {
		h.logger.Error("get_cashback_history_failed", "user_id", user.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, history)
}

func parseQueryInt(raw string, fallback int, minValue int, maxValue int) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(trimmed)
	if err != nil || value < minValue || value > maxValue {
		return 0, errors.New("out of range")
	}
	return value, nil
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
