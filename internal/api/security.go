package api

import (
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"

	"yrm_vm/internal/auth"
)

// trustedProxies holds the networks from TRUSTED_PROXIES (comma-separated IPs or CIDRs).
// Only requests whose direct peer is in this list may set X-Forwarded-For / X-Real-IP /
// X-Forwarded-Host / X-Forwarded-Proto.
// When unset, loopback and Docker's networks (172.16.0.0/12) are trusted: a reverse
// proxy such as NPM runs in Docker on the same host. LAN devices (192.168.x, 10.x)
// are not, so they cannot fake an address to get around the login rate limit.
// Set TRUSTED_PROXIES=none to trust nobody.
var trustedProxies []*net.IPNet

const defaultTrustedProxies = "127.0.0.0/8,::1/128,172.16.0.0/12"

func loadTrustedProxies() {
	trustedProxies = nil
	raw := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES"))
	if strings.EqualFold(raw, "none") {
		return
	}
	if raw == "" {
		raw = defaultTrustedProxies
	}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if !strings.Contains(part, "/") {
			if ip := net.ParseIP(part); ip != nil && ip.To4() != nil {
				part += "/32"
			} else {
				part += "/128"
			}
		}
		_, n, err := net.ParseCIDR(part)
		if err != nil {
			log.Printf("[security] ignoring invalid TRUSTED_PROXIES entry %q: %v", part, err)
			continue
		}
		trustedProxies = append(trustedProxies, n)
	}
}

func peerIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return net.ParseIP(host)
}

func isTrustedProxy(r *http.Request) bool {
	ip := peerIP(r)
	if ip == nil {
		return false
	}
	for _, n := range trustedProxies {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// clientIP returns the real client IP (without port). Forwarded headers are only
// honoured when the direct peer is a trusted proxy, so they cannot be spoofed to
// bypass the login rate limit.
func clientIP(r *http.Request) string {
	if isTrustedProxy(r) {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			// Walk from the right, skipping our own trusted proxies.
			parts := strings.Split(xff, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				candidate := strings.TrimSpace(parts[i])
				ip := net.ParseIP(candidate)
				if ip == nil {
					continue
				}
				trusted := false
				for _, n := range trustedProxies {
					if n.Contains(ip) {
						trusted = true
						break
					}
				}
				if !trusted || i == 0 {
					return ip.String()
				}
			}
		}
		if xr := strings.TrimSpace(r.Header.Get("X-Real-IP")); net.ParseIP(xr) != nil {
			return xr
		}
	}
	if ip := peerIP(r); ip != nil {
		return ip.String()
	}
	return r.RemoteAddr
}

// checkWSOrigin only accepts WebSocket handshakes from this panel's own origin.
// Browsers always send Origin on WebSocket requests; SameSite cookies do not protect
// against other services on the same host (same-site, different port).
func checkWSOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		// Non-browser clients (curl, scripts) still need a valid session cookie.
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	if isTrustedProxy(r) {
		if fh := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]); fh != "" && strings.EqualFold(u.Host, fh) {
			return true
		}
	}
	for _, allowed := range strings.Split(os.Getenv("ALLOWED_ORIGINS"), ",") {
		if a := strings.TrimRight(strings.TrimSpace(allowed), "/"); a != "" && strings.EqualFold(a, strings.TrimRight(origin, "/")) {
			return true
		}
	}
	log.Printf("[security] rejected WebSocket from origin %q (host %q)", origin, r.Host)
	return false
}

// frameAncestors are other addresses that may show the panel in a window, such as YRM
// Docker: FRAME_ANCESTORS, separated by spaces or commas.
var frameAncestors = readFrameAncestors(os.Getenv("FRAME_ANCESTORS"))

func readFrameAncestors(list string) string {
	out := ""
	for _, a := range strings.FieldsFunc(list, func(r rune) bool { return r == ' ' || r == ',' }) {
		u, err := url.Parse(a)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.ContainsAny(u.Host, "*;'\"") {
			log.Printf("[security] ignoring invalid FRAME_ANCESTORS entry %q", a)
			continue
		}
		out += " " + u.Scheme + "://" + u.Host
	}
	return out
}

var appCSP = "default-src 'self'; " +
	"script-src 'self'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; " +
	"connect-src 'self' ws: wss:; " +
	"object-src 'none'; " +
	"base-uri 'self'; " +
	"form-action 'self'; " +
	"frame-ancestors 'self'" + frameAncestors

// securityHeaders adds defensive response headers to every response.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		if frameAncestors == "" {
			h.Set("X-Frame-Options", "SAMEORIGIN") // cannot name other addresses
		}
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", appCSP)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func init() {
	loadTrustedProxies()
	auth.TrustProxyHeaders = isTrustedProxy
}
