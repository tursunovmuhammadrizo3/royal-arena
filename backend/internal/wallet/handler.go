package wallet

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/auth"
)

const (
	maxWalletBodyBytes int64 = 16 << 10
	defaultTxLimit           = 20
	maxTxLimit               = 100
)

type Handler struct {
	service *Service
	logger  *slog.Logger
}

type withdrawRequest struct {
	Amount             string `json:"amount"`
	DestinationAddress string `json:"destination_address"`
}

type transactionsResponse struct {
	Items  []Transaction `json:"items"`
	Limit  int           `json:"limit"`
	Offset int           `json:"offset"`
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
	mux.Handle("GET /api/v1/wallet", requirePlayerAuth(http.HandlerFunc(h.handleGetWallet)))
	mux.Handle("GET /api/v1/wallet/transactions", requirePlayerAuth(http.HandlerFunc(h.handleListTransactions)))
	mux.Handle("POST /api/v1/wallet/withdraw", requirePlayerAuth(http.HandlerFunc(h.handleRequestWithdraw)))
}

func (h *Handler) handleGetWallet(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	summary, err := h.service.GetWallet(r.Context(), user.ID)
	if err != nil {
		h.handleWalletError(w, "get_wallet_failed", err)
		return
	}

	writeJSON(w, http.StatusOK, summary)
}

func (h *Handler) handleListTransactions(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	limit, err := parseQueryInt(r.URL.Query().Get("limit"), defaultTxLimit, 1, maxTxLimit)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid limit")
		return
	}

	offset, err := parseQueryInt(r.URL.Query().Get("offset"), 0, 0, 1000000)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid offset")
		return
	}

	txType := strings.TrimSpace(r.URL.Query().Get("type"))
	if len(txType) > 32 {
		writeError(w, http.StatusBadRequest, "invalid type")
		return
	}

	items, err := h.service.ListTransactions(r.Context(), user.ID, txType, limit, offset)
	if err != nil {
		h.handleWalletError(w, "list_transactions_failed", err)
		return
	}

	writeJSON(w, http.StatusOK, transactionsResponse{
		Items:  items,
		Limit:  limit,
		Offset: offset,
	})
}

func (h *Handler) handleRequestWithdraw(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req withdrawRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	amount, err := decimal.NewFromString(strings.TrimSpace(req.Amount))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid amount")
		return
	}

	transfer, err := h.service.RequestWithdraw(r.Context(), user.ID, amount, req.DestinationAddress)
	if err != nil {
		h.handleWalletError(w, "request_withdraw_failed", err)
		return
	}

	writeJSON(w, http.StatusCreated, transfer)
}

func (h *Handler) handleWalletError(w http.ResponseWriter, logEvent string, err error) {
	switch {
	case errors.Is(err, ErrInvalidAmount),
		errors.Is(err, ErrInvalidDestinationAddress),
		errors.Is(err, ErrInvalidTxType),
		errors.Is(err, ErrInvalidIdempotencyKey),
		errors.Is(err, ErrBelowMinWithdraw):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrWagerNotCompleted),
		errors.Is(err, ErrInsufficientBalance),
		errors.Is(err, ErrInsufficientLockedBalance),
		errors.Is(err, ErrTransferNotPending),
		errors.Is(err, ErrDuplicateTxHash):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrWalletNotFound), errors.Is(err, ErrTransferNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		h.logger.Error(logEvent, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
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

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxWalletBodyBytes)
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
