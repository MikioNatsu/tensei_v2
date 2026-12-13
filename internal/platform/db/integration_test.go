package db_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/db"
	pdb "github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// freshDB connects to TENSEI_TEST_DB and wipes its public schema. The database
// name must contain "test" so this can never run against a real database.
func freshDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TENSEI_TEST_DB")
	if url == "" {
		t.Skip("TENSEI_TEST_DB not set")
	}
	ctx := context.Background()
	pool, err := pdb.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var name string
	if err := pool.QueryRow(ctx, `SELECT current_database()`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(name, "test") {
		t.Fatalf("refusing to wipe database %q: name must contain \"test\"", name)
	}
	if _, err := pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestMigrationsUpDownUp(t *testing.T) {
	pool := freshDB(t)
	ctx := context.Background()

	// Two processes migrating at once must not collide (advisory lock).
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) { defer wg.Done(); errs[i] = pdb.Up(ctx, pool, db.Migrations, quiet) }(i)
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	if err := pdb.Up(ctx, pool, db.Migrations, quiet); err != nil {
		t.Fatalf("second up not idempotent: %v", err)
	}

	migs, _ := pdb.Load(db.Migrations)
	if err := pdb.Down(ctx, pool, db.Migrations, len(migs), quiet); err != nil {
		t.Fatalf("down all: %v", err)
	}
	var tables int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = 'public' AND table_name <> 'schema_migrations'`).Scan(&tables)
	if tables != 0 {
		t.Fatalf("%d tables left after down", tables)
	}
	if err := pdb.Up(ctx, pool, db.Migrations, quiet); err != nil {
		t.Fatalf("up after down: %v", err)
	}
}

func TestStoreQueries(t *testing.T) {
	pool := freshDB(t)
	ctx := context.Background()
	if err := pdb.Up(ctx, pool, db.Migrations, quiet); err != nil {
		t.Fatal(err)
	}
	q := store.New(pool)

	name := "mikio"
	u, err := q.UpsertTelegramUser(ctx, store.UpsertTelegramUserParams{TgID: 5005, Username: &name, FirstName: "Mikio"})
	if err != nil || !u.Created || u.Role != "user" || u.Lang != "uz" {
		t.Fatalf("first login: %v %+v", err, u)
	}
	again, err := q.UpsertTelegramUser(ctx, store.UpsertTelegramUserParams{TgID: 5005, FirstName: "Mikio N"})
	if err != nil || again.Created || again.ID != u.ID || again.FirstName != "Mikio N" || again.Username != nil {
		t.Fatalf("second login: %v %+v", err, again)
	}

	roles := store.Roles{Q: q}
	if role, active, err := roles.CurrentRole(ctx, u.ID); err != nil || role != "user" || !active {
		t.Fatalf("role: %v %v %v", role, active, err)
	}
	if _, active, err := roles.CurrentRole(ctx, 999999); err != nil || active {
		t.Fatalf("missing user must be inactive without error: %v %v", active, err)
	}
	if err := q.SetUserRole(ctx, store.SetUserRoleParams{ID: u.ID, Role: "hacker"}); err == nil {
		t.Fatal("unknown role accepted by the CHECK constraint")
	}

	// Wallet + ledger invariants.
	if err := q.EnsureWallet(ctx, store.EnsureWalletParams{UserID: u.ID, Energy: 8}); err != nil {
		t.Fatal(err)
	}
	if err := q.EnsureWallet(ctx, store.EnsureWalletParams{UserID: u.ID, Energy: 0}); err != nil {
		t.Fatal(err)
	}
	if w, err := q.GetWallet(ctx, u.ID); err != nil || w.Energy != 8 {
		t.Fatalf("EnsureWallet must not overwrite: %v %+v", err, w)
	}
	if _, err := pool.Exec(ctx, `UPDATE wallets SET neon = -1 WHERE user_id = $1`, u.ID); err == nil {
		t.Fatal("negative balance accepted")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO ledger (currency, delta, balance_after, reason) VALUES ('neon', 5, 5, 'x')`); err == nil {
		t.Fatal("ledger row without owner accepted")
	}
	ins := `INSERT INTO ledger (user_id, currency, delta, balance_after, reason, idem_key) VALUES ($1, 'neon', 5, 5, 'quest', 'q:1')`
	if _, err := pool.Exec(ctx, ins, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, ins, u.ID); err == nil {
		t.Fatal("duplicate idem_key accepted")
	}

	// Economy config: seeded, editable, logged.
	cfgs, err := q.ListEconomyConfig(ctx)
	if err != nil || len(cfgs) < 25 {
		t.Fatalf("seeded config: %v, %d rows", err, len(cfgs))
	}
	for _, c := range cfgs {
		if !json.Valid(c.Value) {
			t.Errorf("config %s is not valid JSON", c.Key)
		}
	}
	if _, err := q.SetEconomyConfig(ctx, store.SetEconomyConfigParams{ConfigKey: "energy.max_user", Value: json.RawMessage(`10`), ActorID: &u.ID}); err != nil {
		t.Fatal(err)
	}
	var oldV, newV string
	if err := pool.QueryRow(ctx, `SELECT old_value::text, new_value::text FROM economy_config_log WHERE key = 'energy.max_user'`).Scan(&oldV, &newV); err != nil || oldV != "8" || newV != "10" {
		t.Fatalf("config log: %v %s -> %s", err, oldV, newV)
	}
	if _, err := q.SetEconomyConfig(ctx, store.SetEconomyConfigParams{ConfigKey: "no.such.key", Value: json.RawMessage(`1`)}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("unknown key: %v", err)
	}
}

func TestInTxRollsBack(t *testing.T) {
	pool := freshDB(t)
	ctx := context.Background()
	if err := pdb.Up(ctx, pool, db.Migrations, quiet); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	err := pdb.InTx(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO users (tg_id) VALUES (1)`); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n)
	if n != 0 {
		t.Fatal("transaction not rolled back")
	}
}
