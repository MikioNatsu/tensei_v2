package auth

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	SessionCookie = "tsv2_session" // httpOnly JWT
	MarkerCookie  = "tsv2_auth"    // readable "1": lets the UI know someone is signed in
	GuestCookie   = "tsv2_guest"   // httpOnly signed guest id
	// BotLoginCookie holds the browser's secret of a pending login through the bot.
	BotLoginCookie = "tsv2_bot_login"
	GuestTTL       = 365 * 24 * time.Hour
)

// Cookies holds cookie settings derived from the public site URL.
type Cookies struct {
	Domain string // ".tensei.uz" so tensei.uz and ru.tensei.uz share the session
	Secure bool
}

func CookiesFor(siteURL string) Cookies {
	u, err := url.Parse(siteURL)
	if err != nil {
		return Cookies{}
	}
	host := strings.ToLower(u.Hostname())
	c := Cookies{Secure: u.Scheme == "https"}
	if host == "tensei.uz" || strings.HasSuffix(host, ".tensei.uz") {
		c.Domain = ".tensei.uz"
	}
	return c
}

func (c Cookies) make(name, value string, maxAge time.Duration, httpOnly bool) *http.Cookie {
	return &http.Cookie{Name: name, Value: value, Path: "/", Domain: c.Domain, MaxAge: int(maxAge.Seconds()),
		HttpOnly: httpOnly, Secure: c.Secure, SameSite: http.SameSiteLaxMode}
}

func (c Cookies) SetSession(w http.ResponseWriter, token string) {
	http.SetCookie(w, c.make(SessionCookie, token, SessionTTL, true))
	http.SetCookie(w, c.make(MarkerCookie, "1", SessionTTL, false))
}

func (c Cookies) ClearSession(w http.ResponseWriter) {
	for _, n := range []string{SessionCookie, MarkerCookie} {
		ck := c.make(n, "", 0, n == SessionCookie)
		ck.MaxAge = -1
		http.SetCookie(w, ck)
	}
}

func (c Cookies) SetGuest(w http.ResponseWriter, value string) {
	http.SetCookie(w, c.make(GuestCookie, value, GuestTTL, true))
}

// SetBotLogin keeps a pending bot login's secret in this browser for ttl.
func (c Cookies) SetBotLogin(w http.ResponseWriter, value string, ttl time.Duration) {
	http.SetCookie(w, c.make(BotLoginCookie, value, ttl, true))
}

func (c Cookies) ClearBotLogin(w http.ResponseWriter) {
	ck := c.make(BotLoginCookie, "", 0, true)
	ck.MaxAge = -1
	http.SetCookie(w, ck)
}

type ctxKey int

const (
	claimsKey ctxKey = iota
	guestKey
)

// Middleware attaches session claims (bearer header first, then cookie) and the
// verified guest id, when present. It never rejects a request: guards do that.
func (m *Manager) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		for _, tok := range tokensFrom(r) {
			if c, err := m.ParseSession(tok); err == nil {
				ctx = context.WithValue(ctx, claimsKey, c)
				break
			}
		}
		if ck, err := r.Cookie(GuestCookie); err == nil {
			if id, ok := m.VerifyGuestCookie(ck.Value); ok {
				ctx = context.WithValue(ctx, guestKey, id)
			}
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func tokensFrom(r *http.Request) []string {
	var out []string
	if h := r.Header.Get("Authorization"); h != "" {
		if scheme, tok, ok := strings.Cut(h, " "); ok && strings.EqualFold(scheme, "bearer") {
			out = append(out, strings.TrimSpace(tok))
		}
	}
	if ck, err := r.Cookie(SessionCookie); err == nil && ck.Value != "" {
		out = append(out, ck.Value)
	}
	return out
}

// User returns the signed-in user's claims, or nil.
func User(ctx context.Context) *Claims {
	c, _ := ctx.Value(claimsKey).(*Claims)
	return c
}

// GuestID returns the verified guest id, or "".
func GuestID(ctx context.Context) string {
	id, _ := ctx.Value(guestKey).(string)
	return id
}

// WithUser returns ctx carrying c (tests and internal callers).
func WithUser(ctx context.Context, c *Claims) context.Context {
	return context.WithValue(ctx, claimsKey, c)
}
