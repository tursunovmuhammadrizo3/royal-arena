package engine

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

const (
	maxEngineBodyBytes  int64 = 16 << 10
	defaultHistoryLimit       = 20
	maxHistoryLimit           = 100
)

type Handler struct {
	manager *MatchManager
	logger  *slog.Logger
}

type createTableRequest struct {
	GameCode       string `json:"game_code"`
	StakeAmount    string `json:"stake_amount"`
	TimeControlSec int    `json:"time_control_sec"`
	IsFreeGame     bool   `json:"is_free_game"`
}

type liveMatchesResponse struct {
	Items []LiveMatchItem `json:"items"`
}

type gameHistoryResponse struct {
	Items []GameHistoryItem `json:"items"`
	Scope string            `json:"scope"`
	Limit int               `json:"limit"`
}

type tablesResponse struct {
	Items []TableSummary `json:"items"`
}

type activeMatchesResponse struct {
	Items []ActiveMatchSummary `json:"items"`
}

type matchHistoryResponse struct {
	Items  []MatchHistoryItem `json:"items"`
	Limit  int                `json:"limit"`
	Offset int                `json:"offset"`
}

type errorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`
}

func NewHandler(manager *MatchManager, logger *slog.Logger) *Handler {
	return &Handler{
		manager: manager,
		logger:  logger,
	}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux, requirePlayerAuth func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/games/tables", requirePlayerAuth(http.HandlerFunc(h.handleListTables)))
	mux.Handle("POST /api/v1/games/tables", requirePlayerAuth(http.HandlerFunc(h.handleCreateTable)))
	mux.Handle("POST /api/v1/matches", requirePlayerAuth(http.HandlerFunc(h.handleCreateTable)))
	mux.Handle("POST /api/v1/games/tables/{id}/join", requirePlayerAuth(http.HandlerFunc(h.handleJoinTable)))
	mux.Handle("DELETE /api/v1/games/tables/{id}", requirePlayerAuth(http.HandlerFunc(h.handleCancelTable)))
	mux.Handle("GET /api/v1/games/{code}/live", requirePlayerAuth(http.HandlerFunc(h.handleListLiveByGame)))
	mux.Handle("GET /api/v1/games/{code}/history", requirePlayerAuth(http.HandlerFunc(h.handleListHistoryByGame)))
	mux.Handle("POST /api/v1/matches/quick-match", requirePlayerAuth(http.HandlerFunc(h.handleQuickMatch)))
	mux.Handle("POST /api/v1/matches/private", requirePlayerAuth(http.HandlerFunc(h.handleCreatePrivate)))
	mux.Handle("POST /api/v1/matches/{part1}/{part2}", requirePlayerAuth(http.HandlerFunc(h.handleMatchSubroute)))
	mux.Handle("GET /api/v1/matches/active", requirePlayerAuth(http.HandlerFunc(h.handleListActive)))
	mux.Handle("GET /api/v1/matches/history", requirePlayerAuth(http.HandlerFunc(h.handleListHistory)))
}

func (h *Handler) handleListTables(w http.ResponseWriter, r *http.Request) {
	tables, err := h.manager.ListOpenTables(r.Context(), r.URL.Query().Get("game_code"))
	if err != nil {
		h.handleError(w, "list_tables_failed", err)
		return
	}

	writeJSON(w, http.StatusOK, tablesResponse{Items: tables})
}

func (h *Handler) handleCreateTable(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req createTableRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	stake, err := parseRequestStake(req.StakeAmount, req.IsFreeGame)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid stake_amount")
		return
	}

	table, err := h.manager.CreateTableWithMode(r.Context(), user.ID, req.GameCode, stake, req.TimeControlSec, req.IsFreeGame, h.manager.ResolveClientIP(r))
	if err != nil {
		h.handleError(w, "create_table_failed", err)
		return
	}

	writeJSON(w, http.StatusCreated, table)
}

func (h *Handler) handleJoinTable(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	matchID, err := parseMatchID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid table id")
		return
	}

	info, err := h.manager.JoinTable(r.Context(), matchID, user.ID, h.manager.ResolveClientIP(r))
	if err != nil {
		h.handleError(w, "join_table_failed", err)
		return
	}

	writeJSON(w, http.StatusOK, info)
}

func (h *Handler) handleCancelTable(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	matchID, err := parseMatchID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid table id")
		return
	}

	if err := h.manager.CancelTable(r.Context(), matchID, user.ID); err != nil {
		h.handleError(w, "cancel_table_failed", err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleQuickMatch(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req createTableRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	stake, err := parseRequestStake(req.StakeAmount, req.IsFreeGame)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid stake_amount")
		return
	}

	res, err := h.manager.QuickMatchWithMode(r.Context(), user.ID, req.GameCode, stake, req.TimeControlSec, req.IsFreeGame, h.manager.ResolveClientIP(r))
	if err != nil {
		h.handleError(w, "quick_match_failed", err)
		return
	}

	status := http.StatusCreated
	if res.Matched {
		status = http.StatusOK
	}
	writeJSON(w, status, res)
}

func (h *Handler) handleCreatePrivate(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req createTableRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	stake, err := parseRequestStake(req.StakeAmount, req.IsFreeGame)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid stake_amount")
		return
	}

	table, err := h.manager.CreatePrivateTableWithMode(r.Context(), user.ID, req.GameCode, stake, req.TimeControlSec, req.IsFreeGame, h.manager.ResolveClientIP(r))
	if err != nil {
		h.handleError(w, "create_private_table_failed", err)
		return
	}

	writeJSON(w, http.StatusCreated, table)
}

func (h *Handler) handleMatchSubroute(w http.ResponseWriter, r *http.Request) {
	part1 := r.PathValue("part1")
	part2 := r.PathValue("part2")
	if part1 == "join-code" {
		h.joinByCodeValue(w, r, part2)
		return
	}
	if part2 == "rematch" {
		h.rematchByIDValue(w, r, part1)
		return
	}
	http.NotFound(w, r)
}

func (h *Handler) joinByCodeValue(w http.ResponseWriter, r *http.Request, code string) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	info, err := h.manager.JoinByInviteCode(r.Context(), code, user.ID, h.manager.ResolveClientIP(r))
	if err != nil {
		h.handleError(w, "join_by_code_failed", err)
		return
	}

	writeJSON(w, http.StatusOK, info)
}

func (h *Handler) rematchByIDValue(w http.ResponseWriter, r *http.Request, rawID string) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	matchID, err := parseMatchID(rawID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid match id")
		return
	}

	res, err := h.manager.RequestRematch(r.Context(), matchID, user.ID, h.manager.ResolveClientIP(r))
	if err != nil {
		h.handleError(w, "request_rematch_failed", err)
		return
	}

	status := http.StatusOK
	if res.Status == "started" {
		status = http.StatusCreated
	}
	writeJSON(w, status, res)
}

func (h *Handler) handleListActive(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	items, err := h.manager.ListActiveMatches(r.Context(), user.ID)
	if err != nil {
		h.handleError(w, "list_active_matches_failed", err)
		return
	}

	writeJSON(w, http.StatusOK, activeMatchesResponse{Items: items})
}

func (h *Handler) handleListHistory(w http.ResponseWriter, r *http.Request) {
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

	items, err := h.manager.ListMatchHistory(r.Context(), user.ID, limit, offset)
	if err != nil {
		h.handleError(w, "list_match_history_failed", err)
		return
	}

	writeJSON(w, http.StatusOK, matchHistoryResponse{
		Items:  items,
		Limit:  limit,
		Offset: offset,
	})
}

func (h *Handler) handleListLiveByGame(w http.ResponseWriter, r *http.Request) {
	items, err := h.manager.ListLiveByGame(r.Context(), r.PathValue("code"))
	if err != nil {
		h.handleError(w, "list_live_by_game_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, liveMatchesResponse{Items: items})
}

func (h *Handler) handleListHistoryByGame(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	scope := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("scope")))
	if scope == "" {
		scope = defaultHistoryScope
	}
	limit, err := parseQueryInt(r.URL.Query().Get("limit"), defaultHistoryLimit, 1, maxHistoryLimit)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid limit")
		return
	}

	items, err := h.manager.ListHistoryByGame(r.Context(), r.PathValue("code"), user.ID, scope, limit)
	if err != nil {
		h.handleError(w, "list_history_by_game_failed", err)
		return
	}
	writeJSON(w, http.StatusOK, gameHistoryResponse{
		Items: items,
		Scope: scope,
		Limit: limit,
	})
}

func (h *Handler) handleError(w http.ResponseWriter, logEvent string, err error) {
	switch {
	case errors.Is(err, ErrGameUnavailable), errors.Is(err, ErrMatchNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrInvalidStake),
		errors.Is(err, ErrMinStake),
		errors.Is(err, ErrFreeGameUnsupported),
		errors.Is(err, ErrInvalidInviteCode),
		errors.Is(err, ErrInvalidTimeControl),
		errors.Is(err, ErrInvalidScope):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrSelfJoin),
		errors.Is(err, ErrSameIP),
		errors.Is(err, ErrMatchNotWaiting),
		errors.Is(err, ErrMatchNotActive),
		errors.Is(err, ErrTableTaken),
		errors.Is(err, ErrRematchUnavailable),
		errors.Is(err, wallet.ErrInsufficientBalance):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrFreeGamesLimitReached):
		writeJSON(w, http.StatusForbidden, errorResponse{Error: err.Error(), Code: errCodeFreeGamesLimit})
	case errors.Is(err, ErrForbidden), errors.Is(err, ErrBotSimulationDisabled):
		writeError(w, http.StatusForbidden, err.Error())
	default:
		h.logger.Error(logEvent, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

func parseRequestStake(raw string, isFreeGame bool) (decimal.Decimal, error) {
	if isFreeGame {
		return decimal.Zero, nil
	}
	return decimal.NewFromString(strings.TrimSpace(raw))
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

func parseMatchID(raw string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid id")
	}
	return id, nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxEngineBodyBytes)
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
