package tournament

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"pvp-platform/backend/internal/auth"
	"pvp-platform/backend/internal/wallet"
)

type Handler struct {
	service *Service
	logger  *slog.Logger
}

type listResponse struct {
	Items []Tournament `json:"items"`
}

type errorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`
}

func NewHandler(service *Service, logger *slog.Logger) *Handler {
	return &Handler{
		service: service,
		logger:  logger,
	}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux, requirePlayerAuth func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/tournaments", requirePlayerAuth(http.HandlerFunc(h.handleList)))
	mux.Handle("GET /api/v1/tournaments/{id}", requirePlayerAuth(http.HandlerFunc(h.handleGet)))
	mux.Handle("POST /api/v1/tournaments/{id}/join", requirePlayerAuth(http.HandlerFunc(h.handleJoin)))
}

func (h *Handler) handleList(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.ListTournaments(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		h.handleError(w, "list_tournaments_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Items: items})
}

func (h *Handler) handleGet(w http.ResponseWriter, r *http.Request) {
	id, err := parseTournamentID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid tournament id")
		return
	}

	item, err := h.service.GetTournament(r.Context(), id)
	if err != nil {
		h.handleError(w, "get_tournament_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *Handler) handleJoin(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	id, err := parseTournamentID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid tournament id")
		return
	}

	item, err := h.service.JoinTournament(r.Context(), id, user.ID)
	if err != nil {
		h.handleError(w, "join_tournament_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *Handler) handleError(w http.ResponseWriter, logEvent string, err error) {
	switch {
	case errors.Is(err, ErrInvalidStatusFilter):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrTournamentNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrInsufficientTickets):
		writeJSON(w, http.StatusForbidden, errorResponse{Error: err.Error(), Code: "INSUFFICIENT_FREEROLL_TICKETS"})
	case errors.Is(err, ErrTournamentNotOpen),
		errors.Is(err, ErrTournamentFull),
		errors.Is(err, ErrAlreadyJoined),
		errors.Is(err, wallet.ErrInsufficientBalance):
		writeError(w, http.StatusConflict, err.Error())
	default:
		h.logger.Error(logEvent, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

func parseTournamentID(raw string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid id")
	}
	return id, nil
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
