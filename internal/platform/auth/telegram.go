package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"
)

// TelegramMaxAge is how old a Login Widget payload may be.
const TelegramMaxAge = 24 * time.Hour

// TelegramUser is the verified Login Widget payload.
type TelegramUser struct {
	ID        int64
	Username  string
	FirstName string
	LastName  string
	PhotoURL  string
	AuthDate  time.Time
}

var (
	ErrTelegramNotConfigured = errors.New("telegram login is not configured")
	ErrTelegramBadHash       = errors.New("telegram signature mismatch")
	ErrTelegramExpired       = errors.New("telegram login expired")
)

// VerifyTelegramLogin checks fields sent by the Telegram Login Widget
// (id, first_name, last_name, username, photo_url, auth_date, hash).
// See https://core.telegram.org/widgets/login#checking-authorization.
func (m *Manager) VerifyTelegramLogin(fields map[string]string) (*TelegramUser, error) {
	if m.botToken == "" {
		return nil, ErrTelegramNotConfigured
	}
	hash := strings.ToLower(fields["hash"])
	if hash == "" {
		return nil, ErrTelegramBadHash
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		if k != "hash" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	lines := make([]string, len(keys))
	for i, k := range keys {
		lines[i] = k + "=" + fields[k]
	}
	secret := sha256.Sum256([]byte(m.botToken))
	mac := hmac.New(sha256.New, secret[:])
	mac.Write([]byte(strings.Join(lines, "\n")))
	if !hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(hash)) {
		return nil, ErrTelegramBadHash
	}

	ts, err := strconv.ParseInt(fields["auth_date"], 10, 64)
	if err != nil {
		return nil, ErrTelegramExpired
	}
	authDate := time.Unix(ts, 0)
	if age := m.now().Sub(authDate); age > TelegramMaxAge || age < -5*time.Minute {
		return nil, ErrTelegramExpired
	}
	id, err := strconv.ParseInt(fields["id"], 10, 64)
	if err != nil || id <= 0 {
		return nil, ErrTelegramBadHash
	}
	return &TelegramUser{
		ID:        id,
		Username:  fields["username"],
		FirstName: fields["first_name"],
		LastName:  fields["last_name"],
		PhotoURL:  fields["photo_url"],
		AuthDate:  authDate,
	}, nil
}
