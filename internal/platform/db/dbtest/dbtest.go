// Package dbtest gives integration tests a freshly migrated database.
//
// TENSEI_TEST_DB points at a server and a base database whose name contains
// "test". Each caller gets its own database named <base>_<suffix>, dropped and
// recreated, so test packages running in parallel never share one.
package dbtest

import (
	"context"
	"io"
	"log/slog"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/db"
	pdb "github.com/MikioNatsu/tensei_v2/internal/platform/db"
)

var suffixRe = regexp.MustCompile(`^[a-z0-9_]{1,30}$`)

// Fresh returns a pool on a new, fully migrated database. It skips the test
// when TENSEI_TEST_DB is unset. suffix must be unique per test package.
func Fresh(t testing.TB, suffix string) *pgxpool.Pool {
	t.Helper()
	base := os.Getenv("TENSEI_TEST_DB")
	if base == "" {
		t.Skip("TENSEI_TEST_DB not set")
	}
	if !suffixRe.MatchString(suffix) {
		t.Fatalf("dbtest: bad suffix %q", suffix)
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	baseName := strings.TrimPrefix(u.Path, "/")
	if !strings.Contains(baseName, "test") {
		t.Fatalf("dbtest: refusing database %q: name must contain \"test\"", baseName)
	}
	name := baseName + "_" + suffix

	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	ident := pgx.Identifier{name}.Sanitize()
	for _, stmt := range []string{"DROP DATABASE IF EXISTS " + ident + " WITH (FORCE)", "CREATE DATABASE " + ident} {
		if _, err := admin.Exec(ctx, stmt); err != nil {
			_ = admin.Close(ctx)
			t.Fatal(err)
		}
	}
	_ = admin.Close(ctx)

	u.Path = "/" + name
	pool, err := pdb.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := pdb.Up(ctx, pool, db.Migrations, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	return pool
}
