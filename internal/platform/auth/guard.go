package auth

import (
	"context"
	"net/http"

	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
)

// RoleSource reads a user's current role and whether they may sign in (not banned/deleted).
type RoleSource interface {
	CurrentRole(ctx context.Context, userID int64) (role Role, active bool, err error)
}

type freshRoleKey struct{}

// RequireUser rejects anonymous requests with 401.
func RequireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if User(r.Context()) == nil {
			httpx.Error(w, http.StatusUnauthorized, "unauthorized", "Sign in required.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireRole re-reads the caller's role from the database, so demotions and bans
// apply at once, and requires allow(role). The fresh role is available via FreshRole.
func RequireRole(src RoleSource, allow func(Role) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c := User(r.Context())
			if c == nil {
				httpx.Error(w, http.StatusUnauthorized, "unauthorized", "Sign in required.")
				return
			}
			role, active, err := src.CurrentRole(r.Context(), c.UserID)
			if err != nil || !active || !allow(role) {
				httpx.Error(w, http.StatusForbidden, "forbidden", "Not allowed.")
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), freshRoleKey{}, role)))
		})
	}
}

// FreshRole is the role RequireRole read from the database ("" outside a guard).
func FreshRole(ctx context.Context) Role {
	r, _ := ctx.Value(freshRoleKey{}).(Role)
	return r
}
