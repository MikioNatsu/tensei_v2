package admin

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// Studio member roles: owners manage members, editors and viewers read.
var studioRoles = []string{"owner", "editor", "viewer"}

type FandubIn struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	AvatarURL   string `json:"avatar_url"`
	Verified    bool   `json:"verified"`
	Description string `json:"description"`
	Archived    bool   `json:"archived"`
}

func (in *FandubIn) validate() error {
	in.Slug = strings.TrimSpace(in.Slug)
	if !slugRe.MatchString(in.Slug) || len(in.Slug) > 60 {
		return invalid("slug", "lowercase letters, digits and dashes")
	}
	if err := text("name", in.Name, true, 80); err != nil {
		return err
	}
	if err := text("description", in.Description, false, 1000); err != nil {
		return err
	}
	return assetURL("avatar_url", in.AvatarURL)
}

func (s *Service) SaveFandub(ctx context.Context, a Actor, id int64, in FandubIn) (store.Fandub, error) {
	if err := in.validate(); err != nil {
		return store.Fandub{}, err
	}
	var out store.Fandub
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		if id == 0 {
			out, err = q.AdminCreateFandub(ctx, store.AdminCreateFandubParams{
				Slug: in.Slug, Name: in.Name, AvatarUrl: in.AvatarURL, Verified: in.Verified, Description: in.Description,
			})
		} else {
			out, err = q.AdminUpdateFandub(ctx, store.AdminUpdateFandubParams{
				ID: id, Slug: in.Slug, Name: in.Name, AvatarUrl: in.AvatarURL, Verified: in.Verified,
				Description: in.Description, Archived: in.Archived,
			})
		}
		if err != nil {
			return err
		}
		return audit(ctx, q, a, "fandub.save", "fandub", out.ID, map[string]any{
			"slug": in.Slug, "verified": in.Verified, "archived": in.Archived,
		})
	})
	return out, err
}

// studioAccess is the caller's role in a studio: admins act as owners.
func (s *Service) studioAccess(ctx context.Context, a Actor, fandubID int64) (string, error) {
	if _, err := s.q.GetFandub(ctx, fandubID); err != nil {
		return "", err
	}
	if a.Role.AtLeast(auth.RoleAdmin) {
		return "owner", nil
	}
	role, err := s.q.GetFandubMemberRole(ctx, store.GetFandubMemberRoleParams{FandubID: fandubID, UserID: a.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrForbidden
	}
	return role, err
}

// SetMember adds a member or changes their role (studio owners and admins).
func (s *Service) SetMember(ctx context.Context, a Actor, fandubID int64, ref, role string) error {
	if !slices.Contains(studioRoles, role) {
		return invalid("role", "owner, editor or viewer")
	}
	mine, err := s.studioAccess(ctx, a, fandubID)
	if err != nil {
		return err
	}
	if mine != "owner" {
		return ErrForbidden
	}
	u, err := s.resolveUser(ctx, ref)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid("user", "no such user")
	} else if err != nil {
		return err
	}
	if u.ID == a.ID && !a.Role.AtLeast(auth.RoleAdmin) && role != "owner" {
		return invalid("role", "you cannot demote yourself")
	}
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.UpsertFandubMember(ctx, store.UpsertFandubMemberParams{FandubID: fandubID, UserID: u.ID, Role: role}); err != nil {
			return err
		}
		return audit(ctx, q, a, "fandub.member", "fandub", fandubID, map[string]any{"user_id": u.ID, "role": role})
	})
}

func (s *Service) RemoveMember(ctx context.Context, a Actor, fandubID, userID int64) error {
	mine, err := s.studioAccess(ctx, a, fandubID)
	if err != nil {
		return err
	}
	if mine != "owner" {
		return ErrForbidden
	}
	if userID == a.ID && !a.Role.AtLeast(auth.RoleAdmin) {
		return invalid("user", "ask another owner or an admin to remove you")
	}
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		n, err := q.DeleteFandubMember(ctx, store.DeleteFandubMemberParams{FandubID: fandubID, UserID: userID})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return audit(ctx, q, a, "fandub.member_remove", "fandub", fandubID, map[string]any{"user_id": userID})
	})
}

// StudioStats is the /fadmin dashboard of one studio.
type StudioStats struct {
	Studio   store.Fandub              `json:"studio"`
	MyRole   string                    `json:"my_role"`
	From     string                    `json:"from"`
	To       string                    `json:"to"`
	Series   []StudioDay               `json:"series"`
	Episodes []store.StudioEpisodesRow `json:"episodes"`
	Viewers  store.StudioViewersRow    `json:"viewers"`
	Totals   StudioTotals              `json:"totals"`
}

