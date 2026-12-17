// Command worker runs background jobs (HLS transcode, notifications, payouts...).
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/hibiken/asynq"

	"github.com/MikioNatsu/tensei_v2/db"
	"github.com/MikioNatsu/tensei_v2/internal/bot"
	"github.com/MikioNatsu/tensei_v2/internal/catalog"
	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/media"
	"github.com/MikioNatsu/tensei_v2/internal/payments"
	"github.com/MikioNatsu/tensei_v2/internal/platform/config"
	pdb "github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/logx"
	"github.com/MikioNatsu/tensei_v2/internal/platform/queue"
	"github.com/MikioNatsu/tensei_v2/internal/platform/storage"
	"github.com/MikioNatsu/tensei_v2/internal/platform/telegram"
	"github.com/MikioNatsu/tensei_v2/internal/store"
	"github.com/MikioNatsu/tensei_v2/internal/yuuki"
)

const (
	concurrency = 10
	// settingsTTL is how long economy_config is cached.
	settingsTTL = 30 * time.Second
)

// job is a periodic task: its schedule, type, and how often it runs (Unique
// drops copies enqueued by other workers within that time).
type job struct {
	spec, task string
	every      time.Duration
}

func main() {
	cfg := config.Load()
	log := logx.New(cfg.AppEnv, "worker")
	if err := run(cfg, log); err != nil {
		log.Error("worker stopped", "err", err)
		os.Exit(1)
	}
}

func run(cfg *config.Config, log *slog.Logger) error {
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	ctx := context.Background()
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

	srv, err := queue.NewServer(cfg.RedisURL, concurrency)
	if err != nil {
		return err
	}
	mux := asynq.NewServeMux()
	mux.HandleFunc(queue.TypeHeartbeat, func(context.Context, *asynq.Task) error {
		log.Debug("heartbeat")
		return nil
	})

	settings := economy.NewSettings(store.New(pool), log, settingsTTL)
	provider, _ := payments.ProviderFromConfig(cfg, log)
	pay := payments.NewService(payments.Options{Pool: pool, Settings: settings, Provider: provider, Log: log})
	mux.HandleFunc(queue.TypePaymentsSweep, func(ctx context.Context, _ *asynq.Task) error { return pay.Sweep(ctx) })
	mux.HandleFunc(queue.TypeVIPBonus, func(ctx context.Context, _ *asynq.Task) error { return pay.GrantVIPBonuses(ctx) })

	// Uploaded episode sources -> HLS (needs ffmpeg and ffprobe).
	blobs, _, _, err := storage.Open(cfg.S3, cfg.Media)
	if err != nil {
		return fmt.Errorf("media storage: %w", err)
	}
	mediaSvc := media.NewService(media.Options{Pool: pool, Blobs: blobs, Log: log})
	mux.HandleFunc(queue.TypeMediaTranscode, func(ctx context.Context, t *asynq.Task) error {
		j, err := queue.Decode[media.Job](t)
		if err != nil {
			return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
		}
		return mediaSvc.Transcode(ctx, j)
	})

	// Old Yuuki chats are deleted even while the chat is off.
	chats := yuuki.NewService(yuuki.Options{Pool: pool, Settings: settings, Log: log})
	mux.HandleFunc(queue.TypeYuukiPurge, func(ctx context.Context, _ *asynq.Task) error {
		n, err := chats.Purge(ctx)
		if n > 0 {
			log.Info("yuuki: old chats deleted", "messages", n)
		}
		return err
	})

	periodic := []job{
		{"@every 1m", queue.TypePaymentsSweep, time.Minute},
		{"@every 10m", queue.TypeVIPBonus, 10 * time.Minute},
		{"@every 6h", queue.TypeYuukiPurge, 6 * time.Hour},
	}
	if cfg.BotToken != "" {
		notifier := bot.NewNotifier(bot.NotifierOptions{
			Pool: pool, Settings: settings, TG: telegram.New(cfg.BotToken, cfg.BotAPIURL), SiteURL: cfg.SiteURL, Log: log,
		})
		mux.HandleFunc(queue.TypeBotNotify, func(ctx context.Context, _ *asynq.Task) error { return notifier.Run(ctx) })
		mux.HandleFunc(queue.TypeBotCleanup, func(ctx context.Context, _ *asynq.Task) error { return notifier.Cleanup(ctx) })
		periodic = append(periodic,
			job{"@every 2m", queue.TypeBotNotify, 2 * time.Minute},
			job{"@every 1h", queue.TypeBotCleanup, time.Hour},
		)
	} else {
		log.Info("BOT_TOKEN not set: bot notifications are off")
	}

	// Next-episode times for the schedule, from AniList. Each run reads only
	// shows that are stale or past their announced episode.
	if cfg.AniListURL != "" {
		airing := catalog.NewAiringSync(store.New(pool), cfg.AniListURL, log)
		mux.HandleFunc(queue.TypeAiringSync, func(ctx context.Context, _ *asynq.Task) error {
			_, err := airing.Run(ctx)
			return err
		})
		periodic = append(periodic, job{"@every 30m", queue.TypeAiringSync, 30 * time.Minute})
	} else {
		log.Info("ANILIST_URL empty: the airing schedule sync is off")
	}

	// Periodic jobs. Every worker registers them; Unique drops the duplicates
	// and the jobs are idempotent anyway.
	sched, err := queue.NewScheduler(cfg.RedisURL)
	if err != nil {
		return err
	}
	for _, p := range periodic {
		if _, err := sched.Register(p.spec, asynq.NewTask(p.task, nil), asynq.Unique(p.every-5*time.Second), asynq.MaxRetry(0)); err != nil {
			return err
		}
	}
	if err := sched.Start(); err != nil {
		return err
	}
	defer sched.Shutdown()

	log.Info("worker started", "concurrency", concurrency)
	return srv.Run(mux) // handles SIGTERM/SIGINT itself
}
