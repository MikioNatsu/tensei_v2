// Package clientip sets r.RemoteAddr to the real client IP. Forwarding headers
// are trusted only when the direct peer is a loopback or private address (our
// own proxy or the web container); anyone connecting directly cannot choose
// their IP. From X-Forwarded-For it takes the rightmost public address, so a
// value the client prepended is ignored.
package clientip

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
)

func trusted(ip net.IP) bool {
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

// Resolve returns the client IP for r.
func Resolve(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer := net.ParseIP(host)
	if !trusted(peer) {
		return host
	}
	// Cloudflare in front of our proxy: its header names the real client
	// (the rightmost public X-Forwarded-For hop would be a Cloudflare edge).
	if ip := net.ParseIP(strings.TrimSpace(r.Header.Get("CF-Connecting-IP"))); ip != nil {
		return ip.String()
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			ip := net.ParseIP(strings.TrimSpace(parts[i]))
			if ip == nil {
				break
			}
			if !trusted(ip) {
				return ip.String()
			}
		}
	}
	if ip := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP"))); ip != nil {
		return ip.String()
	}
	return host
}

// Middleware replaces chi's middleware.RealIP, which trusts the headers from anyone.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = Resolve(r)
		next.ServeHTTP(w, r)
	})
}

// Hash returns a salted, truncated HMAC of ip, so raw IPs are never stored.
// The same ip and salt always give the same 16-character value.
func Hash(salt, ip string) string {
	if ip == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(salt))
	mac.Write([]byte(ip))
	return hex.EncodeToString(mac.Sum(nil))[:16]
}