type StudioDay struct {
	Day       string `json:"day"`
	Starts    int64  `json:"starts"`
	Completes int64  `json:"completes"`
}

type StudioTotals struct {
	Starts    int64 `json:"starts"`
	Completes int64 `json:"completes"`
	Published int   `json:"published"`
}

func (s *Service) Studio(ctx context.Context, a Actor, id int64, n int) (StudioStats, error) {
	role, err := s.studioAccess(ctx, a, id)
	if err != nil {
		return StudioStats{}, err
	}
	f, err := s.q.GetFandub(ctx, id)
	if err != nil {
		return StudioStats{}, err
	}
	from, days := span(s.now(), n)
	since := pgDay(from)
	out := StudioStats{Studio: f, MyRole: role, From: days[0], To: days[len(days)-1], Series: make([]StudioDay, n)}
	idx := map[string]*StudioDay{}
	for i, d := range days {
		out.Series[i].Day = d
		idx[d] = &out.Series[i]
	}
	daily, err := s.q.StudioDaily(ctx, store.StudioDailyParams{FandubID: &id, Since: since})
	if err != nil {
		return out, err
	}
	for _, r := range daily {
		if d := idx[dayKey(r.Day)]; d != nil {
			d.Starts, d.Completes = r.Starts, r.Completes
			out.Totals.Starts += r.Starts
			out.Totals.Completes += r.Completes
		}
	}
	if out.Episodes, err = s.q.StudioEpisodes(ctx, store.StudioEpisodesParams{FandubID: &id, Since: since}); err != nil {
		return out, err
	}
	for _, e := range out.Episodes {
		if e.Status == "published" {
			out.Totals.Published++
		}
	}
	out.Viewers, err = s.q.StudioViewers(ctx, store.StudioViewersParams{FandubID: &id, Since: from})
	return out, err
}

// ---------------------------------------------------------------- handlers (admin)

func (h *Handlers) listFandubs(w http.ResponseWriter, r *http.Request) {
	rows, err := h.svc.q.AdminListFandubs(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}

func (h *Handlers) createFandub(w http.ResponseWriter, r *http.Request) { h.saveFandub(w, r, 0) }

func (h *Handlers) updateFandub(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	h.saveFandub(w, r, id)
}

func (h *Handlers) saveFandub(w http.ResponseWriter, r *http.Request, id int64) {
	var in FandubIn
	if !decode(w, r, &in) {
		return
	}
	out, err := h.svc.SaveFandub(r.Context(), h.actor(r), id, in)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handlers) fandubMembers(w http.ResponseWriter, r *http.Request) { h.members(w, r) }

func (h *Handlers) setFandubMember(w http.ResponseWriter, r *http.Request) { h.setMember(w, r) }

func (h *Handlers) removeFandubMember(w http.ResponseWriter, r *http.Request) { h.removeMember(w, r) }

// ---------------------------------------------------------------- handlers (studio)

func (h *Handlers) myStudios(w http.ResponseWriter, r *http.Request) {
	a := h.actor(r)
	rows, err := h.svc.q.ListUserFandubs(r.Context(), store.ListUserFandubsParams{
		UserID: a.ID, IsAdmin: a.Role.AtLeast(auth.RoleAdmin),
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}

func (h *Handlers) studio(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	out, err := h.svc.Studio(r.Context(), h.actor(r), id, queryInt(r, "days", 30, 7, 90))
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handlers) studioMembers(w http.ResponseWriter, r *http.Request)      { h.members(w, r) }
func (h *Handlers) setStudioMember(w http.ResponseWriter, r *http.Request)    { h.setMember(w, r) }
func (h *Handlers) removeStudioMember(w http.ResponseWriter, r *http.Request) { h.removeMember(w, r) }

func (h *Handlers) members(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	if _, err := h.svc.studioAccess(r.Context(), h.actor(r), id); err != nil {
		h.fail(w, err)
		return
	}
	rows, err := h.svc.q.ListFandubMembers(r.Context(), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}

func (h *Handlers) setMember(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	var in struct {
		User string `json:"user"`
		Role string `json:"role"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := h.svc.SetMember(r.Context(), h.actor(r), id, in.User, in.Role); err != nil {
		h.fail(w, err)
		return
	}
	h.members(w, r)
}

func (h *Handlers) removeMember(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	uid, ok := pathID(r, "user")
	if !ok {
		badID(w)
		return
	}
	if err := h.svc.RemoveMember(r.Context(), h.actor(r), id, uid); err != nil {
		h.fail(w, err)
		return
	}
	h.members(w, r)
}
