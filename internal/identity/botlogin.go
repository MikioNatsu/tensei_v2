package identity

// Website login through the bot, for browsers where the Login Widget does not
// work (in-app browsers, phones without a Telegram session in the browser):
//
//  1. The browser asks for a login: it gets a t.me link carrying a code, and a
//     secret in an httpOnly cookie.
//  2. The user opens the link; the bot shows which browser asked and the user
//     confirms (so a link sent by someone else cannot sign them in elsewhere
//     without them seeing it).
//  3. The browser, polling with its cookie, receives the session once.
//
// Only hashes of the code and the secret are stored.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

var (
	ErrBotLoginNotFound = errors.New("bot login not found")
	ErrBotLoginClosed   = errors.New("bot login expired or already answered")
)

// BotLoginPrefix starts the /start payload of a login link.
const BotLoginPrefix = "login_"

// approvedGrace is how long past its expiry a confirmed login can still be
// taken by the browser (it polls every few seconds, so this is generous).
const approvedGrace = 2 * time.Minute

func token(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// BotLoginStart is a new login: the link to open and the browser's secret.
type BotLoginStart struct {
	URL       string
	Secret    string
	ExpiresAt time.Time
}

// StartBotLogin opens a login request for the browser described by userAgent.
func (s *Service) StartBotLogin(ctx context.Context, botUsername, userAgent, ref string) (BotLoginStart, error) {
	cfg := s.settings.Get(ctx)
	code, secret := token(18), token(24)
	exp := s.now().Add(time.Duration(cfg.BotLoginMinutes) * time.Minute)
	if len(ref) > 32 {
		ref = ""
	}
	if _, err := s.q.InsertBotLogin(ctx, store.InsertBotLoginParams{
		CodeHash: sha(code), PollHash: sha(secret), Device: DeviceOf(userAgent), Ref: ref, ExpiresAt: exp,
	}); err != nil {
		return BotLoginStart{}, err
	}
	return BotLoginStart{
		URL:    "https://t.me/" + botUsername + "?start=" + BotLoginPrefix + code,
		Secret: secret, ExpiresAt: exp,
	}, nil
}

// BotLoginRequest is a login as the bot sees it.
type BotLoginRequest struct {
	ID     int64
	Device string
	Open   bool   // pending and not expired
	Ref    string // referral code the browser arrived with
}

// BotLoginByCode finds the request behind a /start login_ code.
func (s *Service) BotLoginByCode(ctx context.Context, code string) (BotLoginRequest, error) {
	row, err := s.q.GetBotLoginByCode(ctx, sha(code))
	if errors.Is(err, pgx.ErrNoRows) {
		return BotLoginRequest{}, ErrBotLoginNotFound
	}
	if err != nil {
		return BotLoginRequest{}, err
	}
	return BotLoginRequest{ID: row.ID, Device: row.Device, Ref: row.Ref,
		Open: row.Status == "pending" && row.ExpiresAt.After(s.now())}, nil
}

// ApproveBotLogin records that tg confirmed request id in the bot.
func (s *Service) ApproveBotLogin(ctx context.Context, id int64, tg *auth.TelegramUser) error {
	n, err := s.q.ApproveBotLogin(ctx, store.ApproveBotLoginParams{
		ID: id, TgID: &tg.ID, TgUsername: tg.Username, TgFirstName: tg.FirstName, TgLastName: tg.LastName, Now: s.now(),
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrBotLoginClosed
	}
	return nil
}

// DenyBotLogin closes request id: the user said it was not them.
func (s *Service) DenyBotLogin(ctx context.Context, id int64) error {
	_, err := s.q.DenyBotLogin(ctx, id)
	return err
}

// BotLoginPoll is where a browser's login stands.
type BotLoginPoll struct {
	Status string // pending, approved, denied, expired
	Login  LoginResult
}

// PollBotLogin answers the browser holding secret. The first poll after the
// user confirmed signs the browser in, exactly like the Login Widget would.
func (s *Service) PollBotLogin(ctx context.Context, secret, guestKey string) (BotLoginPoll, error) {
	if secret == "" {
		return BotLoginPoll{}, ErrBotLoginNotFound
	}
	row, err := s.q.GetBotLoginByPoll(ctx, sha(secret))
	if errors.Is(err, pgx.ErrNoRows) {
		return BotLoginPoll{}, ErrBotLoginNotFound
	}
	if err != nil {
		return BotLoginPoll{}, err
	}
	switch row.Status {
	case "denied":
		return BotLoginPoll{Status: "denied"}, nil
	case "used":
		return BotLoginPoll{Status: "expired"}, nil
	case "pending":
		if !row.ExpiresAt.After(s.now()) {
			return BotLoginPoll{Status: "expired"}, nil
		}
		return BotLoginPoll{Status: "pending"}, nil
	}
	// Approved: take it once, soon after.
	if s.now().After(row.ExpiresAt.Add(approvedGrace)) {
		return BotLoginPoll{Status: "expired"}, nil
	}
	n, err := s.q.UseBotLogin(ctx, row.ID)
	if err != nil {
		return BotLoginPoll{}, err
	}
	if n == 0 || row.TgID == nil {
		return BotLoginPoll{Status: "expired"}, nil
	}
	res, err := s.LoginTelegram(ctx, &auth.TelegramUser{
		ID: *row.TgID, Username: row.TgUsername, FirstName: row.TgFirstName, LastName: row.TgLastName,
	}, guestKey, row.Ref)
	if err != nil {
		return BotLoginPoll{}, err
	}
	return BotLoginPoll{Status: "approved", Login: res}, nil
}

// DeviceOf names a browser and system from a User-Agent ("Chrome, Android"),
// for the bot's "was this you?" question. The User-Agent itself is not kept.
func DeviceOf(ua string) string {
	l := strings.ToLower(ua)
	pick := func(pairs ...string) string {
		for i := 0; i+1 < len(pairs); i += 2 {
			if strings.Contains(l, pairs[i]) {
				return pairs[i+1]
			}
		}
		return ""
	}
	browser := pick("telegram", "Telegram", "yabrowser", "Yandex", "edg/", "Edge", "opr/", "Opera", "samsungbrowser", "Samsung Internet",
		"firefox", "Firefox", "crios", "Chrome", "chrome", "Chrome", "safari", "Safari")
	system := pick("android", "Android", "iphone", "iOS", "ipad", "iPadOS", "windows", "Windows", "mac os", "macOS", "cros", "ChromeOS", "linux", "Linux")
	switch {
	case browser != "" && system != "":
		return browser + ", " + system
	case browser != "":
		return browser
	case system != "":
		return system
	}
	return ""
}
