// Command api serves the HTTP API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/MikioNatsu/tensei_v2/db"
	"github.com/MikioNatsu/tensei_v2/internal/api"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/buildinfo"
	"github.com/MikioNatsu/tensei_v2/internal/platform/config"
	pdb "github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/logx"
	"github.com/MikioNatsu/tensei_v2/internal/platform/ratelimit"
	"github.com/MikioNatsu/tensei_v2/internal/platform/redisx"
)

// writesPerMinute caps API writes per caller (ratelimit.Limiter).
const writesPerMinute = 120

func main() {
	cfg := config.Load()
	log := logx.New(cfg.AppEnv, "api")
	if err := run(cfg, log); err != nil {
		log.Error("api stopped", "err", err)
		os.Exit(1)
	}
}

func run(cfg *config.Config, log *slog.Logger) error {
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := pdb.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if cfg.MigrateOnStart {
		if err := pdb.Up(ctx, pool, db.Migrations, log); err != nil {
			return err
		}
	}

	rdb, err := redisx.Open(ctx, cfg.RedisURL)
	if err != nil {
		return err
	}
	defer rdb.Close()

	handler := api.NewRouter(api.Deps{
		Log:         log,
		Auth:        auth.NewManager(cfg.JWTSecret, cfg.BotToken),
		Limiter:     ratelimit.New(writesPerMinute, rdb),
		CORSOrigins: cfg.CORSOrigins,
		AppEnv:      cfg.AppEnv,
		Checks: map[string]api.Pinger{
			"postgres": api.PingFunc(pool.Ping),
			"redis":    api.PingFunc(func(ctx context.Context) error { return rdb.Ping(ctx).Err() }),
		},
	})

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", srv.Addr, "version", buildinfo.Version)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
		sctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(sctx); err != nil {
			return err
		}
	}
	return nil
}
