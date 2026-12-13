package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strings"
)

// guestPrefix keeps guest-key MACs from matching any other signed value.
const guestPrefix = "guest:"

// NewGuestKey returns a random guest id and its signed cookie value ("id.mac").
func (m *Manager) NewGuestKey() (id, cookie string) {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	id = base64.RawURLEncoding.EncodeToString(b)
	return id, id + "." + m.guestMAC(id)
}

// VerifyGuestCookie returns the guest id inside a signed cookie value.
func (m *Manager) VerifyGuestCookie(cookie string) (string, bool) {
	id, mac, ok := strings.Cut(cookie, ".")
	if !ok || id == "" || len(m.secret) == 0 {
		return "", false
	}
	if !hmac.Equal([]byte(mac), []byte(m.guestMAC(id))) {
		return "", false
	}
	return id, true
}

func (m *Manager) guestMAC(id string) string {
	h := hmac.New(sha256.New, m.secret)
	h.Write([]byte(guestPrefix + id))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}
