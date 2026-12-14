// Command bot runs the Telegram bot (long polling). Run exactly one: Telegram
// gives updates to a single poller. Notifications are sent by the worker.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/MikioNatsu/tensei_v2/db"
	"github.com/MikioNatsu/tensei_v2/internal/bot"
	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/identity"
	"github.com/MikioNatsu/tensei_v2/internal/payments"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/config"
	pdb "github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/logx"
	"github.com/MikioNatsu/tensei_v2/internal/platform/telegram"
	"github.com/MikioNatsu/tensei_v2/internal/playback"
	"github.com/MikioNatsu/tensei_v2/internal/progress"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// settingsTTL is how long economy_config is cached.
const settingsTTL = 30 * time.Second

func main() {
	cfg := config.Load()
	log := logx.New(cfg.AppEnv, "bot")
	if err := run(cfg, log); err != nil {
		log.Error("bot stopped", "err", err)
		os.Exit(1)
	}
}

func run(cfg *config.Config, log *slog.Logger) error {
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	if cfg.BotToken == "" {
		return errors.New("BOT_TOKEN is not set")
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

	tg := telegram.New(cfg.BotToken, cfg.BotAPIURL)
	me, err := tg.GetMe(ctx)
	if err != nil {
		return fmt.Errorf("bot token check: %w", err)
	}
	if cfg.BotUsername != "" && cfg.BotUsername != me.Username {
		log.Warn("BOT_USERNAME does not match the token's bot", "token_bot", me.Username)
	}

	settings := economy.NewSettings(store.New(pool), log, settingsTTL)
	game := progress.NewService(progress.Options{Pool: pool, Settings: settings, Log: log})
	ident := identity.NewService(identity.Options{
		Pool: pool, Auth: auth.NewManager(cfg.JWTSecret, cfg.BotToken), Settings: settings,
		OwnerTgIDs: cfg.OwnerTgIDs, IPHashSalt: cfg.IPHashSalt, Log: log, OnSignup: game.OnSignup,
	})
	play := playback.NewService(playback.Options{Pool: pool, Settings: settings, Log: log, OnComplete: game.EpisodeCompleted})
	provider, _ := payments.ProviderFromConfig(cfg, log)
	pay := payments.NewService(payments.Options{Pool: pool, Settings: settings, Provider: provider, Log: log})

	b := bot.New(bot.Options{
		Pool: pool, Settings: settings, TG: tg, Identity: ident, Play: play, Game: game, Pay: pay,
		SiteURL: cfg.SiteURL, Username: me.Username, Log: log,
	})
	if err := b.SetCommands(ctx); err != nil {
		log.Warn("set bot commands", "err", err)
	}
	log.Info("bot polling", "bot", me.Username)
	return b.Run(ctx)
}
