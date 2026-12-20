package middleware

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

func NewClientIPResolver(trustedProxyCIDRs []string) func(*http.Request) string {
	prefixes := parseTrustedPrefixes(trustedProxyCIDRs)
	return func(r *http.Request) string {
		if r == nil {
			return ""
		}
		remoteIP, ok := parseAddr(r.RemoteAddr)
		if !ok {
			return ""
		}
		if len(prefixes) == 0 || !isTrusted(remoteIP, prefixes) {
			return remoteIP.String()
		}

		if forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); forwarded != "" {
			parts := strings.Split(forwarded, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				candidate, valid := parseAddr(parts[i])
				if !valid {
					continue
				}
				if !isTrusted(candidate, prefixes) {
					return candidate.String()
				}
			}
		}

		if realIP, valid := parseAddr(r.Header.Get("X-Real-IP")); valid && !isTrusted(realIP, prefixes) {
			return realIP.String()
		}

		return remoteIP.String()
	}
}

func ParseTrustedProxyCIDRs(entries []string) ([]netip.Prefix, error) {
	prefixes := make([]netip.Prefix, 0, len(entries))
	for _, raw := range entries {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if strings.Contains(trimmed, "/") {
			prefix, err := netip.ParsePrefix(trimmed)
			if err != nil {
				return nil, err
			}
			prefixes = append(prefixes, prefix.Masked())
			continue
		}
		addr, err := netip.ParseAddr(trimmed)
		if err != nil {
			return nil, err
		}
		addr = addr.Unmap()
		prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return prefixes, nil
}

func parseTrustedPrefixes(entries []string) []netip.Prefix {
	prefixes, err := ParseTrustedProxyCIDRs(entries)
	if err != nil {
		return nil
	}
	return prefixes
}

func parseAddr(raw string) (netip.Addr, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return netip.Addr{}, false
	}
	if host, _, err := net.SplitHostPort(trimmed); err == nil {
		trimmed = host
	}
	addr, err := netip.ParseAddr(trimmed)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func isTrusted(addr netip.Addr, prefixes []netip.Prefix) bool {
	unmapped := addr.Unmap()
	for _, prefix := range prefixes {
		if prefix.Contains(unmapped) {
			return true
		}
	}
	return false
}
