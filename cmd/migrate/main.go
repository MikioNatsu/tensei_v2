// Command migrate manages the database schema.
//
//	migrate up          apply pending migrations
//	migrate down [N]    revert the last N (default 1)
//	migrate status      list migrations and whether each is applied
package main

import (
	"context"
	"fmt"
	"os"
	"strconv"

	"github.com/MikioNatsu/tensei_v2/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/config"
	pdb "github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/logx"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: migrate up | down [N] | status")
	}
	cfg := config.Load()
	log := logx.New(cfg.AppEnv, "migrate")
	ctx := context.Background()
	pool, err := pdb.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	switch args[0] {
	case "up":
		return pdb.Up(ctx, pool, db.Migrations, log)
	case "down":
		n := 1
		if len(args) > 1 {
			if n, err = strconv.Atoi(args[1]); err != nil || n < 1 {
				return fmt.Errorf("down: N must be a positive number")
			}
		}
		return pdb.Down(ctx, pool, db.Migrations, n, log)
	case "status":
		migs, err := pdb.Load(db.Migrations)
		if err != nil {
			return err
		}
		done, err := pdb.Applied(ctx, pool)
		if err != nil {
			return err
		}
		for _, m := range migs {
			mark := "pending"
			if done[m.Version] {
				mark = "applied"
			}
			fmt.Printf("%-8s %s\n", mark, m.Version)
		}
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}
