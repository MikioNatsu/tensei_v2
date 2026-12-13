// Package ratelimit caps write requests per caller (user id when signed in,
// otherwise client IP) in fixed one-minute windows, shared through Redis when
// available and in-process otherwise. It protects the database from scripted
// floods; feature rules (daily caps) live in their modules.
package ratelimit

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
)

type Limiter struct {
	PerMinute int // 0 disables
	rdb       *redis.Client
	now       func() time.Time

	mu     sync.Mutex
	window int64
	counts map[string]int
}

func New(perMinute int, rdb *redis.Client) *Limiter {
	return &Limiter{PerMinute: perMinute, rdb: rdb, now: time.Now, counts: map[string]int{}}
}

func caller(r *http.Request) string {
	if c := auth.User(r.Context()); c != nil {
		return "u" + strconv.FormatInt(c.UserID, 10)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return "ip" + host
}

// Allow counts one hit for key in the current window.
func (l *Limiter) Allow(ctx context.Context, key string) bool {
	if l.PerMinute <= 0 {
		return true
	}
	win := l.now().Unix() / 60
	if l.rdb != nil {
		c, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()
		k := "rl:" + strconv.FormatInt(win, 10) + ":" + key
		if n, err := l.rdb.Incr(c, k).Result(); err == nil {
			if n == 1 {
				l.rdb.Expire(c, k, 2*time.Minute)
			}
			return n <= int64(l.PerMinute)
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if win != l.window {
		l.window, l.counts = win, map[string]int{}
	}
	l.counts[key]++
	return l.counts[key] <= l.PerMinute
}

// Writes limits POST/PUT/PATCH/DELETE; reads pass. Staff are not limited
// (bulk admin work); their role in the token is enough for this purpose.
func (l *Limiter) Writes(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			c := auth.User(r.Context())
			staff := c != nil && c.Role.IsStaff()
			if !staff && !l.Allow(r.Context(), caller(r)) {
				w.Header().Set("Retry-After", "60")
				httpx.Error(w, http.StatusTooManyRequests, "rate_limited", "Too many requests.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
