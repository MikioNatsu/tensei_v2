// Package api assembles the HTTP router: shared middleware, health checks and
// the /api/v1 routes each module mounts.
package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"

	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/buildinfo"
	"github.com/MikioNatsu/tensei_v2/internal/platform/clientip"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
	"github.com/MikioNatsu/tensei_v2/internal/platform/ratelimit"
)

// Pinger is a dependency checked by /readyz (Postgres, Redis).
type Pinger interface {
	Ping(ctx context.Context) error
}

// PingFunc adapts a function to Pinger.
type PingFunc func(ctx context.Context) error

func (f PingFunc) Ping(ctx context.Context) error { return f(ctx) }

type Deps struct {
	Log         *slog.Logger
	Auth        *auth.Manager
	Limiter     *ratelimit.Limiter
	CORSOrigins []string
	AppEnv      string
	// Checks are run by /readyz, by name.
	Checks map[string]Pinger
}

// NewRouter returns the root handler.
func NewRouter(d Deps) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(clientip.Middleware)
	r.Use(httpx.Logger(d.Log))
	r.Use(middleware.Recoverer)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   d.CORSOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Authorization", "Content-Type", "X-Request-Id"},
		AllowCredentials: true,
		MaxAge:           600,
	}))

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	r.Get("/readyz", readyz(d.Checks))

	r.Route("/api/v1", func(r chi.Router) {
		r.Use(d.Auth.Middleware)
		r.Use(d.Limiter.Writes)
		r.Get("/meta", func(w http.ResponseWriter, _ *http.Request) {
			httpx.JSON(w, http.StatusOK, map[string]string{
				"version": buildinfo.Version,
				"commit":  buildinfo.Commit,
				"env":     d.AppEnv,
			})
		})
		// Modules mount here from phase 1 on (catalog, economy, auth...).
	})

	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		httpx.Error(w, http.StatusNotFound, "not_found", "Not found.")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		httpx.Error(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed.")
	})
	return r
}

func readyz(checks map[string]Pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		status := map[string]string{}
		code := http.StatusOK
		for name, c := range checks {
			if err := c.Ping(ctx); err != nil {
				status[name] = "down"
				code = http.StatusServiceUnavailable
			} else {
				status[name] = "ok"
			}
		}
		httpx.JSON(w, code, status)
	}
}
