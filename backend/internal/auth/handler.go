package auth

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"pvp-platform/backend/internal/config"
)

const maxAuthBodyBytes int64 = 64 << 10

type Handler struct {
	service *Service
	logger  *slog.Logger
}

type telegramAuthRequest struct {
	InitData      string `json:"init_data"`
	DevTelegramID int64  `json:"dev_telegram_id"`
	Username      string `json:"username"`
	StartParam    string `json:"start_param"`
}

type adminLoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type devLoginRequest struct {
	TelegramID int64  `json:"telegram_id"`
	Username   string `json:"username"`
	StartParam string `json:"start_param"`
}

type acceptTermsRequest struct {
	Version string `json:"version"`
}

type updatePreferencesRequest struct {
	Lang  *string `json:"lang"`
	Theme *string `json:"theme"`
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

func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/telegram", h.handleTelegramAuth)
	mux.Handle("GET /api/v1/auth/me", h.service.RequirePlayerAuth(http.HandlerFunc(h.handleMe)))
	mux.Handle("GET /api/v1/profile", h.service.RequirePlayerAuth(http.HandlerFunc(h.handleMe)))
	mux.Handle("POST /api/v1/profile/onboarding-complete", h.service.RequirePlayerAuth(http.HandlerFunc(h.handleCompleteOnboarding)))
	mux.Handle("POST /api/v1/auth/accept-terms", h.service.RequirePlayerAuth(http.HandlerFunc(h.handleAcceptTerms)))
	mux.Handle("PATCH /api/v1/profile/preferences", h.service.RequirePlayerAuth(http.HandlerFunc(h.handleUpdatePreferences)))
	mux.HandleFunc("POST /api/admin/auth/login", h.handleAdminLogin)
	if h.service.cfg.AppEnv == config.EnvDev {
		mux.HandleFunc("POST /api/v1/dev/login", h.handleDevLogin)
	}
}

func (h *Handler) handleTelegramAuth(w http.ResponseWriter, r *http.Request) {
	var req telegramAuthRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if h.service.cfg.AppEnv != config.EnvDev && req.DevTelegramID != 0 {
		writeError(w, http.StatusUnauthorized, "dev login is disabled")
		return
	}

	if strings.TrimSpace(req.InitData) == "" {
		if h.service.cfg.AppEnv == config.EnvDev && req.DevTelegramID > 0 {
			result, err := h.service.AuthenticateDev(r.Context(), req.DevTelegramID, req.Username, req.StartParam)
			if err != nil {
				h.handleAuthError(w, "dev_login_failed", err)
				return
			}
			writeJSON(w, http.StatusOK, result)
			return
		}
		writeError(w, http.StatusUnauthorized, "init_data is required")
		return
	}

	result, err := h.service.AuthenticateTelegram(r.Context(), req.InitData)
	if err != nil {
		h.handleAuthError(w, "telegram_auth_failed", err)
		return
	}

	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleMe(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	profile, err := h.service.GetPlayerProfile(r.Context(), user.ID)
	if err != nil {
		h.handleAuthError(w, "get_player_profile_failed", err)
		return
	}

	writeJSON(w, http.StatusOK, profile)
}

func (h *Handler) handleCompleteOnboarding(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	profile, err := h.service.CompleteOnboarding(r.Context(), user.ID)
	if err != nil {
		h.handleAuthError(w, "complete_onboarding_failed", err)
		return
	}

	writeJSON(w, http.StatusOK, profile)
}

func (h *Handler) handleAcceptTerms(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req acceptTermsRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	profile, err := h.service.AcceptTerms(r.Context(), user.ID, req.Version)
	if err != nil {
		h.handleAuthError(w, "accept_terms_failed", err)
		return
	}

	writeJSON(w, http.StatusOK, profile)
}

func (h *Handler) handleUpdatePreferences(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req updatePreferencesRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	profile, err := h.service.UpdatePreferences(r.Context(), user.ID, req.Lang, req.Theme)
	if err != nil {
		h.handleAuthError(w, "update_preferences_failed", err)
		return
	}

	writeJSON(w, http.StatusOK, profile)
}

func (h *Handler) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	var req adminLoginRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if strings.TrimSpace(req.Email) == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "email and password are required")
		return
	}

	result, err := h.service.AuthenticateAdmin(r.Context(), req.Email, req.Password)
	if err != nil {
		h.handleAuthError(w, "admin_login_failed", err)
		return
	}

	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleDevLogin(w http.ResponseWriter, r *http.Request) {
	var req devLoginRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.TelegramID <= 0 {
		writeError(w, http.StatusBadRequest, "telegram_id must be positive")
		return
	}

	result, err := h.service.AuthenticateDev(r.Context(), req.TelegramID, req.Username, req.StartParam)
	if err != nil {
		h.handleAuthError(w, "dev_login_failed", err)
		return
	}

	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleAuthError(w http.ResponseWriter, logEvent string, err error) {
	switch {
	case errors.Is(err, ErrDevLoginDisabled):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, ErrNotConfigured):
		writeError(w, http.StatusServiceUnavailable, "authentication not configured")
	case errors.Is(err, errInvalidInitData), errors.Is(err, errExpiredInitData):
		writeError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, ErrInvalidCredentials):
		writeError(w, http.StatusUnauthorized, "invalid credentials")
	case errors.Is(err, errUserNotFound):
		writeError(w, http.StatusUnauthorized, "user not found")
	case errors.Is(err, ErrUserBlocked):
		writeError(w, http.StatusForbidden, "account is blocked")
	case errors.Is(err, ErrInvalidTermsVersion), errors.Is(err, ErrInvalidPreference):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden")
	default:
		h.logger.Error(logEvent, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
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
