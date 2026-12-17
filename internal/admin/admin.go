// Package admin is the staff panel API (/api/v1/admin) and the studio
// analytics API for fandub members (/api/v1/studio). Every route re-reads the
// caller's role from the database, and every change writes an audit_log row
// in the same transaction.
package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/media"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/clientip"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// PaymentChecker re-asks the provider about a pending payment (payments.Service).
type PaymentChecker interface {
	Check(ctx context.Context, id int64) error
}

type Service struct {
	pool     *pgxpool.Pool
	q        *store.Queries
	settings *economy.Settings
	media    *media.Service
	pay      PaymentChecker
	log      *slog.Logger
	now      func() time.Time
	ipSalt   string
}

type Options struct {
	Pool     *pgxpool.Pool
	Settings *economy.Settings
	Media    *media.Service // nil: uploads are off
	Payments PaymentChecker // nil: re-check is off
	Log      *slog.Logger
	Now      func() time.Time
	// IPHashSalt hashes the staff member's IP for the audit log.
	IPHashSalt string
}

func NewService(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{pool: o.Pool, q: store.New(o.Pool), settings: o.Settings, media: o.Media, pay: o.Payments,
		log: o.Log, now: o.Now, ipSalt: o.IPHashSalt}
}

// Actor is the staff member making a request.
type Actor struct {
	ID     int64
	Role   auth.Role
	IPHash string
}

var (
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("not allowed")
	ErrConflict  = errors.New("conflict")
)

// Invalid is a rejected input; Field names the offending field.
type Invalid struct {
	Field   string
	Message string
}

func (e *Invalid) Error() string { return e.Field + ": " + e.Message }

func invalid(field, msg string, args ...any) error {
	return &Invalid{Field: field, Message: fmt.Sprintf(msg, args...)}
}

// audit writes one audit_log row; call inside the change's transaction.
func audit(ctx context.Context, q *store.Queries, a Actor, action, targetType string, targetID any, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if payload == nil {
		b = []byte("{}")
	}
	id := a.ID
	return q.InsertAudit(ctx, store.InsertAuditParams{
		ActorID: &id, Action: action, TargetType: targetType, TargetID: fmt.Sprint(targetID),
		Payload: b, IpHash: a.IPHash,
	})
}

// ---------------------------------------------------------------- HTTP

type Handlers struct {
	svc   *Service
	roles auth.RoleSource
	// maxUpload is the largest source video accepted, in bytes.
	maxUpload int64
}

func NewHandlers(s *Service, maxUploadBytes int64) *Handlers {
	return &Handlers{svc: s, roles: store.Roles{Q: s.q}, maxUpload: maxUploadBytes}
}

// Sections a role sees in the panel, in menu order.
func Sections(r auth.Role) []string {
	var out []string
	add := func(ok bool, names ...string) {
		if ok {
			out = append(out, names...)
		}
	}
	add(r.CanManageCatalog(), "dashboard")
	add(r.CanUpload(), "catalog")
	add(r.CanManageCatalog(), "news")
	add(r.CanModerate(), "users", "comments")
	add(r.CanManageMoney(), "payments")
	add(r.CanEditEconomy(), "economy", "quests", "shop", "sponsor", "studios", "audit")
	return out
}

