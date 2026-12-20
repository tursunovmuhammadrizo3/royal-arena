package devsim

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"pvp-platform/backend/internal/config"
	"pvp-platform/backend/internal/tournament"
	"pvp-platform/backend/internal/wallet"
)

type Handler struct {
	seeder            *Seeder
	pool              *pgxpool.Pool
	walletService     *wallet.Service
	tournamentService *tournament.Service
	pokerRebuyer      PokerRebuyer
	appEnv            string
	enabled           bool
	logger            *slog.Logger
}

type fillBotsResponse struct {
	Tournament tournament.Tournament `json:"tournament"`
	BotsAdded  int                   `json:"bots_added"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func NewHandler(
	seeder *Seeder,
	pool *pgxpool.Pool,
	walletService *wallet.Service,
	tournamentService *tournament.Service,
	pokerRebuyer PokerRebuyer,
	appEnv string,
	enabled bool,
	logger *slog.Logger,
) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{
		seeder:            seeder,
		pool:              pool,
		walletService:     walletService,
		tournamentService: tournamentService,
		pokerRebuyer:      pokerRebuyer,
		appEnv:            appEnv,
		enabled:           enabled,
		logger:            logger,
	}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux, requirePlayerAuth func(http.Handler) http.Handler) {
	if h.appEnv != config.EnvDev || !h.enabled {
		return
	}
	mux.Handle("POST /api/v1/dev/tournaments/{id}/fill-bots", requirePlayerAuth(http.HandlerFunc(h.handleFillTournamentBots)))
	mux.Handle("POST /api/v1/dev/reset-sim", requirePlayerAuth(http.HandlerFunc(h.handleResetSim)))
}

func (h *Handler) handleFillTournamentBots(w http.ResponseWriter, r *http.Request) {
	if h.appEnv != config.EnvDev || !h.enabled {
		http.NotFound(w, r)
		return
	}

	tournamentID, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil || tournamentID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid tournament id")
		return
	}

	current, err := h.tournamentService.GetTournament(r.Context(), tournamentID)
	if err != nil {
		if errors.Is(err, tournament.ErrTournamentNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		h.logger.Error("devsim_get_tournament_failed", "tournament_id", tournamentID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if current.Status != "scheduled" {
		writeError(w, http.StatusConflict, tournament.ErrTournamentNotOpen.Error())
		return
	}

	remaining := current.MaxPlayers - len(current.BracketData.Players)
	if remaining <= 0 {
		writeError(w, http.StatusConflict, tournament.ErrTournamentFull.Error())
		return
	}

	entryFee, err := decimal.NewFromString(current.EntryFee)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "invalid tournament entry fee")
		return
	}

	botIDs, err := listBotIDs(r.Context(), h.pool)
	if err != nil {
		h.logger.Error("devsim_list_bots_failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	added := 0
	for _, botID := range botIDs {
		if added >= remaining {
			break
		}
		if slices.Contains(current.BracketData.Players, botID) {
			continue
		}
		if err := EnsureBotBalance(r.Context(), h.pool, h.walletService, botID, entryFee); err != nil {
			h.logger.Warn("devsim_tournament_bot_topup_failed", "bot_id", botID, "error", err)
			continue
		}
		if _, err := h.tournamentService.JoinTournament(r.Context(), tournamentID, botID); err != nil {
			if errors.Is(err, tournament.ErrAlreadyJoined) {
				continue
			}
			if errors.Is(err, tournament.ErrTournamentFull) || errors.Is(err, tournament.ErrTournamentNotOpen) {
				break
			}
			h.logger.Warn("devsim_tournament_bot_join_failed", "tournament_id", tournamentID, "bot_id", botID, "error", err)
			continue
		}
		added++
	}

	updated, err := h.tournamentService.GetTournament(r.Context(), tournamentID)
	if err != nil {
		h.logger.Error("devsim_reload_tournament_failed", "tournament_id", tournamentID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, fillBotsResponse{
		Tournament: updated,
		BotsAdded:  added,
	})
}

func (h *Handler) handleResetSim(w http.ResponseWriter, r *http.Request) {
	if h.appEnv != config.EnvDev || !h.enabled {
		http.NotFound(w, r)
		return
	}

	res, err := h.seeder.ResetOpenLobbyTables(r.Context(), h.pokerRebuyer)
	if err != nil {
		h.logger.Error("devsim_reset_failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}
