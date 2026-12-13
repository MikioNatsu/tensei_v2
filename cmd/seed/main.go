// Command seed loads sample catalog data into a development database.
// It refuses to run when APP_ENV is production.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/MikioNatsu/tensei_v2/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/config"
	pdb "github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/logx"
)

func main() {
	cfg := config.Load()
	log := logx.New(cfg.AppEnv, "seed")
	if err := run(cfg); err != nil {
		log.Error("seed failed", "err", err)
		os.Exit(1)
	}
	log.Info("seed loaded")
}

func run(cfg *config.Config) error {
	if cfg.IsProduction() {
		return fmt.Errorf("refusing to seed a production database")
	}
	ctx := context.Background()
	pool, err := pdb.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := pdb.Up(ctx, pool, db.Migrations, logx.New(cfg.AppEnv, "seed")); err != nil {
		return err
	}
	_, err = pool.Exec(ctx, db.DevSeed)
	return err
}
