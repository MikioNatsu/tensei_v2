package db

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// migrateLockID is the pg_advisory_lock key held while migrating, so an api and a
// worker starting together never apply the same file twice.
const migrateLockID = 7_310_402_026

// Migration is one NNNNNN_name.{up,down}.sql pair.
type Migration struct {
	Version string // "000001_identity"
	Up      string
	Down    string
}

// Load reads migrations/*.sql from fsys, sorted by version.
func Load(fsys fs.FS) ([]Migration, error) {
	files, err := fs.Glob(fsys, "migrations/*.sql")
	if err != nil {
		return nil, err
	}
	byVersion := map[string]*Migration{}
	for _, f := range files {
		name := path.Base(f)
		var version, kind string
		switch {
		case strings.HasSuffix(name, ".up.sql"):
			version, kind = strings.TrimSuffix(name, ".up.sql"), "up"
		case strings.HasSuffix(name, ".down.sql"):
			version, kind = strings.TrimSuffix(name, ".down.sql"), "down"
		default:
			return nil, fmt.Errorf("migration %s: name must end in .up.sql or .down.sql", name)
		}
		body, err := fs.ReadFile(fsys, f)
		if err != nil {
			return nil, err
		}
		m := byVersion[version]
		if m == nil {
			m = &Migration{Version: version}
			byVersion[version] = m
		}
		if kind == "up" {
			m.Up = string(body)
		} else {
			m.Down = string(body)
		}
	}
	out := make([]Migration, 0, len(byVersion))
	for _, m := range byVersion {
		if m.Up == "" || m.Down == "" {
			return nil, fmt.Errorf("migration %s: needs both .up.sql and .down.sql", m.Version)
		}
		out = append(out, *m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

// Applied returns the versions recorded in schema_migrations.
func Applied(ctx context.Context, conn querier) (map[string]bool, error) {
	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version text PRIMARY KEY,
		applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return nil, fmt.Errorf("schema_migrations: %w", err)
	}
	rows, err := conn.Query(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	versions, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	done := make(map[string]bool, len(versions))
	for _, v := range versions {
		done[v] = true
	}
	return done, nil
}

// querier is satisfied by *pgxpool.Pool and *pgxpool.Conn.
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Up applies every pending migration, each in its own transaction.
func Up(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS, log *slog.Logger) error {
	migs, err := Load(fsys)
	if err != nil {
		return err
	}
	return withLock(ctx, pool, func(conn *pgxpool.Conn) error {
		done, err := Applied(ctx, conn)
		if err != nil {
			return err
		}
		for _, m := range migs {
			if done[m.Version] {
				continue
			}
			if err := apply(ctx, conn, m.Up, `INSERT INTO schema_migrations (version) VALUES ($1)`, m.Version); err != nil {
				return fmt.Errorf("migration %s up: %w", m.Version, err)
			}
			log.Info("migration applied", "version", m.Version)
		}
		return nil
	})
}

// Down reverts the last n applied migrations, newest first.
func Down(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS, n int, log *slog.Logger) error {
	migs, err := Load(fsys)
	if err != nil {
		return err
	}
	return withLock(ctx, pool, func(conn *pgxpool.Conn) error {
		done, err := Applied(ctx, conn)
		if err != nil {
			return err
		}
		for i := len(migs) - 1; i >= 0 && n > 0; i-- {
			m := migs[i]
			if !done[m.Version] {
				continue
			}
			if err := apply(ctx, conn, m.Down, `DELETE FROM schema_migrations WHERE version = $1`, m.Version); err != nil {
				return fmt.Errorf("migration %s down: %w", m.Version, err)
			}
			log.Info("migration reverted", "version", m.Version)
			n--
		}
		return nil
	})
}

func apply(ctx context.Context, conn *pgxpool.Conn, body, record, version string) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, body); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, record, version); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func withLock(ctx context.Context, pool *pgxpool.Pool, fn func(*pgxpool.Conn) error) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrateLockID); err != nil {
		return fmt.Errorf("migration lock: %w", err)
	}
	defer func() { _, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, migrateLockID) }()
	return fn(conn)
}
