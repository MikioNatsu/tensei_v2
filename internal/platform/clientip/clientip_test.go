package clientip

import (
	"net/http/httptest"
	"testing"
)

func TestResolve(t *testing.T) {
	cases := []struct{ remote, xff, real, want string }{
		{"203.0.113.9:5000", "1.2.3.4", "", "203.0.113.9"},               // direct client: headers ignored
		{"172.18.0.5:5000", "198.51.100.7", "", "198.51.100.7"},          // via web container
		{"172.18.0.5:5000", "6.6.6.6, 198.51.100.7", "", "198.51.100.7"}, // client-prepended value ignored
		{"127.0.0.1:5000", "198.51.100.7, 10.0.0.2", "", "198.51.100.7"}, // nginx -> next -> api
		{"10.0.0.2:5000", "", "198.51.100.8", "198.51.100.8"},            // X-Real-IP from our proxy
		{"10.0.0.2:5000", "", "", "10.0.0.2"},                            // no headers
		{"[2001:db8::1]:443", "1.2.3.4", "", "2001:db8::1"},              // public IPv6 peer
	}
	// CF-Connecting-IP counts only through our own proxy.
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.2:1"
	r.Header.Set("CF-Connecting-IP", "198.51.100.9")
	r.Header.Set("X-Forwarded-For", "198.51.100.9, 104.16.0.1")
	if got := Resolve(r); got != "198.51.100.9" {
		t.Errorf("cloudflare via proxy: %s", got)
	}
	r.RemoteAddr = "203.0.113.9:1"
	if got := Resolve(r); got != "203.0.113.9" {
		t.Errorf("spoofed CF header from a direct client: %s", got)
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if c.real != "" {
			r.Header.Set("X-Real-IP", c.real)
		}
		if got := Resolve(r); got != c.want {
			t.Errorf("%+v: got %s", c, got)
		}
	}
}

func TestHash(t *testing.T) {
	a, b := Hash("salt", "198.51.100.7"), Hash("salt", "198.51.100.7")
	if a != b || len(a) != 16 {
		t.Fatalf("hash not stable or wrong length: %q %q", a, b)
	}
	if Hash("other", "198.51.100.7") == a {
		t.Fatal("salt ignored")
	}
	if Hash("salt", "") != "" {
		t.Fatal("empty ip must hash to empty")
	}
}
