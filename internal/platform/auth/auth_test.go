package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const secret = "0123456789abcdef0123456789abcdef"

func TestSessionRoundTrip(t *testing.T) {
	m := NewManager(secret, "")
	tok, err := m.IssueSession(42, 777, RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	c, err := m.ParseSession(tok)
	if err != nil {
		t.Fatal(err)
	}
	if c.UserID != 42 || c.TgID != 777 || c.Role != RoleAdmin {
		t.Fatalf("claims %+v", c)
	}
}

func TestSessionRejects(t *testing.T) {
	m := NewManager(secret, "")
	tok, _ := m.IssueSession(1, 1, RoleUser)

	if _, err := NewManager(secret+"x", "").ParseSession(tok); err == nil {
		t.Error("other secret accepted")
	}
	parts := strings.Split(tok, ".")
	if _, err := m.ParseSession(parts[0] + "." + parts[1] + "x." + parts[2]); err == nil {
		t.Error("tampered payload accepted")
	}
	later := NewManager(secret, "")
	later.now = func() time.Time { return time.Now().Add(SessionTTL + time.Hour) }
	if _, err := later.ParseSession(tok); err == nil {
		t.Error("expired token accepted")
	}
	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, Claims{RegisteredClaims: jwt.RegisteredClaims{
		Issuer: issuer, Subject: "1", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).
		SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, err := m.ParseSession(none); err == nil {
		t.Error("alg=none accepted")
	}
	if _, err := NewManager("", "").IssueSession(1, 1, RoleUser); err == nil {
		t.Error("empty secret signed a token")
	}
}

// signWidget builds a Login Widget payload signed like Telegram does.
func signWidget(botToken string, f map[string]string) map[string]string {
	keys := make([]string, 0, len(f))
	for k := range f {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var lines []string
	for _, k := range keys {
		lines = append(lines, k+"="+f[k])
	}
	key := sha256.Sum256([]byte(botToken))
	mac := hmac.New(sha256.New, key[:])
	mac.Write([]byte(strings.Join(lines, "\n")))
	out := map[string]string{"hash": hex.EncodeToString(mac.Sum(nil))}
	for k, v := range f {
		out[k] = v
	}
	return out
}

func TestVerifyTelegramLogin(t *testing.T) {
	const bot = "123:ABC"
	m := NewManager(secret, bot)
	now := time.Now()
	fields := map[string]string{"id": "5005", "first_name": "Mikio", "username": "mikio",
		"auth_date": strconv.FormatInt(now.Unix(), 10)}

	u, err := m.VerifyTelegramLogin(signWidget(bot, fields))
	if err != nil || u.ID != 5005 || u.Username != "mikio" {
		t.Fatalf("valid payload: %v %+v", err, u)
	}

	bad := signWidget(bot, fields)
	bad["first_name"] = "Mallory"
	if _, err := m.VerifyTelegramLogin(bad); !errors.Is(err, ErrTelegramBadHash) {
		t.Errorf("tampered field: %v", err)
	}
	if _, err := m.VerifyTelegramLogin(signWidget("999:other", fields)); !errors.Is(err, ErrTelegramBadHash) {
		t.Errorf("other bot: %v", err)
	}
	old := map[string]string{"id": "5005", "auth_date": strconv.FormatInt(now.Add(-25*time.Hour).Unix(), 10)}
	if _, err := m.VerifyTelegramLogin(signWidget(bot, old)); !errors.Is(err, ErrTelegramExpired) {
		t.Errorf("stale payload: %v", err)
	}
	if _, err := NewManager(secret, "").VerifyTelegramLogin(signWidget("", fields)); !errors.Is(err, ErrTelegramNotConfigured) {
		t.Errorf("no bot token: %v", err)
	}
}

func TestGuestCookie(t *testing.T) {
	m := NewManager(secret, "")
	id, ck := m.NewGuestKey()
	if got, ok := m.VerifyGuestCookie(ck); !ok || got != id {
		t.Fatalf("own cookie refused: %v %q", ok, got)
	}
	id2, _ := m.NewGuestKey()
	if id2 == id {
		t.Fatal("guest ids repeat")
	}
	for _, bad := range []string{"", id, id + ".", "x." + strings.SplitN(ck, ".", 2)[1], ck + "x"} {
		if _, ok := m.VerifyGuestCookie(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, ok := NewManager("other-secret", "").VerifyGuestCookie(ck); ok {
		t.Error("cookie valid under another secret")
	}
}

func TestMiddlewareReadsBearerAndCookies(t *testing.T) {
	m := NewManager(secret, "")
	tok, _ := m.IssueSession(7, 70, RoleUser)
	gid, gck := m.NewGuestKey()

	var seen *Claims
	var seenGuest string
	h := m.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen, seenGuest = User(r.Context()), GuestID(r.Context())
	}))

	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: SessionCookie, Value: tok})
	r.AddCookie(&http.Cookie{Name: GuestCookie, Value: gck})
	h.ServeHTTP(httptest.NewRecorder(), r)
	if seen == nil || seen.UserID != 7 || seenGuest != gid {
		t.Fatalf("cookie: %+v %q", seen, seenGuest)
	}

	r = httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", "Bearer garbage")
	r.AddCookie(&http.Cookie{Name: SessionCookie, Value: tok}) // bad bearer falls back to cookie
	h.ServeHTTP(httptest.NewRecorder(), r)
	if seen == nil || seen.UserID != 7 {
		t.Fatal("fallback to cookie failed")
	}

	r = httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: GuestCookie, Value: "forged.value"})
	h.ServeHTTP(httptest.NewRecorder(), r)
	if seen != nil || seenGuest != "" {
		t.Fatal("anonymous request got an identity")
	}
}

