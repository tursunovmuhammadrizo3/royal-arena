package share

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
)

type cardFetcher interface {
	GetCard(ctx context.Context, token string) (VictoryCard, error)
	BotUsername() string
}

type Handler struct {
	service cardFetcher
	logger  *slog.Logger
}

func NewHandler(service *Service, logger *slog.Logger) *Handler {
	return newHandlerWithFetcher(service, logger)
}

func newHandlerWithFetcher(service cardFetcher, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{
		service: service,
		logger:  logger,
	}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/share/victory/{filename}", h.handleVictoryCardPNG)
}

func (h *Handler) handleVictoryCardPNG(w http.ResponseWriter, r *http.Request) {
	filename := strings.TrimSpace(r.PathValue("filename"))
	if !strings.HasSuffix(filename, ".png") {
		http.NotFound(w, r)
		return
	}
	token := strings.TrimSuffix(filename, ".png")
	if !IsValidToken(token) {
		http.NotFound(w, r)
		return
	}

	card, err := h.service.GetCard(r.Context(), token)
	if err != nil {
		if errors.Is(err, ErrCardNotFound) {
			http.NotFound(w, r)
			return
		}
		h.logger.Error("load_victory_share_card_failed", "token", token, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	pngBytes, err := RenderVictoryCardPNG(card, h.service.BotUsername())
	if err != nil {
		h.logger.Error("render_victory_share_card_failed", "token", token, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("Content-Length", strconv.Itoa(len(pngBytes)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pngBytes)
}
