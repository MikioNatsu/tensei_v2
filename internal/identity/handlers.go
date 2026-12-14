package identity

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// DeviceHeader carries the web app's device fingerprint (hashed before storage).
const DeviceHeader = "X-Tensei-Device"

type Handlers struct {
	svc     *Service
	cookies auth.Cookies
}

func NewHandlers(svc *Service, cookies auth.Cookies) *Handlers {
	return &Handlers{svc: svc, cookies: cookies}
}

// Mount registers the routes under /api/v1.
func (h *Handlers) Mount(r chi.Router) {
	r.Post("/auth/telegram", h.loginTelegram)
	r.Post("/auth/bot", h.startBotLogin)
	r.Get("/auth/bot", h.pollBotLogin)
	r.Post("/auth/logout", h.logout)
	r.Get("/me", h.me)
	r.Post("/guest", h.guest)
}

// ClientOf extracts the device description from a request.
func ClientOf(r *http.Request) Client {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	return Client{IP: ip, UserAgent: r.UserAgent(), Fingerprint: r.Header.Get(DeviceHeader)}
}

// Viewer returns whose energy a request uses: the signed-in user, else the guest.
// With create, a missing guest is created and its cookie set on w; without it a
// visitor with no guest cookie gets the zero Owner.
func (h *Handlers) Viewer(w http.ResponseWriter, r *http.Request, create bool) (economy.Owner, error) {
	if c := auth.User(r.Context()); c != nil {
		return economy.UserOwner(c.UserID), nil
	}
	key := auth.GuestID(r.Context())
	if !create {
		id, err := h.svc.GuestCluster(r.Context(), key)
		if err != nil || id == 0 {
			return economy.Owner{}, err
		}
		return economy.GuestOwner(id), nil
	}
	g, err := h.svc.ResolveGuest(r.Context(), key, ClientOf(r))
	if err != nil {
		return economy.Owner{}, err
	}
	if g.Cookie != "" {
		h.cookies.SetGuest(w, g.Cookie)
	}
	return economy.GuestOwner(g.ClusterID), nil
}

// loginTelegram accepts the Login Widget payload as a JSON object. The widget
// sends id and auth_date as numbers; they are turned back into the exact strings
// Telegram signed.
func (h *Handlers) loginTelegram(w http.ResponseWriter, r *http.Request) {
	var raw map[string]json.RawMessage
	if err := httpx.Decode(w, r, &raw); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid login payload.")
		return
	}
	fields := make(map[string]string, len(raw))
	for k, v := range raw {
		var s string
		if json.Unmarshal(v, &s) == nil {
			fields[k] = s
			continue
		}
		var n json.Number
		dec := json.NewDecoder(bytes.NewReader(v))
		dec.UseNumber()
		if dec.Decode(&n) != nil {
			httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid login payload.")
			return
		}
		fields[k] = n.String()
	}

	tg, err := h.svc.auth.VerifyTelegramLogin(fields)
	switch {
	case errors.Is(err, auth.ErrTelegramNotConfigured):
		httpx.Error(w, http.StatusServiceUnavailable, "login_unavailable", "Telegram login is not configured.")
		return
	case errors.Is(err, auth.ErrTelegramExpired):
		httpx.Error(w, http.StatusUnauthorized, "login_expired", "Login expired, try again.")
		return
	case err != nil:
		httpx.Error(w, http.StatusUnauthorized, "login_invalid", "Telegram login could not be verified.")
		return
	}

	// The referral code rides in the query string: the body is exactly the
	// signed Telegram payload.
	res, err := h.svc.LoginTelegram(r.Context(), tg, auth.GuestID(r.Context()), r.URL.Query().Get("ref"))
	if errors.Is(err, ErrBanned) {
		httpx.Error(w, http.StatusForbidden, "banned", "This account is banned.")
		return
	}
	if err != nil {
		h.svc.log.Error("telegram login", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "internal", "Something went wrong.")
		return
	}
	h.cookies.SetSession(w, res.Token)
	httpx.JSON(w, http.StatusOK, map[string]any{"user": publicUser(res.User), "created": res.Created})
}

// startBotLogin opens a login through the bot: the browser gets the t.me link
// to open and keeps the request's secret in a cookie.
func (h *Handlers) startBotLogin(w http.ResponseWriter, r *http.Request) {
	if h.svc.botName == "" {
		httpx.Error(w, http.StatusServiceUnavailable, "login_unavailable", "Login through the bot is not configured.")
		return
	}
	var body struct {
		Ref string `json:"ref"`
	}
	if r.ContentLength != 0 {
		if err := httpx.Decode(w, r, &body); err != nil {
			httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid JSON body.")
			return
		}
	}
	st, err := h.svc.StartBotLogin(r.Context(), h.svc.botName, r.UserAgent(), body.Ref)
	if err != nil {
		h.svc.log.Error("bot login start", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "internal", "Something went wrong.")
		return
	}
	h.cookies.SetBotLogin(w, st.Secret, time.Until(st.ExpiresAt))
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, map[string]any{"url": st.URL, "expires_at": st.ExpiresAt})
}

