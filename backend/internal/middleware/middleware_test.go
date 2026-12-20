package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"pvp-platform/backend/internal/config"
)

func TestClientIPResolverIgnoresUntrustedHeaders(t *testing.T) {
	resolver := NewClientIPResolver(nil)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "198.51.100.7:12345"
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	req.Header.Set("X-Real-IP", "203.0.113.10")

	if got := resolver(req); got != "198.51.100.7" {
		t.Fatalf("expected direct remote ip, got %q", got)
	}
}

func TestClientIPResolverWalksTrustedProxiesRightToLeft(t *testing.T) {
	resolver := NewClientIPResolver([]string{"10.0.0.0/8", "127.0.0.1"})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "10.0.0.5:8080"
	req.Header.Set("X-Forwarded-For", "1.1.1.1, 203.0.113.25, 10.0.1.9")

	if got := resolver(req); got != "203.0.113.25" {
		t.Fatalf("expected rightmost untrusted ip, got %q", got)
	}
}

func TestClientIPResolverUsesRealIPWhenTrustedAndNoXFF(t *testing.T) {
	resolver := NewClientIPResolver([]string{"127.0.0.1/32"})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "127.0.0.1:4000"
	req.Header.Set("X-Real-IP", "198.51.100.22")

	if got := resolver(req); got != "198.51.100.22" {
		t.Fatalf("expected X-Real-IP from trusted proxy, got %q", got)
	}
}

func TestSecurityHeadersProdAndDev(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	prodRec := httptest.NewRecorder()
	SecurityHeaders(config.EnvProd)(okHandler).ServeHTTP(prodRec, httptest.NewRequest(http.MethodGet, "/", nil))
	if prodRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing nosniff header")
	}
	if prodRec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing X-Frame-Options header")
	}
	if prodRec.Header().Get("Strict-Transport-Security") == "" {
		t.Fatalf("missing HSTS header in prod")
	}

	devRec := httptest.NewRecorder()
	SecurityHeaders(config.EnvDev)(okHandler).ServeHTTP(devRec, httptest.NewRequest(http.MethodGet, "/", nil))
	if devRec.Header().Get("Strict-Transport-Security") != "" {
		t.Fatalf("did not expect HSTS header in dev")
	}
}

func TestRateLimiterBlocksAndResets(t *testing.T) {
	current := time.Unix(1700000000, 0)
	limiter := NewRateLimiter(nil, []RateRule{
		{Method: http.MethodPost, Path: "/api/admin/auth/login", Limit: 2, Window: time.Minute},
	})
	limiter.now = func() time.Time { return current }

	handler := limiter.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	makeReq := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.RemoteAddr = "192.0.2.5:9000"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	if got := makeReq("/api/admin/auth/login").Code; got != http.StatusOK {
		t.Fatalf("expected 200 on req 1, got %d", got)
	}
	if got := makeReq("/api/admin/auth/login").Code; got != http.StatusOK {
		t.Fatalf("expected 200 on req 2, got %d", got)
	}
	blocked := makeReq("/api/admin/auth/login")
	if blocked.Code != http.StatusTooManyRequests || blocked.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After, got %d %q", blocked.Code, blocked.Header().Get("Retry-After"))
	}
	if got := makeReq("/api/v1/other").Code; got != http.StatusOK {
		t.Fatalf("expected unaffected path to return 200, got %d", got)
	}

	current = current.Add(time.Minute)
	if got := makeReq("/api/admin/auth/login").Code; got != http.StatusOK {
		t.Fatalf("expected 200 after window reset, got %d", got)
	}
}
