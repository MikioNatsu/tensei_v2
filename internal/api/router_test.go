package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/ratelimit"
)

func newTestRouter(checks map[string]Pinger) *httptest.Server {
	h := NewRouter(Deps{
		Log:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Auth:        auth.NewManager("test-secret-test-secret-test-secret", ""),
		Limiter:     ratelimit.New(0, nil),
		CORSOrigins: []string{"http://localhost:3000"},
		AppEnv:      "test",
		Checks:      checks,
	})
	return httptest.NewServer(h)
}

func get(t *testing.T, url string) (int, map[string]any) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var body map[string]any
	_ = json.NewDecoder(res.Body).Decode(&body)
	return res.StatusCode, body
}

func TestHealthAndMeta(t *testing.T) {
	srv := newTestRouter(nil)
	defer srv.Close()
	if code, body := get(t, srv.URL+"/healthz"); code != 200 || body["status"] != "ok" {
		t.Fatalf("healthz %d %v", code, body)
	}
	if code, body := get(t, srv.URL+"/api/v1/meta"); code != 200 || body["env"] != "test" {
		t.Fatalf("meta %d %v", code, body)
	}
	code, body := get(t, srv.URL+"/nope")
	if errObj, _ := body["error"].(map[string]any); code != 404 || errObj["code"] != "not_found" {
		t.Fatalf("404 %d %v", code, body)
	}
}

func TestReadyz(t *testing.T) {
	ok := PingFunc(func(context.Context) error { return nil })
	bad := PingFunc(func(context.Context) error { return errors.New("down") })

	srv := newTestRouter(map[string]Pinger{"postgres": ok, "redis": ok})
	if code, _ := get(t, srv.URL+"/readyz"); code != 200 {
		t.Fatalf("all up: %d", code)
	}
	srv.Close()

	srv = newTestRouter(map[string]Pinger{"postgres": ok, "redis": bad})
	defer srv.Close()
	code, body := get(t, srv.URL+"/readyz")
	if code != 503 || body["redis"] != "down" || body["postgres"] != "ok" {
		t.Fatalf("redis down: %d %v", code, body)
	}
}
