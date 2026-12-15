package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// UserDetail is everything the Users page shows about one account.
type UserDetail struct {
	User          store.User                  `json:"user"`
	Wallet        economy.Balances            `json:"wallet"`
	Energy        economy.State               `json:"energy"`
	Subscription  economy.Status              `json:"subscription"`
	Counts        store.AdminUserCountsRow    `json:"counts"`
	Items         []string                    `json:"items"`
	Studios       []store.AdminUserFandubsRow `json:"studios"`
	Subscriptions []store.Subscription        `json:"subscriptions"`
	Payments      any                         `json:"payments,omitempty"` // owner only: []store.Payment
	Audit         []store.AdminListAuditRow   `json:"audit"`
}

func (s *Service) User(ctx context.Context, a Actor, id int64) (UserDetail, error) {
	u, err := s.q.GetUser(ctx, id)
	if err != nil {
		return UserDetail{}, err
	}
	now := s.now()
	out := UserDetail{User: u}
	if out.Wallet, err = economy.GetBalances(ctx, s.q, id); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	if out.Energy, err = economy.EnergyState(ctx, s.q, s.settings.Get(ctx), economy.UserOwner(id), now); err != nil &&
		!errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	if out.Subscription, err = economy.UserStatus(ctx, s.q, id, now); err != nil {
		return out, err
	}
	if out.Counts, err = s.q.AdminUserCounts(ctx, id); err != nil {
		return out, err
	}
	if out.Items, err = s.q.ListUserItemKeys(ctx, id); err != nil {
		return out, err
	}
	if out.Studios, err = s.q.AdminUserFandubs(ctx, id); err != nil {
		return out, err
	}
	if out.Subscriptions, err = s.q.AdminUserSubscriptions(ctx, id); err != nil {
		return out, err
	}
	if a.Role.CanManageMoney() {
		pays, err := s.q.AdminUserPayments(ctx, id)
		if err != nil {
			return out, err
		}
		if pays == nil {
			pays = []store.Payment{}
		}
		out.Payments = pays
	}
	target := strconv.FormatInt(id, 10)
	tt := "user"
	out.Audit, err = s.q.AdminListAudit(ctx, store.AdminListAuditParams{TargetType: &tt, TargetID: &target, Lim: 20})
	return out, err
}

// outranks: a staff member may act on accounts below their own role; the
// owner on anyone but another owner.
func outranks(a Actor, target auth.Role) bool {
	if a.Role == auth.RoleOwner {
		return target != auth.RoleOwner
	}
	return a.Role.AtLeast(target) && a.Role != target
}

func (s *Service) Ban(ctx context.Context, a Actor, id int64, reason string, ban bool) error {
	reason = strings.TrimSpace(reason)
	if ban && reason == "" {
		return invalid("reason", "required")
	}
	if err := text("reason", reason, false, 300); err != nil {
		return err
	}
	if id == a.ID {
		return ErrForbidden
	}
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		u, err := q.GetUser(ctx, id)
		if err != nil {
			return err
		}
		if !outranks(a, auth.Role(u.Role)) {
			return ErrForbidden
		}
		action := "user.unban"
		if ban {
			action = "user.ban"
			err = q.BanUser(ctx, store.BanUserParams{ID: id, Reason: reason})
		} else {
			err = q.UnbanUser(ctx, id)
		}
		if err != nil {
			return err
		}
		return audit(ctx, q, a, action, "user", id, map[string]string{"reason": reason})
	})
}

// Grant limits per request, so a typo cannot mint a fortune.
var grantLimits = map[economy.Currency]int64{economy.Neon: 100_000, economy.Crystals: 10_000, economy.Shards: 100}

