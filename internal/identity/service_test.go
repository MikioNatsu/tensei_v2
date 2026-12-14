package identity_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/identity"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db/dbtest"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

const ownerTg = 900_000_001

type env struct {
	pool *pgxpool.Pool
	q    *store.Queries
	svc  *identity.Service
	cfg  economy.Config
	now  time.Time
}

func setup(t *testing.T) *env {
	pool := dbtest.Fresh(t, "identity")
	settings := economy.NewSettings(store.New(pool), quiet, time.Minute)
	e := &env{pool: pool, q: store.New(pool), now: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
	e.svc = identity.NewService(identity.Options{
		Pool: pool, Auth: auth.NewManager("test-secret-test-secret-test-secret", "bot-token"), Settings: settings,
		OwnerTgIDs: []int64{ownerTg}, IPHashSalt: "salt", Log: quiet, Now: func() time.Time { return e.now },
	})
	e.cfg = settings.Get(context.Background())
	return e
}

func tgUser(id int64) *auth.TelegramUser {
	return &auth.TelegramUser{ID: id, FirstName: "Hunter", Username: "hunter" + string(rune('a'+id%26))}
}

func TestLoginStartsWithFullBarPlusBonusOnce(t *testing.T) {
	e := setup(t)
	ctx := context.Background()

	res, err := e.svc.LoginTelegram(ctx, tgUser(1001), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Created || res.Token == "" || res.User.Role != "user" {
		t.Fatalf("first login: %+v", res)
	}
	want := e.cfg.MaxUser + e.cfg.SignupBonus
	st, err := economy.EnergyState(ctx, e.q, e.cfg, economy.UserOwner(res.User.ID), e.now)
	if err != nil {
		t.Fatal(err)
	}
	if st.Current != want {
		t.Fatalf("energy after signup = %d, want %d", st.Current, want)
	}

	// Logging in again grants nothing more.
	again, err := e.svc.LoginTelegram(ctx, tgUser(1001), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if again.Created || again.User.ID != res.User.ID {
		t.Fatalf("second login: %+v", again)
	}
	st, _ = economy.EnergyState(ctx, e.q, e.cfg, economy.UserOwner(res.User.ID), e.now)
	if st.Current != want {
		t.Fatalf("energy after re-login = %d, want %d", st.Current, want)
	}
	var rows int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM ledger WHERE user_id = $1`, res.User.ID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 2 {
		t.Fatalf("ledger rows = %d, want 2 (wallet_init + signup_bonus)", rows)
	}
}

func TestOwnerPromotedAndAudited(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	res, err := e.svc.LoginTelegram(ctx, tgUser(ownerTg), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.User.Role != "owner" {
		t.Fatalf("role = %q, want owner", res.User.Role)
	}
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'role.change'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("audit rows = %d, want 1", n)
	}
	// Already owner: no second audit row.
	if _, err := e.svc.LoginTelegram(ctx, tgUser(ownerTg), "", ""); err != nil {
		t.Fatal(err)
	}
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'role.change'`).Scan(&n)
	if n != 1 {
		t.Fatalf("audit rows after re-login = %d, want 1", n)
	}
}

func TestBannedUserCannotLogIn(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	res, err := e.svc.LoginTelegram(ctx, tgUser(1002), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE users SET banned_at = now() WHERE id = $1`, res.User.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.LoginTelegram(ctx, tgUser(1002), "", ""); err != identity.ErrBanned {
		t.Fatalf("err = %v, want ErrBanned", err)
	}
}

func TestGuestClustering(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	phone := identity.Client{IP: "10.0.0.1", UserAgent: "PhoneBrowser/1", Fingerprint: "fp-phone"}

	g1, err := e.svc.ResolveGuest(ctx, "", phone)
	if err != nil {
		t.Fatal(err)
	}
	if g1.Cookie == "" || g1.ClusterID == 0 {
		t.Fatalf("new guest: %+v", g1)
	}
	st, _ := economy.EnergyState(ctx, e.q, e.cfg, economy.GuestOwner(g1.ClusterID), e.now)
	if st.Current != e.cfg.MaxGuest {
		t.Fatalf("guest energy = %d, want %d", st.Current, e.cfg.MaxGuest)
	}

	// Same cookie: same guest, no new cookie.
	same, err := e.svc.ResolveGuest(ctx, g1.Key, phone)
	if err != nil {
		t.Fatal(err)
	}
	if same.Key != g1.Key || same.Cookie != "" {
		t.Fatalf("cookie guest: %+v", same)
	}

	// Cleared cookies, same device fingerprint: joins the cluster (no fresh energy).
	incog, _ := e.svc.ResolveGuest(ctx, "", identity.Client{IP: "10.9.9.9", UserAgent: "Other/2", Fingerprint: "fp-phone"})
	if incog.ClusterID != g1.ClusterID {
		t.Fatalf("fingerprint match: cluster %d, want %d", incog.ClusterID, g1.ClusterID)
	}

	// No fingerprint, same IP and user-agent: joins too.
	nofp, _ := e.svc.ResolveGuest(ctx, "", identity.Client{IP: "10.0.0.1", UserAgent: "PhoneBrowser/1"})
	if nofp.ClusterID != g1.ClusterID {
		t.Fatalf("ip+ua match: cluster %d, want %d", nofp.ClusterID, g1.ClusterID)
	}

	// Same IP only (CGNAT neighbour with another browser): a separate cluster.
	other, _ := e.svc.ResolveGuest(ctx, "", identity.Client{IP: "10.0.0.1", UserAgent: "Laptop/3", Fingerprint: "fp-laptop"})
	if other.ClusterID == g1.ClusterID {
		t.Fatal("IP alone must not merge guests")
	}
}

func TestLoginClaimsGuestCluster(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	g, err := e.svc.ResolveGuest(ctx, "", identity.Client{IP: "10.0.0.2", UserAgent: "UA", Fingerprint: "fp"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.svc.LoginTelegram(ctx, tgUser(1003), g.Key, "")
	if err != nil {
		t.Fatal(err)
	}
	c, err := e.q.GetCluster(ctx, g.ClusterID)
	if err != nil {
		t.Fatal(err)
	}
	if c.UserID == nil || *c.UserID != res.User.ID {
		t.Fatalf("cluster user = %v, want %d", c.UserID, res.User.ID)
	}
	// A second account logging in from the same guest does not steal the claim.
	res2, err := e.svc.LoginTelegram(ctx, tgUser(1004), g.Key, "")
	if err != nil {
		t.Fatal(err)
	}
	c, _ = e.q.GetCluster(ctx, g.ClusterID)
	if *c.UserID != res.User.ID || res2.User.ID == res.User.ID {
		t.Fatalf("claim moved to %d", *c.UserID)
	}
}
