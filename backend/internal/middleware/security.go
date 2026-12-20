package middleware

import (
	"net/http"

	"pvp-platform/backend/internal/config"
)

func SecurityHeaders(appEnv string) func(http.Handler) http.Handler {
	isProd := appEnv == config.EnvProd
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			headers := w.Header()
			headers.Set("X-Content-Type-Options", "nosniff")
			headers.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			headers.Set("X-Frame-Options", "DENY")
			headers.Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
			if isProd {
				headers.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}