// Grant adds (or, negative, takes) currency with a ledger row naming the
// staff member. Energy can only be granted. Crystals are the owner's.
func (s *Service) Grant(ctx context.Context, a Actor, id int64, currency string, amount int64, note string) (any, error) {
	note = strings.TrimSpace(note)
	if note == "" {
		return nil, invalid("note", "say why")
	}
	if err := text("note", note, false, 300); err != nil {
		return nil, err
	}
	if amount == 0 {
		return nil, invalid("amount", "not zero")
	}
	cur := economy.Currency(currency)
	if cur == economy.Crystals && !a.Role.CanManageMoney() {
		return nil, ErrForbidden
	}
	var out any
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if _, err := q.GetUser(ctx, id); err != nil {
			return err
		}
		actor := a.ID
		en := economy.Entry{Reason: "admin_grant", RefType: "admin", RefID: note, ActorID: &actor}
		switch cur {
		case "energy":
			if amount < 0 || amount > 50 {
				return invalid("amount", "1 to 50 energy")
			}
			st, _, err := economy.GrantEnergy(ctx, q, s.settings.Get(ctx), economy.UserOwner(id), int(amount), s.now(), en)
			if err != nil {
				return err
			}
			out = st
		case economy.Neon, economy.Crystals, economy.Shards:
			if amount > grantLimits[cur] || -amount > grantLimits[cur] {
				return invalid("amount", "at most %d at a time", grantLimits[cur])
			}
			bal, err := economy.Change(ctx, q, id, cur, amount, en)
			if err != nil {
				return err
			}
			out = map[string]int64{"balance": bal}
		default:
			return invalid("currency", "neon, crystal, shard or energy")
		}
		return audit(ctx, q, a, "user.grant", "user", id, map[string]any{"currency": currency, "amount": amount, "note": note})
	})
	return out, err
}

// GrantSubscription adds days of Premium or VIP (owner).
func (s *Service) GrantSubscription(ctx context.Context, a Actor, id int64, tier string, days int, note string) (economy.Applied, error) {
	t, ok := economy.ParseTier(tier)
	if !ok || !t.Unlimited() {
		return economy.Applied{}, invalid("tier", "premium or vip")
	}
	if days < 1 || days > 366 {
		return economy.Applied{}, invalid("days", "1 to 366")
	}
	if strings.TrimSpace(note) == "" {
		return economy.Applied{}, invalid("note", "say why")
	}
	var out economy.Applied
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if _, err := q.GetUser(ctx, id); err != nil {
			return err
		}
		actor := a.ID
		var err error
		out, err = economy.ApplySubscription(ctx, q, s.settings.Get(ctx), id, economy.SubGrant{
			Tier: t, Days: days, Source: "admin", ActorID: &actor,
		}, s.now())
		if err != nil {
			return err
		}
		return audit(ctx, q, a, "user.subscription", "user", id, map[string]any{"tier": tier, "days": days, "note": note})
	})
	return out, err
}

// SetRole changes a staff role (owner). Owners come from configuration and
// are never assigned or removed here.
func (s *Service) SetRole(ctx context.Context, a Actor, id int64, role string) error {
	r := auth.Role(role)
	if !r.Valid() || r == auth.RoleOwner {
		return invalid("role", "user, uploader, moderator or admin")
	}
	if id == a.ID {
		return ErrForbidden
	}
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		u, err := q.GetUser(ctx, id)
		if err != nil {
			return err
		}
		if auth.Role(u.Role) == auth.RoleOwner {
			return ErrForbidden
		}
		if err := q.SetUserRole(ctx, store.SetUserRoleParams{ID: id, Role: role}); err != nil {
			return err
		}
		return audit(ctx, q, a, "user.role", "user", id, map[string]string{"from": u.Role, "to": role})
	})
}

func (s *Service) GrantItem(ctx context.Context, a Actor, id int64, key string) error {
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if _, err := q.GetUser(ctx, id); err != nil {
			return err
		}
		it, err := q.GetItemByKey(ctx, key)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid("key", "no such item")
		} else if err != nil {
			return err
		}
		if _, err := q.GrantItem(ctx, store.GrantItemParams{UserID: id, ItemID: it.ID, AcquiredVia: "admin"}); errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: the user already owns it", ErrConflict)
		} else if err != nil {
			return err
		}
		return audit(ctx, q, a, "user.item", "user", id, map[string]string{"item": key})
	})
}

