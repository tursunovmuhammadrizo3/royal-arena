package poker

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/auth"
	"pvp-platform/backend/internal/wallet"
)

const maxPokerBodyBytes int64 = 16 << 10

type Handler struct {
	manager *Manager
	logger  *slog.Logger
}

type listTablesResponse struct {
	Items []TableSummary `json:"items"`
}

type sitRequest struct {
	SeatIndex int              `json:"seat_index"`
	BuyIn     *decimal.Decimal `json:"buy_in"`
	AutoTopUp bool             `json:"auto_top_up"`
}

type rebuyRequest struct {
	Amount *decimal.Decimal `json:"amount"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func NewHandler(manager *Manager, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{
		manager: manager,
		logger:  logger,
	}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux, requirePlayerAuth func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/poker/tables", requirePlayerAuth(http.HandlerFunc(h.handleListTables)))
	mux.Handle("POST /api/v1/poker/tables/{id}/sit", requirePlayerAuth(http.HandlerFunc(h.handleSit)))
	mux.Handle("POST /api/v1/poker/tables/{id}/stand", requirePlayerAuth(http.HandlerFunc(h.handleStand)))
	mux.Handle("POST /api/v1/poker/tables/{id}/rebuy", requirePlayerAuth(http.HandlerFunc(h.handleRebuy)))
}

func (h *Handler) handleListTables(w http.ResponseWriter, r *http.Request) {
	maxSeats := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("max_seats")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || (parsed != 5 && parsed != 9) {
			writeError(w, http.StatusBadRequest, ErrInvalidMaxSeats.Error())
			return
		}
		maxSeats = parsed
	}

	items, err := h.manager.ListTables(r.Context(), maxSeats)
	if err != nil {
		h.handleError(w, "list_poker_tables_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, listTablesResponse{Items: items})
}

func (h *Handler) handleSit(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	tableID, err := parseTableID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid table id")
		return
	}

	var req sitRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.BuyIn == nil {
		writeError(w, http.StatusBadRequest, "buy_in is required")
		return
	}

	view, err := h.manager.SitWithIP(r.Context(), tableID, user.ID, req.SeatIndex, *req.BuyIn, req.AutoTopUp, h.manager.ResolveClientIP(r))
	if err != nil {
		h.handleError(w, "poker_sit_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleStand(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	tableID, err := parseTableID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid table id")
		return
	}

	result, err := h.manager.Stand(r.Context(), tableID, user.ID)
	if err != nil {
		h.handleError(w, "poker_stand_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleRebuy(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	tableID, err := parseTableID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid table id")
		return
	}

	var req rebuyRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Amount == nil {
		writeError(w, http.StatusBadRequest, "amount is required")
		return
	}

	view, err := h.manager.Rebuy(r.Context(), tableID, user.ID, *req.Amount)
	if err != nil {
		h.handleError(w, "poker_rebuy_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleError(w http.ResponseWriter, logEvent string, err error) {
	switch {
	case errors.Is(err, ErrTableNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrInvalidSeat),
		errors.Is(err, ErrInvalidBuyIn),
		errors.Is(err, ErrMinStake),
		errors.Is(err, ErrInvalidRebuy),
		errors.Is(err, ErrInvalidMaxSeats),
		errors.Is(err, ErrInvalidAction):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrTableInactive),
		errors.Is(err, ErrSeatOccupied),
		errors.Is(err, ErrAlreadySeated),
		errors.Is(err, ErrNotSeated),
		errors.Is(err, ErrTableBusy),
		errors.Is(err, ErrSameIP),
		errors.Is(err, wallet.ErrInsufficientBalance):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrForbidden), errors.Is(err, ErrBotSimulationDisabled):
		writeError(w, http.StatusForbidden, err.Error())
	default:
		h.logger.Error(logEvent, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

func parseTableID(raw string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid table id")
	}
	return id, nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxPokerBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	return decoder.Decode(dst)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
