package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

type contextKey string

const authUserContextKey contextKey = "auth_user"

type AuthUser struct {
	ID   int64
	Role string
}

func UserFromContext(ctx context.Context) (AuthUser, bool) {
	user, ok := ctx.Value(authUserContextKey).(AuthUser)
	return user, ok
}

func (s *Service) RequirePlayerAuth(next http.Handler) http.Handler {
	return s.requireAuth(s.cfg.JWTSecret, tokenTypePlayer, "")(next)
}

func (s *Service) RequireAdminAuth(next http.Handler) http.Handler {
	return s.requireAuth(s.cfg.AdminJWTSecret, tokenTypeAdmin, roleAdmin)(next)
}

func (s *Service) VerifyPlayerToken(ctx context.Context, token string) (AuthUser, error) {
	return s.verifyAndLoadUser(ctx, s.cfg.JWTSecret, token, tokenTypePlayer, "")
}

func (s *Service) verifyAndLoadUser(ctx context.Context, secret string, token string, expectedType string, requiredRole string) (AuthUser, error) {
	if secret == "" {
		return AuthUser{}, ErrNotConfigured
	}
	if strings.TrimSpace(token) == "" {
		return AuthUser{}, errInvalidToken
	}

	claims, err := verifyToken(secret, token, expectedType, s.now())
	if err != nil {
		return AuthUser{}, err
	}

	role, isBlocked, err := s.getUserStatus(ctx, claims.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return AuthUser{}, errUserNotFound
	}
	if err != nil {
		return AuthUser{}, err
	}
	if isBlocked {
		return AuthUser{}, ErrUserBlocked
	}
	if requiredRole != "" && role != requiredRole {
		return AuthUser{}, ErrForbidden
	}

	return AuthUser{
		ID:   claims.UserID,
		Role: role,
	}, nil
}

func (s *Service) requireAuth(secret string, expectedType string, requiredRole string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := extractBearerToken(r.Header.Get("Authorization"))
			if token == "" {
				if secret == "" {
					writeError(w, http.StatusServiceUnavailable, "authentication not configured")
					return
				}
				writeError(w, http.StatusUnauthorized, "missing bearer token")
				return
			}

			user, err := s.verifyAndLoadUser(r.Context(), secret, token, expectedType, requiredRole)
			if err != nil {
				switch {
				case errors.Is(err, ErrNotConfigured):
					writeError(w, http.StatusServiceUnavailable, "authentication not configured")
				case errors.Is(err, errInvalidToken), errors.Is(err, errExpiredToken):
					writeError(w, http.StatusUnauthorized, "invalid or expired token")
				case errors.Is(err, errUserNotFound):
					writeError(w, http.StatusUnauthorized, "user not found")
				case errors.Is(err, ErrUserBlocked):
					writeError(w, http.StatusForbidden, "account is blocked")
				case errors.Is(err, ErrForbidden):
					writeError(w, http.StatusForbidden, "forbidden")
				default:
					s.logger.Error("auth_user_status_query_failed", "error", err)
					writeError(w, http.StatusInternalServerError, "internal server error")
				}
				return
			}

			ctx := context.WithValue(r.Context(), authUserContextKey, user)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func extractBearerToken(headerValue string) string {
	parts := strings.Fields(headerValue)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "bearer") {
		return ""
	}
	return parts[1]
}
