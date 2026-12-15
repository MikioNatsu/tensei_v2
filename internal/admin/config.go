package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// MoneyKeys are the economy_config rows priced in real money; only the owner
// changes them.
var MoneyKeys = []string{"crystal.packs", "crystal.som_per_crystal", "subs.prices_som"}

// ConfigRow is one economy_config row as the panel shows it.
type ConfigRow struct {
	Key         string          `json:"key"`
	Value       json.RawMessage `json:"value"`
	Description string          `json:"description"`
	UpdatedBy   *int64          `json:"updated_by"`
	UpdatedAt   time.Time       `json:"updated_at"`
	Money       bool            `json:"money"`
}

// Config lists every row and what Parse thinks of the whole set.
func (s *Service) Config(ctx context.Context) ([]ConfigRow, []string, error) {
	rows, err := s.q.ListEconomyConfig(ctx)
	if err != nil {
		return nil, nil, err
	}
	raw := make(map[string]json.RawMessage, len(rows))
	out := make([]ConfigRow, 0, len(rows))
	for _, r := range rows {
		raw[r.Key] = r.Value
		out = append(out, ConfigRow{Key: r.Key, Value: r.Value, Description: r.Description, UpdatedBy: r.UpdatedBy,
			UpdatedAt: r.UpdatedAt, Money: slices.Contains(MoneyKeys, r.Key)})
	}
	_, problems := economy.Parse(raw)
	if problems == nil {
		problems = []string{}
	}
	return out, problems, nil
}

// SetConfig changes one key after checking that the whole config, with the
// new value, still parses without a problem on that key. Every change is
// logged (economy_config_log) and audited; this process's cache is dropped,
// others pick it up within the settings TTL.
func (s *Service) SetConfig(ctx context.Context, a Actor, key string, value json.RawMessage) error {
	if slices.Contains(MoneyKeys, key) && !a.Role.CanManageMoney() {
		return ErrForbidden
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, value); err != nil || compact.Len() == 0 {
		return invalid("value", "not valid JSON")
	}
	if compact.Len() > 16<<10 {
		return invalid("value", "too large")
	}
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		rows, err := q.ListEconomyConfig(ctx)
		if err != nil {
			return err
		}
		raw := make(map[string]json.RawMessage, len(rows))
		var old json.RawMessage
		for _, r := range rows {
			raw[r.Key] = r.Value
			if r.Key == key {
				old = r.Value
			}
		}
		if old == nil {
			return ErrNotFound
		}
		raw[key] = compact.Bytes()
		_, problems := economy.Parse(raw)
		for _, p := range problems {
			if strings.HasPrefix(p, key+":") || strings.HasPrefix(p, key+" ") {
				return invalid("value", "%s", p)
			}
		}
		actor := a.ID
		if _, err := q.SetEconomyConfig(ctx, store.SetEconomyConfigParams{ConfigKey: key, Value: compact.Bytes(), ActorID: &actor}); err != nil {
			return err
		}
		return audit(ctx, q, a, "config.set", "config", key, map[string]json.RawMessage{"old": old, "new": compact.Bytes()})
	})
	if err == nil {
		s.settings.Invalidate()
	}
	return err
}

func (h *Handlers) listConfig(w http.ResponseWriter, r *http.Request) {
	rows, problems, err := h.svc.Config(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows, "problems": problems})
}

func (h *Handlers) setConfig(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Value json.RawMessage `json:"value"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := h.svc.SetConfig(r.Context(), h.actor(r), chi.URLParam(r, "key"), in.Value); err != nil {
		h.fail(w, err)
		return
	}
	h.listConfig(w, r)
}

func (h *Handlers) configLog(w http.ResponseWriter, r *http.Request) {
	rows, err := h.svc.q.ListConfigLog(r.Context(), store.ListConfigLogParams{
		Key: optStr(r, "key"), Lim: int32(queryInt(r, "limit", 50, 1, 200)),
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	type entry struct {
		store.ListConfigLogRow
		OldValue json.RawMessage `json:"old_value"`
	}
	out := make([]entry, len(rows))
	for i, row := range rows {
		out[i] = entry{ListConfigLogRow: row, OldValue: json.RawMessage(row.OldValue)}
		if row.OldValue == nil {
			out[i].OldValue = json.RawMessage("null")
		}
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out})
}

// ---------------------------------------------------------------- payments

func (h *Handlers) listPayments(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 50, 1, 200)
	page := queryInt(r, "page", 1, 1, 10000)
	var user *int64
	if id, ok := queryID(r, "user"); ok {
		user = &id
	}
	rows, err := h.svc.q.AdminListPayments(r.Context(), store.AdminListPaymentsParams{
		Status: optStr(r, "status"), UserID: user, Lim: int32(limit), Off: int32((page - 1) * limit),
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	sum, err := h.svc.q.AdminSumPayments(r.Context(), h.svc.now().Add(-30*24*time.Hour))
	if err != nil {
		h.fail(w, err)
		return
	}
	var total int64
	if len(rows) > 0 {
		total = rows[0].Total
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows, "total": total, "page": page, "limit": limit, "summary_30d": sum})
}

func (h *Handlers) checkPayment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	if h.svc.pay == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "payments_off", "Payments are not configured.")
		return
	}
	a := h.actor(r)
	if err := h.svc.pay.Check(r.Context(), id); err != nil {
		h.fail(w, err)
		return
	}
	p, err := h.svc.q.GetPayment(r.Context(), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	if err := audit(r.Context(), h.svc.q, a, "payment.check", "payment", id, map[string]string{"status": p.Status}); err != nil {
		h.svc.log.Warn("audit payment check", "err", err)
	}
	httpx.JSON(w, http.StatusOK, p)
}

func queryID(r *http.Request, name string) (int64, bool) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return 0, false
	}
	var id int64
	if err := json.Unmarshal([]byte(v), &id); err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}
