// Package auth handles sessions (HS256 JWT in an httpOnly cookie or a bearer
// header), Telegram Login Widget verification and signed guest keys.
package auth

import (
	"errors"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// SessionTTL is how long a login lasts.
const SessionTTL = 90 * 24 * time.Hour

const issuer = "tensei"

// Claims identify a signed-in user. Role in the token is a hint for the UI;
// guards that matter re-read the role from the database (see RequireRole).
type Claims struct {
	UserID int64 `json:"-"`
	TgID   int64 `json:"tg"`
	Role   Role  `json:"role"`
	jwt.RegisteredClaims
}

// Manager signs and verifies sessions and guest keys.
type Manager struct {
	secret   []byte
	botToken string
	now      func() time.Time
}

func NewManager(secret, botToken string) *Manager {
	return &Manager{secret: []byte(secret), botToken: botToken, now: time.Now}
}

// IssueSession returns a signed session token for the user.
func (m *Manager) IssueSession(userID, tgID int64, role Role) (string, error) {
	if len(m.secret) == 0 {
		return "", errors.New("auth: empty secret")
	}
	now := m.now()
	c := Claims{
		TgID: tgID,
		Role: role,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			Subject:   strconv.FormatInt(userID, 10),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(SessionTTL)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(m.secret)
}

// ParseSession verifies a token and returns its claims.
func (m *Manager) ParseSession(token string) (*Claims, error) {
	if len(m.secret) == 0 {
		return nil, errors.New("auth: empty secret")
	}
	var c Claims
	_, err := jwt.ParseWithClaims(token, &c, func(*jwt.Token) (any, error) { return m.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(issuer),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(m.now),
	)
	if err != nil {
		return nil, err
	}
	id, err := strconv.ParseInt(c.Subject, 10, 64)
	if err != nil || id <= 0 {
		return nil, errors.New("auth: bad subject")
	}
	c.UserID = id
	return &c, nil
}