// resolveUser finds an account by "@username", a users.id, or "tg:<telegram id>".
func (s *Service) resolveUser(ctx context.Context, ref string) (store.User, error) {
	ref = strings.TrimSpace(ref)
	switch {
	case strings.HasPrefix(ref, "@"):
		return s.q.GetUserByUsername(ctx, strings.TrimPrefix(ref, "@"))
	case strings.HasPrefix(ref, "tg:"):
		n, err := strconv.ParseInt(strings.TrimPrefix(ref, "tg:"), 10, 64)
		if err != nil {
			return store.User{}, invalid("user", "a Telegram id after tg:")
		}
		return s.q.GetUserByTgID(ctx, n)
	default:
		n, err := strconv.ParseInt(ref, 10, 64)
		if err != nil || n <= 0 {
			return store.User{}, invalid("user", "@username, user id or tg:<id>")
		}
		return s.q.GetUser(ctx, n)
	}
}

// ---------------------------------------------------------------- handlers

func (h *Handlers) searchUsers(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 30, 1, 100)
	page := queryInt(r, "page", 1, 1, 10000)
	q := optStr(r, "q")
	if q != nil {
		v := strings.TrimSpace(*q)
		q = &v
	}
	rows, err := h.svc.q.AdminSearchUsers(r.Context(), store.AdminSearchUsersParams{
		Q: q, Role: optStr(r, "role"), Banned: r.URL.Query().Get("banned") == "1",
		Lim: int32(limit), Off: int32((page - 1) * limit),
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	var total int64
	if len(rows) > 0 {
		total = rows[0].Total
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows, "total": total, "page": page, "limit": limit})
}

func (h *Handlers) getUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	out, err := h.svc.User(r.Context(), h.actor(r), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handlers) userLedger(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	rows, err := h.svc.q.ListLedger(r.Context(), store.ListLedgerParams{
		UserID: &id, BeforeID: before, Lim: int32(queryInt(r, "limit", 50, 1, 200)),
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}

func (h *Handlers) banUser(w http.ResponseWriter, r *http.Request)   { h.setBan(w, r, true) }
func (h *Handlers) unbanUser(w http.ResponseWriter, r *http.Request) { h.setBan(w, r, false) }

func (h *Handlers) setBan(w http.ResponseWriter, r *http.Request, ban bool) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if ban && !decode(w, r, &in) {
		return
	}
	if err := h.svc.Ban(r.Context(), h.actor(r), id, in.Reason, ban); err != nil {
		h.fail(w, err)
		return
	}
	h.getUser(w, r)
}

func (h *Handlers) grant(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	var in struct {
		Currency string `json:"currency"`
		Amount   int64  `json:"amount"`
		Note     string `json:"note"`
	}
	if !decode(w, r, &in) {
		return
	}
	out, err := h.svc.Grant(r.Context(), h.actor(r), id, in.Currency, in.Amount, in.Note)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handlers) grantSubscription(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	var in struct {
		Tier string `json:"tier"`
		Days int    `json:"days"`
		Note string `json:"note"`
	}
	if !decode(w, r, &in) {
		return
	}
	out, err := h.svc.GrantSubscription(r.Context(), h.actor(r), id, in.Tier, in.Days, in.Note)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handlers) setRole(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	var in struct {
		Role string `json:"role"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := h.svc.SetRole(r.Context(), h.actor(r), id, in.Role); err != nil {
		h.fail(w, err)
		return
	}
	h.getUser(w, r)
}

func (h *Handlers) grantItem(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	var in struct {
		Key string `json:"key"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := h.svc.GrantItem(r.Context(), h.actor(r), id, in.Key); err != nil {
		h.fail(w, err)
		return
	}
	h.getUser(w, r)
}
