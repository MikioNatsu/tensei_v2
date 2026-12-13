// Command worker runs background jobs (HLS transcode, notifications, payouts...).
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/hibiken/asynq"

	"github.com/MikioNatsu/tensei_v2/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/config"
	pdb "github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/logx"
	"github.com/MikioNatsu/tensei_v2/internal/platform/queue"
)

const concurrency = 10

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
	// Job handlers are registered here as modules land (phase 1+).

	log.Info("worker started", "concurrency", concurrency)
	return srv.Run(mux) // handles SIGTERM/SIGINT itself
}