// pollBotLogin tells the browser whether the user confirmed in the bot; once
// they have, it signs the browser in.
func (h *Handlers) pollBotLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	secret := ""
	if c, err := r.Cookie(auth.BotLoginCookie); err == nil {
		secret = c.Value
	}
	res, err := h.svc.PollBotLogin(r.Context(), secret, auth.GuestID(r.Context()))
	switch {
	case errors.Is(err, ErrBotLoginNotFound):
		httpx.Error(w, http.StatusNotFound, "no_login", "No login is waiting in this browser.")
		return
	case errors.Is(err, ErrBanned):
		h.cookies.ClearBotLogin(w)
		httpx.Error(w, http.StatusForbidden, "banned", "This account is banned.")
		return
	case err != nil:
		h.svc.log.Error("bot login poll", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "internal", "Something went wrong.")
		return
	}
	if res.Status != "pending" {
		h.cookies.ClearBotLogin(w)
	}
	if res.Status != "approved" {
		httpx.JSON(w, http.StatusOK, map[string]any{"status": res.Status})
		return
	}
	h.cookies.SetSession(w, res.Login.Token)
	httpx.JSON(w, http.StatusOK, map[string]any{
		"status": res.Status, "user": publicUser(res.Login.User), "created": res.Login.Created,
	})
}

func (h *Handlers) logout(w http.ResponseWriter, _ *http.Request) {
	h.cookies.ClearSession(w)
	w.WriteHeader(http.StatusNoContent)
}

// Me is the HUD payload: who is watching and their energy.
type Me struct {
	User   *PublicUser    `json:"user"`
	Guest  bool           `json:"guest"`
	Tier   economy.Tier   `json:"tier"`
	Energy *economy.State `json:"energy"`
	// Signed-in users only.
	Wallet       *economy.Balances `json:"wallet,omitempty"`
	Subscription *economy.Status   `json:"subscription,omitempty"`
	Game         any               `json:"game,omitempty"`
	Avatar       any               `json:"avatar,omitempty"`
}

func (h *Handlers) me(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cfg := h.svc.settings.Get(ctx)
	w.Header().Set("Cache-Control", "private, no-store")
	out := Me{Guest: true, Tier: economy.TierFree}
	owner, err := h.Viewer(w, r, false)
	if err != nil {
		h.internal(w, err)
		return
	}
	if owner.IsUser() {
		u, err := h.svc.q.GetUser(ctx, owner.UserID)
		if err != nil {
			// Token for a deleted user: behave as signed out.
			h.cookies.ClearSession(w)
			httpx.JSON(w, http.StatusOK, out)
			return
		}
		pu := publicUser(u)
		out.User, out.Guest = &pu, false
		// Recently seen users walk the City as ghosts.
		if err := h.svc.q.TouchUserSeen(ctx, owner.UserID); err != nil {
			h.svc.log.Warn("touch last seen", "err", err)
		}
		bal, err := economy.GetBalances(ctx, h.svc.q, owner.UserID)
		if err != nil {
			h.internal(w, err)
			return
		}
		sub, err := economy.UserStatus(ctx, h.svc.q, owner.UserID, h.svc.now())
		if err != nil {
			h.internal(w, err)
			return
		}
		out.Wallet, out.Subscription, out.Tier = &bal, &sub, sub.Tier
		if h.svc.game != nil {
			if out.Game, err = h.svc.game(ctx, owner.UserID); err != nil {
				h.internal(w, err)
				return
			}
		}
		if h.svc.avatar != nil {
			if out.Avatar, err = h.svc.avatar(ctx, owner.UserID); err != nil {
				h.internal(w, err)
				return
			}
		}
	}
	if owner.Valid() {
		st, err := economy.EnergyState(ctx, h.svc.q, cfg, owner, h.svc.now())
		if err != nil {
			h.internal(w, err)
			return
		}
		out.Energy = &st
	}
	httpx.JSON(w, http.StatusOK, out)
}

// guest makes sure a signed-out visitor has a guest identity and returns its energy.
func (h *Handlers) guest(w http.ResponseWriter, r *http.Request) {
	if auth.User(r.Context()) != nil {
		h.me(w, r)
		return
	}
	owner, err := h.Viewer(w, r, true)
	if err != nil {
		h.internal(w, err)
		return
	}
	cfg := h.svc.settings.Get(r.Context())
	st, err := economy.EnergyState(r.Context(), h.svc.q, cfg, owner, h.svc.now())
	if err != nil {
		h.internal(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, Me{Guest: true, Tier: economy.TierFree, Energy: &st})
}

func (h *Handlers) internal(w http.ResponseWriter, err error) {
	h.svc.log.Error("identity", "err", err)
	httpx.Error(w, http.StatusInternalServerError, "internal", "Something went wrong.")
}

// PublicUser is what clients may see about the signed-in user.
type PublicUser struct {
	ID        int64   `json:"id"`
	Username  *string `json:"username"`
	FirstName string  `json:"first_name"`
	PhotoURL  string  `json:"photo_url"`
	Lang      string  `json:"lang"`
	Role      string  `json:"role"`
	Level     int32   `json:"level"`
	TotalXP   int64   `json:"total_xp"`
	Founder   bool    `json:"founder"`
}

func publicUser(u store.User) PublicUser {
	return PublicUser{ID: u.ID, Username: u.Username, FirstName: u.FirstName, PhotoURL: u.PhotoUrl,
		Lang: u.Lang, Role: u.Role, Level: u.Level, TotalXP: u.TotalXp, Founder: u.Founder}
}
