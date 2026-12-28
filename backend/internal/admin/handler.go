package admin

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"pvp-platform/backend/internal/auth"
	"pvp-platform/backend/internal/tournament"
	"pvp-platform/backend/internal/wallet"
)

const (
	maxAdminBodyBytes int64 = 32 << 10
	defaultPageLimit        = 20
	maxPageLimit            = 100
)

type Handler struct {
	service *Service
	logger  *slog.Logger
}

type blockUserRequest struct {
	IsBlocked *bool `json:"is_blocked"`
}

type blockUserResponse struct {
	ID        int64 `json:"id"`
	IsBlocked bool  `json:"is_blocked"`
}

type testFlagRequest struct {
	IsTest *bool `json:"is_test"`
}

type testFlagResponse struct {
	ID     int64 `json:"id"`
	IsTest bool  `json:"is_test"`
}

type approveWithdrawalRequest struct {
	TxHash string `json:"tx_hash"`
}

type rejectWithdrawalRequest struct {
	Reason string `json:"reason"`
}

type withdrawalActionResponse struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
	TxHash string `json:"tx_hash,omitempty"`
	Reason string `json:"reason,omitempty"`
}

type itemsResponse[T any] struct {
	Items []T `json:"items"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func NewHandler(service *Service, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{
		service: service,
		logger:  logger,
	}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux, requireAdminAuth func(http.Handler) http.Handler) {
	mux.Handle("GET /api/admin/dashboard", requireAdminAuth(http.HandlerFunc(h.handleDashboard)))
	mux.Handle("GET /api/admin/poker-tables", requireAdminAuth(http.HandlerFunc(h.handleListPokerTables)))
	mux.Handle("POST /api/admin/poker-tables", requireAdminAuth(http.HandlerFunc(h.handleCreatePokerTable)))
	mux.Handle("PATCH /api/admin/poker-tables/{id}", requireAdminAuth(http.HandlerFunc(h.handleUpdatePokerTable)))
	mux.Handle("GET /api/admin/settings", requireAdminAuth(http.HandlerFunc(h.handleGetSettings)))
	mux.Handle("PATCH /api/admin/settings", requireAdminAuth(http.HandlerFunc(h.handleUpdateSettings)))
	mux.Handle("GET /api/admin/games", requireAdminAuth(http.HandlerFunc(h.handleListGames)))
	mux.Handle("PATCH /api/admin/games/{id}", requireAdminAuth(http.HandlerFunc(h.handleUpdateGame)))
	mux.Handle("POST /api/admin/tournaments", requireAdminAuth(http.HandlerFunc(h.handleCreateTournament)))
	mux.Handle("GET /api/admin/tournaments", requireAdminAuth(http.HandlerFunc(h.handleListTournaments)))
	mux.Handle("POST /api/admin/tournaments/{id}/cancel", requireAdminAuth(http.HandlerFunc(h.handleCancelTournament)))
	mux.Handle("GET /api/admin/users", requireAdminAuth(http.HandlerFunc(h.handleListUsers)))
	mux.Handle("PATCH /api/admin/users/{id}/block", requireAdminAuth(http.HandlerFunc(h.handleBlockUser)))
	mux.Handle("PATCH /api/admin/users/{id}/test-flag", requireAdminAuth(http.HandlerFunc(h.handleSetUserTestFlag)))
	mux.Handle("POST /api/admin/users/{id}/balance", requireAdminAuth(http.HandlerFunc(h.handleAdjustUserBalance)))
	mux.Handle("POST /api/admin/system/reset-data", requireAdminAuth(http.HandlerFunc(h.handleResetSystemData)))
	mux.Handle("GET /api/admin/withdrawals", requireAdminAuth(http.HandlerFunc(h.handleListWithdrawals)))
	mux.Handle("POST /api/admin/withdrawals/{id}/approve", requireAdminAuth(http.HandlerFunc(h.handleApproveWithdrawal)))
	mux.Handle("POST /api/admin/withdrawals/{id}/reject", requireAdminAuth(http.HandlerFunc(h.handleRejectWithdrawal)))
	mux.Handle("GET /api/admin/bots/stats", requireAdminAuth(http.HandlerFunc(h.handleGetBotStats)))
	mux.Handle("GET /api/admin/bots/list", requireAdminAuth(http.HandlerFunc(h.handleListBots)))
	mux.Handle("POST /api/admin/bots/sync", requireAdminAuth(http.HandlerFunc(h.handleSyncBots)))
	mux.Handle("POST /api/admin/bots/recover", requireAdminAuth(http.HandlerFunc(h.handleRecoverBots)))
	mux.Handle("PATCH /api/admin/bots/config", requireAdminAuth(http.HandlerFunc(h.handleUpdateBotConfig)))
	mux.Handle("POST /api/admin/bots/unblock-shark/{user_id}", requireAdminAuth(http.HandlerFunc(h.handleUnblockShark)))
}

func (h *Handler) handleDashboard(w http.ResponseWriter, r *http.Request) {
	stats, err := h.service.GetDashboard(r.Context())
	if err != nil {
		h.handleError(w, "admin_dashboard_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (h *Handler) handleListPokerTables(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.ListPokerTables(r.Context())
	if err != nil {
		h.handleError(w, "admin_list_poker_tables_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, itemsResponse[AdminPokerTable]{Items: items})
}

func (h *Handler) handleCreatePokerTable(w http.ResponseWriter, r *http.Request) {
	var req CreatePokerTableInput
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	created, err := h.service.CreatePokerTable(r.Context(), req)
	if err != nil {
		h.handleError(w, "admin_create_poker_table_failed", err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *Handler) handleUpdatePokerTable(w http.ResponseWriter, r *http.Request) {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid poker table id")
		return
	}

	var req UpdatePokerTableInput
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	updated, err := h.service.UpdatePokerTable(r.Context(), id, req)
	if err != nil {
		h.handleError(w, "admin_update_poker_table_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *Handler) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := h.service.GetSettings(r.Context())
	if err != nil {
		h.handleError(w, "admin_get_settings_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (h *Handler) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	updates, err := decodeSettingUpdates(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	settings, err := h.service.UpdateSettings(r.Context(), updates)
	if err != nil {
		h.handleError(w, "admin_update_settings_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (h *Handler) handleListGames(w http.ResponseWriter, r *http.Request) {
	games, err := h.service.ListGames(r.Context())
	if err != nil {
		h.handleError(w, "admin_list_games_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, itemsResponse[GameConfig]{Items: games})
}

func (h *Handler) handleUpdateGame(w http.ResponseWriter, r *http.Request) {
	rawID, err := parsePositiveID(r.PathValue("id"))
	if err != nil || rawID > 32767 {
		writeError(w, http.StatusBadRequest, "invalid game id")
		return
	}

	var req UpdateGameInput
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	updated, err := h.service.UpdateGame(r.Context(), int16(rawID), req)
	if err != nil {
		h.handleError(w, "admin_update_game_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *Handler) handleCreateTournament(w http.ResponseWriter, r *http.Request) {
	var req CreateTournamentInput
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	created, err := h.service.CreateTournament(r.Context(), req)
	if err != nil {
		h.handleError(w, "admin_create_tournament_failed", err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *Handler) handleListTournaments(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.ListTournaments(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		h.handleError(w, "admin_list_tournaments_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, itemsResponse[tournament.Tournament]{Items: items})
}

func (h *Handler) handleCancelTournament(w http.ResponseWriter, r *http.Request) {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid tournament id")
		return
	}

	item, err := h.service.CancelTournament(r.Context(), id)
	if err != nil {
		h.handleError(w, "admin_cancel_tournament_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *Handler) handleListUsers(w http.ResponseWriter, r *http.Request) {
	limit, err := parseQueryInt(r.URL.Query().Get("limit"), defaultPageLimit, 1, maxPageLimit)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid limit")
		return
	}
	offset, err := parseQueryInt(r.URL.Query().Get("offset"), 0, 0, 1000000)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid offset")
		return
	}

	search := strings.TrimSpace(r.URL.Query().Get("search"))
	if search == "" {
		search = strings.TrimSpace(r.URL.Query().Get("q"))
	}
	userType := strings.TrimSpace(r.URL.Query().Get("user_type"))

	page, err := h.service.ListUsers(r.Context(), search, userType, limit, offset)
	if err != nil {
		h.handleError(w, "admin_list_users_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handler) handleBlockUser(w http.ResponseWriter, r *http.Request) {
	adminUser, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	targetID, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}

	var req blockUserRequest
	if err := decodeJSON(w, r, &req); err != nil || req.IsBlocked == nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if err := h.service.SetUserBlocked(r.Context(), adminUser.ID, targetID, *req.IsBlocked); err != nil {
		h.handleError(w, "admin_block_user_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, blockUserResponse{ID: targetID, IsBlocked: *req.IsBlocked})
}

func (h *Handler) handleSetUserTestFlag(w http.ResponseWriter, r *http.Request) {
	targetID, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}

	var req testFlagRequest
	if err := decodeJSON(w, r, &req); err != nil || req.IsTest == nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if err := h.service.SetUserTestFlag(r.Context(), targetID, *req.IsTest); err != nil {
		h.handleError(w, "admin_set_user_test_flag_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, testFlagResponse{ID: targetID, IsTest: *req.IsTest})
}

func (h *Handler) handleResetSystemData(w http.ResponseWriter, r *http.Request) {
	var req ResetSystemDataInput
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	res, err := h.service.ResetSystemData(r.Context(), req)
	if err != nil {
		h.handleError(w, "admin_reset_system_data_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleAdjustUserBalance(w http.ResponseWriter, r *http.Request) {
	targetID, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}

	var req AdjustUserBalanceInput
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	res, err := h.service.AdjustUserBalance(r.Context(), targetID, req)
	if err != nil {
		h.handleError(w, "admin_adjust_user_balance_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleListWithdrawals(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.ListWithdrawals(r.Context(), r.URL.Query().Get("status"))
	if err != nil {
		h.handleError(w, "admin_list_withdrawals_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, itemsResponse[WithdrawalRow]{Items: items})
}

func (h *Handler) handleApproveWithdrawal(w http.ResponseWriter, r *http.Request) {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid withdrawal id")
		return
	}

	var req approveWithdrawalRequest
	if err := decodeOptionalJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	res, err := h.service.ApproveWithdrawal(r.Context(), id)
	if err != nil {
		h.handleError(w, "admin_approve_withdrawal_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleRejectWithdrawal(w http.ResponseWriter, r *http.Request) {
	id, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid withdrawal id")
		return
	}

	var req rejectWithdrawalRequest
	if err := decodeOptionalJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	reason := strings.TrimSpace(req.Reason)
	if err := h.service.RejectWithdrawal(r.Context(), id, reason); err != nil {
		h.handleError(w, "admin_reject_withdrawal_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, withdrawalActionResponse{
		ID:     id,
		Status: "rejected",
		Reason: reason,
	})
}

func (h *Handler) handleGetBotStats(w http.ResponseWriter, r *http.Request) {
	if h.service == nil {
		writeJSON(w, http.StatusOK, BotStatsResponse{
			Config:            defaultBotConfigPayload(),
			RecentLedger:      make([]BotLedgerRow, 0),
			SharkBlockedUsers: make([]SharkBlockedUser, 0),
		})
		return
	}
	stats, err := h.service.GetBotStats(r.Context())
	if err != nil {
		h.handleError(w, "admin_get_bot_stats_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (h *Handler) handleListBots(w http.ResponseWriter, r *http.Request) {
	limit, err := parseQueryInt(r.URL.Query().Get("limit"), defaultPageLimit, 1, maxPageLimit)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid limit")
		return
	}
	offset, err := parseQueryInt(r.URL.Query().Get("offset"), 0, 0, 1000000)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid offset")
		return
	}
	search := strings.TrimSpace(r.URL.Query().Get("search"))
	if search == "" {
		search = strings.TrimSpace(r.URL.Query().Get("q"))
	}
	if h.service == nil {
		writeJSON(w, http.StatusOK, BotListPage{Items: make([]BotListRow, 0), Limit: limit, Offset: offset})
		return
	}
	page, err := h.service.ListBots(r.Context(), search, limit, offset)
	if err != nil {
		h.handleError(w, "admin_list_bots_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handler) handleSyncBots(w http.ResponseWriter, r *http.Request) {
	if h.service == nil {
		writeJSON(w, http.StatusOK, BotSyncResponse{Synced: 0})
		return
	}
	res, err := h.service.SyncBots(r.Context())
	if err != nil {
		h.handleError(w, "admin_sync_bots_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleRecoverBots(w http.ResponseWriter, r *http.Request) {
	if h.service == nil {
		writeJSON(w, http.StatusOK, BotRecoveryResult{})
		return
	}
	res, err := h.service.RecoverBots(r.Context())
	if err != nil {
		h.handleError(w, "admin_recover_bots_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) handleUpdateBotConfig(w http.ResponseWriter, r *http.Request) {
	var req BotConfigUpdateInput
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	cfg, err := h.service.UpdateBotConfig(r.Context(), req)
	if err != nil {
		h.handleError(w, "admin_update_bot_config_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (h *Handler) handleUnblockShark(w http.ResponseWriter, r *http.Request) {
	userID, err := parsePositiveID(r.PathValue("user_id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	if err := h.service.UnblockSharkUser(r.Context(), userID); err != nil {
		h.handleError(w, "admin_unblock_shark_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, unblockSharkResponse{UserID: userID, Unblocked: true})
}

func (h *Handler) handleError(w http.ResponseWriter, logEvent string, err error) {
	switch {
	case errors.Is(err, ErrInvalidSetting),
		errors.Is(err, ErrInvalidGameUpdate),
		errors.Is(err, ErrMinStake),
		errors.Is(err, ErrInvalidTournament),
		errors.Is(err, ErrInvalidPokerTable),
		errors.Is(err, ErrInvalidStatusFilter),
		errors.Is(err, ErrInvalidRejectReason),
		errors.Is(err, ErrInvalidUserType),
		errors.Is(err, ErrInvalidResetConfirmation),
		errors.Is(err, tournament.ErrInvalidStatusFilter),
		errors.Is(err, wallet.ErrInvalidTxHash),
		errors.Is(err, wallet.ErrInvalidAmount),
		errors.Is(err, wallet.ErrInvalidBalanceOperation):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrGameNotFound),
		errors.Is(err, ErrGameInactive),
		errors.Is(err, ErrPokerTableNotFound),
		errors.Is(err, ErrUserNotFound),
		errors.Is(err, tournament.ErrTournamentNotFound),
		errors.Is(err, wallet.ErrTransferNotFound),
		errors.Is(err, wallet.ErrWalletNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrPokerTableNameExists),
		errors.Is(err, ErrPokerTableResizeConflict),
		errors.Is(err, ErrCannotBlockSelf),
		errors.Is(err, ErrInsufficientHotWallet),
		errors.Is(err, tournament.ErrTournamentNotCanceled),
		errors.Is(err, wallet.ErrTransferNotPending),
		errors.Is(err, wallet.ErrDuplicateTxHash),
		errors.Is(err, wallet.ErrInsufficientBalance),
		errors.Is(err, wallet.ErrInsufficientLockedBalance):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrHotWalletUnavailable):
		h.logger.Error(logEvent, "error", err)
		writeError(w, http.StatusBadGateway, ErrHotWalletUnavailable.Error())
	case errors.Is(err, ErrWithdrawalBroadcast):
		h.logger.Error(logEvent, "error", err)
		writeError(w, http.StatusBadGateway, ErrWithdrawalBroadcast.Error())
	default:
		h.logger.Error(logEvent, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

func parsePositiveID(raw string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid id")
	}
	return id, nil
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
	r.Body = http.MaxBytesReader(w, r.Body, maxAdminBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("unexpected trailing data")
	}
	return nil
}

func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAdminBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("unexpected trailing data")
	}
	return nil
}

func decodeSettingUpdates(w http.ResponseWriter, r *http.Request) (map[string]string, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAdminBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.UseNumber()
	var raw map[string]any
	if err := decoder.Decode(&raw); err != nil {
		return nil, err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return nil, errors.New("unexpected trailing data")
	}
	if raw == nil {
		return nil, errors.New("empty settings payload")
	}
	out := make(map[string]string, len(raw))
	for key, val := range raw {
		switch typed := val.(type) {
		case string:
			out[key] = typed
		case json.Number:
			out[key] = typed.String()
		default:
			return nil, errors.New("invalid setting value type")
		}
	}
	return out, nil
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