// need lets a request through when the role RequireRole read allows it.
func need(allow func(auth.Role) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !allow(auth.FreshRole(r.Context())) {
				httpx.Error(w, http.StatusForbidden, "forbidden", "Not allowed.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (h *Handlers) Mount(r chi.Router) {
	staff := auth.RequireRole(h.roles, auth.Role.IsStaff)
	catalog := need(auth.Role.CanManageCatalog)
	upload := need(auth.Role.CanUpload)
	moderate := need(auth.Role.CanModerate)
	economyEd := need(auth.Role.CanEditEconomy)
	money := need(auth.Role.CanManageMoney)

	r.Route("/admin", func(r chi.Router) {
		r.Use(staff)
		r.Get("/session", h.session)

		r.With(catalog).Get("/overview", h.overview)

		// Catalog: uploaders handle episodes, admins everything.
		r.With(upload).Get("/anime", h.listAnime)
		r.With(catalog).Post("/anime", h.createAnime)
		r.With(upload).Get("/anime/{id}", h.getAnime)
		r.With(catalog).Put("/anime/{id}", h.updateAnime)
		r.With(catalog).Post("/anime/{id}/archive", h.archiveAnime)
		r.With(catalog).Put("/anime/{id}/next-episode", h.setNextEpisode)
		r.With(upload).Post("/anime/{id}/episodes", h.createEpisode)
		r.With(upload).Put("/episodes/{id}", h.updateEpisode)
		r.With(upload).Delete("/episodes/{id}", h.deleteEpisode)
		r.With(upload).Post("/episodes/{id}/source", h.uploadSource)
		r.With(upload).Post("/episodes/{id}/retranscode", h.retranscode)
		r.With(upload).Get("/genres", h.listGenres)
		r.With(catalog).Post("/genres", h.createGenre)
		r.With(catalog).Put("/genres/{id}", h.updateGenre)
		r.With(upload).Get("/fandubs", h.listFandubs)
		r.With(economyEd).Post("/fandubs", h.createFandub)
		r.With(economyEd).Put("/fandubs/{id}", h.updateFandub)
		r.With(economyEd).Get("/fandubs/{id}/members", h.fandubMembers)
		r.With(economyEd).Post("/fandubs/{id}/members", h.setFandubMember)
		r.With(economyEd).Delete("/fandubs/{id}/members/{user}", h.removeFandubMember)

		// Users: moderators view and ban; grants by admin, crystals and
		// subscriptions by the owner (checked in the service).
		r.With(moderate).Get("/users", h.searchUsers)
		r.With(moderate).Get("/users/{id}", h.getUser)
		r.With(moderate).Get("/users/{id}/ledger", h.userLedger)
		r.With(moderate).Post("/users/{id}/ban", h.banUser)
		r.With(moderate).Delete("/users/{id}/ban", h.unbanUser)
		r.With(economyEd).Post("/users/{id}/grant", h.grant)
		r.With(economyEd).Post("/users/{id}/items", h.grantItem)
		r.With(money).Post("/users/{id}/subscription", h.grantSubscription)
		r.With(need(auth.Role.CanAssignRoles)).Put("/users/{id}/role", h.setRole)

		r.With(catalog).Get("/news", h.listNews)
		r.With(catalog).Post("/news", h.createNews)
		r.With(catalog).Get("/news/{id}", h.getNews)
		r.With(catalog).Put("/news/{id}", h.updateNews)
		r.With(catalog).Delete("/news/{id}", h.deleteNews)

		// Comments: moderators keep, delete or restore reported comments.
		r.With(moderate).Get("/comments", h.listComments)
		r.With(moderate).Get("/comments/{id}/reports", h.commentReports)
		r.With(moderate).Post("/comments/{id}/keep", h.moderateComment("keep"))
		r.With(moderate).Post("/comments/{id}/delete", h.moderateComment("delete"))
		r.With(moderate).Post("/comments/{id}/restore", h.moderateComment("restore"))

		r.With(money).Get("/payments", h.listPayments)
		r.With(money).Post("/payments/{id}/check", h.checkPayment)

		r.With(economyEd).Get("/config", h.listConfig)
		r.With(economyEd).Put("/config/{key}", h.setConfig)
		r.With(economyEd).Get("/config/log", h.configLog)

		r.With(economyEd).Get("/quests", h.listQuests)
		r.With(economyEd).Post("/quests", h.createQuest)
		r.With(economyEd).Put("/quests/{id}", h.updateQuest)

		r.With(economyEd).Get("/items", h.listItems)
		r.With(economyEd).Post("/items", h.createItem)
		r.With(economyEd).Put("/items/{id}", h.updateItem)
		r.With(economyEd).Get("/rotation", h.getRotation)
		r.With(economyEd).Put("/rotation/{week}", h.setRotation)

		r.With(economyEd).Get("/sponsor", h.listSponsor)
		r.With(economyEd).Post("/sponsor", h.createSponsor)
		r.With(economyEd).Put("/sponsor/{id}", h.updateSponsor)

		r.With(economyEd).Get("/audit", h.listAudit)
	})

	// Studio analytics for fandub members (and admins).
	r.Route("/studio", func(r chi.Router) {
		r.Use(auth.RequireRole(h.roles, func(auth.Role) bool { return true }))
		r.Get("/", h.myStudios)
		r.Get("/{id}", h.studio)
		r.Get("/{id}/members", h.studioMembers)
		r.Post("/{id}/members", h.setStudioMember)
		r.Delete("/{id}/members/{user}", h.removeStudioMember)
	})
}

func (h *Handlers) actor(r *http.Request) Actor {
	return Actor{
		ID:     auth.User(r.Context()).UserID,
		Role:   auth.FreshRole(r.Context()),
		IPHash: clientip.Hash(h.svc.ipSalt, r.RemoteAddr),
	}
}

func (h *Handlers) session(w http.ResponseWriter, r *http.Request) {
	role := auth.FreshRole(r.Context())
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"role": role, "sections": Sections(role)})
}

