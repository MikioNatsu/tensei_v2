// Package identity signs users in with Telegram and tracks anonymous guests.
package identity

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/clientip"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

var ErrBanned = errors.New("account banned")

type Service struct {
	pool     *pgxpool.Pool
	q        *store.Queries
	auth     *auth.Manager
	settings *economy.Settings
	owners   []int64
	ipSalt   string
	log      *slog.Logger
	now      func() time.Time
	onSignup SignupHook
	game     GameSummary
	avatar   GameSummary
	botName  string
}

// SignupHook runs inside the login transaction for a brand-new user; ref is
// the referral code they arrived with ("" for none).
type SignupHook func(ctx context.Context, q store.Querier, userID int64, ref string) error

// GameSummary returns the game state shown in the HUD (level, rank, quests).
type GameSummary func(ctx context.Context, userID int64) (any, error)

type Options struct {
	Pool       *pgxpool.Pool
	Auth       *auth.Manager
	Settings   *economy.Settings
	OwnerTgIDs []int64
	IPHashSalt string
	Log        *slog.Logger
	Now        func() time.Time // tests; defaults to time.Now
	OnSignup   SignupHook
	Game       GameSummary
	Avatar     GameSummary // what the user wears, for the HUD
	// BotUsername is the bot's @username: login links through the bot use it
	// ("" turns that login off).
	BotUsername string
}

func NewService(o Options) *Service {
	now := o.Now
	if now == nil {
		now = time.Now
	}
	return &Service{pool: o.Pool, q: store.New(o.Pool), auth: o.Auth, settings: o.Settings,
		owners: o.OwnerTgIDs, ipSalt: o.IPHashSalt, log: o.Log, now: now, onSignup: o.OnSignup, game: o.Game, avatar: o.Avatar, botName: o.BotUsername}
}

// Client describes the device making a request. Values are raw; they are hashed
// before storage.
type Client struct {
	IP          string
	UserAgent   string
	Fingerprint string // from the web app's X-Tensei-Device header
}

func (s *Service) hashes(c Client) (ip, ua, fp string) {
	return clientip.Hash(s.ipSalt, c.IP), clientip.Hash(s.ipSalt, c.UserAgent), clientip.Hash(s.ipSalt, c.Fingerprint)
}

// LoginResult is a signed-in user and their new session token.
type LoginResult struct {
	User    store.User
	Token   string
	Created bool
}

// LoginTelegram signs in (or registers) a verified Telegram user.
//
// First login: the wallet starts full (max energy) and the signup bonus is added
// on top, both through the ledger with idempotency keys. If the browser had a guest
// cookie, that guest cluster is linked to the user.
func (s *Service) LoginTelegram(ctx context.Context, tg *auth.TelegramUser, guestKey, ref string) (LoginResult, error) {
	cfg := s.settings.Get(ctx)
	now := s.now()
	var res LoginResult
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var username *string
		if tg.Username != "" {
			username = &tg.Username
		}
		row, err := q.UpsertTelegramUser(ctx, store.UpsertTelegramUserParams{
			TgID: tg.ID, Username: username, FirstName: tg.FirstName, LastName: tg.LastName, PhotoUrl: tg.PhotoURL,
		})
		if err != nil {
			return err
		}
		if row.BannedAt != nil {
			return ErrBanned
		}
		res.Created = row.Created

		if slices.Contains(s.owners, tg.ID) && row.Role != string(auth.RoleOwner) {
			if err := q.SetUserRole(ctx, store.SetUserRoleParams{ID: row.ID, Role: string(auth.RoleOwner)}); err != nil {
				return err
			}
			payload, _ := json.Marshal(map[string]string{"from": row.Role, "to": string(auth.RoleOwner), "why": "OWNER_TG_IDS"})
			if err := q.InsertAudit(ctx, store.InsertAuditParams{
				Action: "role.change", TargetType: "user", TargetID: strconv.FormatInt(row.ID, 10), Payload: payload,
			}); err != nil {
				return err
			}
		}

		if err := q.EnsureWallet(ctx, store.EnsureWalletParams{UserID: row.ID, Energy: 0}); err != nil {
			return err
		}
		owner := economy.UserOwner(row.ID)
		id := strconv.FormatInt(row.ID, 10)
		if _, _, err := economy.GrantEnergy(ctx, q, cfg, owner, cfg.MaxUser, now,
			economy.Entry{Reason: "wallet_init", IdemKey: "wallet_init:" + id}); err != nil {
			return err
		}
		if _, _, err := economy.GrantEnergy(ctx, q, cfg, owner, cfg.SignupBonus, now,
			economy.Entry{Reason: "signup_bonus", IdemKey: "signup_bonus:" + id}); err != nil {
			return err
		}

		if row.Created && s.onSignup != nil {
			if err := s.onSignup(ctx, q, row.ID, ref); err != nil {
				return err
			}
		}

		if guestKey != "" {
			if g, err := q.GetGuest(ctx, guestKey); err == nil {
				if err := q.ClaimCluster(ctx, store.ClaimClusterParams{ID: g.ClusterID, UserID: &row.ID}); err != nil {
					return err
				}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}

		res.User, err = q.GetUser(ctx, row.ID)
		return err
	})
	if err != nil {
		return LoginResult{}, err
	}
	res.Token, err = s.auth.IssueSession(res.User.ID, res.User.TgID, auth.Role(res.User.Role))
	return res, err
}

