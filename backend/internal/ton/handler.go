package ton

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/auth"
	"pvp-platform/backend/internal/config"
)

const maxTonBodyBytes int64 = 16 << 10

type Handler struct {
	service *Service
	logger  *slog.Logger
}

type devDepositRequest struct {
	Amount string `json:"amount"`
}

type devDepositResponse struct {
	TransferID int64  `json:"transfer_id"`
	Amount     string `json:"amount"`
	Status     string `json:"status"`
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
	mux.Handle("GET /api/v1/wallet/deposit-info", requirePlayerAuth(http.HandlerFunc(h.handleDepositInfo)))
	if h.service.cfg.AppEnv == config.EnvDev {
		mux.Handle("POST /api/v1/wallet/dev-deposit", requirePlayerAuth(http.HandlerFunc(h.handleDevDeposit)))
	}
}

func (h *Handler) handleDepositInfo(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	info, err := h.service.GetDepositInfo(r.Context(), user.ID)
	if err != nil {
		h.logger.Error("get_deposit_info_failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, info)
}

func (h *Handler) handleDevDeposit(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req devDepositRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	amount, err := decimal.NewFromString(strings.TrimSpace(req.Amount))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid amount")
		return
	}

	transferID, err := h.service.DevDeposit(r.Context(), user.ID, amount)
	if err != nil {
		switch {
		case errors.Is(err, ErrDevEndpointDisabled):
			writeError(w, http.StatusNotFound, "not found")
		case errors.Is(err, ErrInvalidAmount):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			h.logger.Error("dev_deposit_failed", "error", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
		}
		return
	}

	writeJSON(w, http.StatusCreated, devDepositResponse{
		TransferID: transferID,
		Amount:     amount.StringFixed(moneyScale),
		Status:     statusConfirmed,
	})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxTonBodyBytes)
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