type fakeRoles map[int64]Role

func (f fakeRoles) CurrentRole(_ context.Context, id int64) (Role, bool, error) {
	r, ok := f[id]
	return r, ok, nil
}

func TestRequireRoleUsesFreshRole(t *testing.T) {
	m := NewManager(secret, "")
	// Token says admin, database says user: demotion wins.
	tok, _ := m.IssueSession(1, 1, RoleAdmin)
	src := fakeRoles{1: RoleUser, 2: RoleAdmin}
	h := m.Middleware(RequireRole(src, Role.CanManageCatalog)(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })))

	call := func(token string) int {
		r := httptest.NewRequest("GET", "/", nil)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if c := call(""); c != 401 {
		t.Errorf("anonymous: %d", c)
	}
	if c := call(tok); c != 403 {
		t.Errorf("demoted admin: %d", c)
	}
	admin, _ := m.IssueSession(2, 2, RoleUser)
	if c := call(admin); c != 204 {
		t.Errorf("promoted user: %d", c)
	}
	gone, _ := m.IssueSession(3, 3, RoleOwner)
	if c := call(gone); c != 403 {
		t.Errorf("deleted/banned user: %d", c)
	}
}

func TestRoles(t *testing.T) {
	if !RoleOwner.CanManageMoney() || RoleAdmin.CanManageMoney() {
		t.Error("money is owner-only")
	}
	if !RoleUploader.CanUpload() || RoleModerator.CanUpload() || !RoleAdmin.CanUpload() {
		t.Error("upload rights")
	}
	if !RoleModerator.CanModerate() || RoleUploader.CanModerate() {
		t.Error("moderation rights")
	}
	if RoleUser.IsStaff() || Role("hacker").IsStaff() || Role("hacker").AtLeast(RoleUser) {
		t.Error("unknown/user roles must not be staff")
	}
}

func TestCookiesFor(t *testing.T) {
	if c := CookiesFor("https://ru.tensei.uz"); c.Domain != ".tensei.uz" || !c.Secure {
		t.Errorf("%+v", c)
	}
	if c := CookiesFor("http://localhost:3000"); c.Domain != "" || c.Secure {
		t.Errorf("%+v", c)
	}
}
