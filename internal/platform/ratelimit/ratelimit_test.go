package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
)

func TestWritesLimitedPerCaller(t *testing.T) {
	l := New(3, nil)
	now := time.Unix(1_700_000_000, 0)
	l.now = func() time.Time { return now }
	m := auth.NewManager("test-secret", "")
	h := m.Middleware(l.Writes(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	user, _ := m.IssueSession(9, 0, auth.RoleUser)
	admin, _ := m.IssueSession(10, 0, auth.RoleAdmin)

	do := func(method, ip, token string) int {
		r := httptest.NewRequest(method, "/x", nil)
		r.RemoteAddr = ip + ":1234"
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for i := 0; i < 3; i++ {
		if do("POST", "1.1.1.1", "") != 200 {
			t.Fatal("within limit refused")
		}
	}
	if do("POST", "1.1.1.1", "") != 429 {
		t.Fatal("4th write allowed")
	}
	if do("GET", "1.1.1.1", "") != 200 {
		t.Fatal("reads must not be limited")
	}
	if do("POST", "2.2.2.2", "") != 200 {
		t.Fatal("other IP limited")
	}
	for i := 0; i < 3; i++ {
		if do("POST", "1.1.1.1", user) != 200 {
			t.Fatal("user counted by the shared IP")
		}
	}
	if do("DELETE", "3.3.3.3", user) != 429 {
		t.Fatal("user limit not shared across IPs")
	}
	for i := 0; i < 10; i++ {
		if do("POST", "4.4.4.4", admin) != 200 {
			t.Fatal("staff must not be limited")
		}
	}
	now = now.Add(time.Minute)
	if do("POST", "1.1.1.1", "") != 200 {
		t.Fatal("new window not reset")
	}
}