// Guest is a resolved anonymous visitor.
type Guest struct {
	Key       string
	ClusterID int64
	// Cookie is set when a new guest key was issued; the caller must store it.
	Cookie string
}

// ResolveGuest returns the guest for a verified cookie key, or creates one.
// A new guest joins an existing cluster when its device fingerprint matches a
// guest seen in the last 30 days, or its IP and user-agent both match a guest
// seen in the last 24 hours; otherwise it gets a new cluster with guest max energy.
func (s *Service) ResolveGuest(ctx context.Context, cookieKey string, c Client) (Guest, error) {
	ipH, uaH, fpH := s.hashes(c)
	if cookieKey != "" {
		g, err := s.q.GetGuest(ctx, cookieKey)
		if err == nil {
			err = s.q.TouchGuest(ctx, store.TouchGuestParams{Key: g.Key, IpHash: ipH, UaHash: uaH, FpHash: fpH})
			return Guest{Key: g.Key, ClusterID: g.ClusterID}, err
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return Guest{}, err
		}
		// A valid signature for a key we no longer have: issue a fresh one below.
	}

	cluster, err := s.findCluster(ctx, ipH, uaH, fpH)
	if err != nil {
		return Guest{}, err
	}
	if cluster == 0 {
		cfg := s.settings.Get(ctx)
		c, err := s.q.CreateCluster(ctx, store.CreateClusterParams{Energy: int32(cfg.MaxGuest), EnergyAt: s.now()})
		if err != nil {
			return Guest{}, err
		}
		cluster = c.ID
	}
	key, cookie := s.auth.NewGuestKey()
	if err := s.q.CreateGuest(ctx, store.CreateGuestParams{Key: key, ClusterID: cluster, IpHash: ipH, UaHash: uaH, FpHash: fpH}); err != nil {
		return Guest{}, err
	}
	return Guest{Key: key, ClusterID: cluster, Cookie: cookie}, nil
}

func (s *Service) findCluster(ctx context.Context, ipH, uaH, fpH string) (int64, error) {
	if fpH != "" {
		id, err := s.q.FindClusterByFingerprint(ctx, fpH)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
	}
	if ipH != "" && uaH != "" {
		id, err := s.q.FindClusterByIPAndUA(ctx, store.FindClusterByIPAndUAParams{IpHash: ipH, UaHash: uaH})
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
	}
	return 0, nil
}

// GuestCluster returns the cluster of an existing guest key (0 when unknown).
func (s *Service) GuestCluster(ctx context.Context, key string) (int64, error) {
	if key == "" {
		return 0, nil
	}
	g, err := s.q.GetGuest(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return g.ClusterID, err
}
