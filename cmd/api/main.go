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
	"github.com/MikioNatsu/tensei_v2/internal/admin"
	"github.com/MikioNatsu/tensei_v2/internal/api"
	"github.com/MikioNatsu/tensei_v2/internal/avatar"
	"github.com/MikioNatsu/tensei_v2/internal/catalog"
	"github.com/MikioNatsu/tensei_v2/internal/city"
	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/identity"
	"github.com/MikioNatsu/tensei_v2/internal/media"
	"github.com/MikioNatsu/tensei_v2/internal/payments"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/buildinfo"
	"github.com/MikioNatsu/tensei_v2/internal/platform/config"
	pdb "github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/logx"
	"github.com/MikioNatsu/tensei_v2/internal/platform/queue"
	"github.com/MikioNatsu/tensei_v2/internal/platform/ratelimit"
	"github.com/MikioNatsu/tensei_v2/internal/platform/redisx"
	"github.com/MikioNatsu/tensei_v2/internal/platform/storage"
	"github.com/MikioNatsu/tensei_v2/internal/playback"
	"github.com/MikioNatsu/tensei_v2/internal/progress"
	"github.com/MikioNatsu/tensei_v2/internal/social"
	"github.com/MikioNatsu/tensei_v2/internal/sponsor"
	"github.com/MikioNatsu/tensei_v2/internal/store"
	"github.com/MikioNatsu/tensei_v2/internal/yuuki"
)

const (
	// writesPerMinute caps API writes per caller (ratelimit.Limiter).
	writesPerMinute = 120
	// settingsTTL is how long economy_config is cached; admin edits apply within it.
	settingsTTL = 30 * time.Second
)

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

	authm := auth.NewManager(cfg.JWTSecret, cfg.BotToken)
	settings := economy.NewSettings(store.New(pool), log, settingsTTL)
	game := progress.NewService(progress.Options{Pool: pool, Settings: settings, Log: log})
	looks := avatar.NewService(avatar.Options{Pool: pool, Settings: settings, Game: game, Log: log})
	ident := identity.NewHandlers(identity.NewService(identity.Options{
		Pool: pool, Auth: authm, Settings: settings, OwnerTgIDs: cfg.OwnerTgIDs, IPHashSalt: cfg.IPHashSalt, Log: log,
		OnSignup: game.OnSignup, Game: game.Summary, Avatar: looks.LookOf, BotUsername: cfg.BotUsername,
	}), auth.CookiesFor(cfg.SiteURL))
	play := playback.NewHandlers(playback.NewService(playback.Options{
		Pool: pool, Settings: settings, Log: log, OnComplete: game.EpisodeCompleted,
	}), ident.Viewer)
	provider, sig := payments.ProviderFromConfig(cfg, log)
	paySvc := payments.NewService(payments.Options{Pool: pool, Settings: settings, Provider: provider, Log: log})
	pay := payments.NewHandlers(paySvc, sig, cfg.SiteOrigins())

	// Episode uploads: stored, then transcoded by the worker.
	jobs, err := queue.NewClient(cfg.RedisURL)
	if err != nil {
		return err
	}
	defer jobs.Close()
	blobs, mediaMount, mediaFiles, err := storage.Open(cfg.S3, cfg.Media)
	if err != nil {
		return fmt.Errorf("media storage: %w", err)
	}
	mounts := map[string]http.Handler{}
	if mediaFiles != nil {
		mounts[mediaMount] = mediaFiles
	}
	staff := admin.NewHandlers(admin.NewService(admin.Options{
		Pool: pool, Settings: settings, Payments: paySvc, Log: log, IPHashSalt: cfg.IPHashSalt,
		Media: media.NewService(media.Options{Pool: pool, Blobs: blobs, Jobs: jobs, Log: log}),
	}), cfg.Media.MaxUploadMB<<20)
	ads := sponsor.NewHandlers(sponsor.NewService(sponsor.Options{Pool: pool, Settings: settings, Log: log}), ident.Viewer)

	handler := api.NewRouter(api.Deps{
		Log:         log,
		Auth:        authm,
		Limiter:     ratelimit.New(writesPerMinute, rdb),
		CORSOrigins: cfg.CORSOrigins,
		AppEnv:      cfg.AppEnv,
		TelegramBot: cfg.BotUsername,
		Checks: map[string]api.Pinger{
			"postgres": api.PingFunc(pool.Ping),
			"redis":    api.PingFunc(func(ctx context.Context) error { return rdb.Ping(ctx).Err() }),
		},
		Modules: []api.Module{ident, catalog.NewHandlers(store.New(pool), log), play, pay, ads, progress.NewHandlers(game),
			avatar.NewHandlers(looks),
			city.NewHandlers(city.NewService(city.Options{Pool: pool, Settings: settings, Looks: looks, Game: game, Log: log})),
			catalog.NewScheduleHandlers(store.New(pool), settings, log),
			social.NewHandlers(social.NewService(social.Options{Pool: pool, Settings: settings, Looks: looks, Game: game, Log: log})),
			yuuki.NewHandlers(yuuki.NewService(yuuki.Options{
				Pool: pool, Settings: settings, Game: game, Log: log,
				URL: cfg.Yuuki.URL, Key: cfg.Yuuki.Key, Timeout: cfg.Yuuki.Timeout,
			})),
			staff},
		Mounts: mounts,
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
