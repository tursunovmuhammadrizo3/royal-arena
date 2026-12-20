package middleware

import (
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type RateRule struct {
	Method string
	Path   string
	Limit  int
	Window time.Duration
}

type rateEntry struct {
	count   int
	resetAt time.Time
}

type RateLimiter struct {
	resolveIP func(*http.Request) string
	rules     map[string]RateRule
	now       func() time.Time

	mu          sync.Mutex
	buckets     map[string]rateEntry
	lastCleanup time.Time
}

func NewRateLimiter(resolveIP func(*http.Request) string, rules []RateRule) *RateLimiter {
	if resolveIP == nil {
		resolveIP = NewClientIPResolver(nil)
	}
	ruleMap := make(map[string]RateRule, len(rules))
	for _, rule := range rules {
		if rule.Limit <= 0 || rule.Window <= 0 {
			continue
		}
		ruleMap[rule.Method+" "+rule.Path] = rule
	}
	return &RateLimiter{
		resolveIP: resolveIP,
		rules:     ruleMap,
		now:       time.Now,
		buckets:   make(map[string]rateEntry),
	}
}

func (l *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rule, ok := l.rules[r.Method+" "+r.URL.Path]
		if !ok {
			next.ServeHTTP(w, r)
			return
		}

		ip := l.resolveIP(r)
		if ip == "" {
			ip = "unknown"
		}
		allowed, retryAfter := l.allow(ip+"|"+rule.Method+" "+rule.Path, rule)
		if !allowed {
			secs := int(retryAfter.Seconds())
			if secs < 1 {
				secs = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "too many requests"})
			return
		}

		next.ServeHTTP(w, r)
	})
}

func (l *RateLimiter) allow(key string, rule RateRule) (bool, time.Duration) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.lastCleanup.IsZero() || now.Sub(l.lastCleanup) >= time.Minute {
		for k, entry := range l.buckets {
			if !now.Before(entry.resetAt) {
				delete(l.buckets, k)
			}
		}
		l.lastCleanup = now
	}

	entry, exists := l.buckets[key]
	if !exists || !now.Before(entry.resetAt) {
		l.buckets[key] = rateEntry{
			count:   1,
			resetAt: now.Add(rule.Window),
		}
		return true, 0
	}
	if entry.count >= rule.Limit {
		return false, entry.resetAt.Sub(now)
	}
	entry.count++
	l.buckets[key] = entry
	return true, 0
}