func private(w http.ResponseWriter) { w.Header().Set("Cache-Control", "private, no-store") }

func pathID(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
	return id, err == nil && id > 0
}

func queryInt(r *http.Request, name string, def, min, max int) int {
	v, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil {
		return def
	}
	return max0(min, minInt(v, max))
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max0(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func optStr(r *http.Request, name string) *string {
	if v := r.URL.Query().Get(name); v != "" {
		return &v
	}
	return nil
}

// decode reads a JSON body, answering 400 itself on failure.
func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := httpx.Decode(w, r, dst); err != nil {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid JSON body.")
		return false
	}
	return true
}

func badID(w http.ResponseWriter) {
	httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid id.")
}

// fail maps service errors to responses.
func (h *Handlers) fail(w http.ResponseWriter, err error) {
	var bad *Invalid
	var pg *pgconn.PgError
	var funds *economy.NotEnoughFunds
	switch {
	case errors.As(err, &bad):
		httpx.ErrorDetails(w, http.StatusBadRequest, "invalid", bad.Message, map[string]string{"field": bad.Field})
	case errors.Is(err, ErrNotFound), errors.Is(err, pgx.ErrNoRows), errors.Is(err, media.ErrNotFound):
		httpx.Error(w, http.StatusNotFound, "not_found", "Not found.")
	case errors.Is(err, ErrForbidden):
		httpx.Error(w, http.StatusForbidden, "forbidden", "Not allowed.")
	case errors.Is(err, ErrConflict):
		httpx.Error(w, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, media.ErrBusy):
		httpx.Error(w, http.StatusConflict, "media_busy", "The episode is being transcoded.")
	case errors.Is(err, media.ErrBadFormat):
		httpx.Error(w, http.StatusBadRequest, "bad_format", "Upload an mp4, mkv, mov or webm file.")
	case errors.As(err, &funds):
		httpx.ErrorDetails(w, http.StatusConflict, "not_enough_funds", "The balance would go below zero.",
			map[string]any{"have": funds.Have})
	case errors.As(err, &pg) && pg.Code == "23505":
		httpx.ErrorDetails(w, http.StatusConflict, "duplicate", "Already exists.", map[string]string{"constraint": pg.ConstraintName})
	case errors.As(err, &pg) && (pg.Code == "23514" || pg.Code == "23503" || pg.Code == "22001"):
		httpx.ErrorDetails(w, http.StatusBadRequest, "invalid", "Rejected by the database.", map[string]string{"constraint": pg.ConstraintName})
	default:
		h.svc.log.Error("admin", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "internal", "Something went wrong.")
	}
}
