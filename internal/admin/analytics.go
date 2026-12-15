package admin

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/playback"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// Day is one row of a daily series (Tashkent days). Revenue fields are set
// for the owner only.
type Day struct {
	Day        string `json:"day"`
	Active     int64  `json:"active"`
	Signups    int64  `json:"signups"`
	Starts     int64  `json:"starts"`
	Completes  int64  `json:"completes"`
	EnergyWall int64  `json:"energy_wall"`
	RevenueSom *int64 `json:"revenue_som,omitempty"`
	Payments   *int64 `json:"payments,omitempty"`
}

type Overview struct {
	From       string                       `json:"from"`
	To         string                       `json:"to"`
	Series     []Day                        `json:"series"`
	Totals     store.StatsTotalsRow         `json:"totals"`
	Conversion store.StatsConversionRow     `json:"conversion"`
	CityAudio  []store.StatsCityAudioRow    `json:"city_audio"`
	TopAnime   []store.StatsTopAnimeRow     `json:"top_anime"`
	Networks   []store.StatsBusyNetworksRow `json:"busy_networks"`
	Revenue    *store.AdminSumPaymentsRow   `json:"revenue,omitempty"`
}

// span is the Tashkent days [from, today], n days long.
func span(now time.Time, n int) (from time.Time, days []string) {
	from = tz.StartOfDay(now).AddDate(0, 0, -(n - 1))
	for i := range n {
		days = append(days, tz.DayKey(from.AddDate(0, 0, i).Add(12*time.Hour)))
	}
	return from, days
}

func pgDay(t time.Time) pgtype.Date {
	d, _ := time.Parse(time.DateOnly, tz.DayKey(t))
	return pgtype.Date{Time: d, Valid: true}
}

func dayKey(d pgtype.Date) string { return d.Time.Format(time.DateOnly) }

// Overview builds the dashboard for the last n days.
func (s *Service) Overview(ctx context.Context, a Actor, n int) (Overview, error) {
	now := s.now()
	from, days := span(now, n)
	since := pgDay(from)
	out := Overview{From: days[0], To: days[len(days)-1]}
	idx := make(map[string]*Day, n)
	out.Series = make([]Day, n)
	for i, d := range days {
		out.Series[i].Day = d
		idx[d] = &out.Series[i]
	}

	active, err := s.q.StatsDailyActive(ctx, since)
	if err != nil {
		return out, err
	}
	for _, r := range active {
		if d := idx[dayKey(r.Day)]; d != nil {
			d.Active = r.N
		}
	}
	signups, err := s.q.StatsDailySignups(ctx, from)
	if err != nil {
		return out, err
	}
	for _, r := range signups {
		if d := idx[dayKey(r.Day)]; d != nil {
			d.Signups = r.N
		}
	}
	watch, err := s.q.StatsDailyWatch(ctx, since)
	if err != nil {
		return out, err
	}
	for _, r := range watch {
		if d := idx[dayKey(r.Day)]; d != nil {
			d.Starts, d.Completes = r.Starts, r.Completes
		}
	}
	wall, err := s.q.StatsDailyCounter(ctx, store.StatsDailyCounterParams{Key: playback.CounterEnergyWall, Since: since})
	if err != nil {
		return out, err
	}
	for _, r := range wall {
		if d := idx[dayKey(r.Day)]; d != nil {
			d.EnergyWall = r.N
		}
	}
	if a.Role.CanManageMoney() {
		for i := range out.Series {
			var zero, none int64
			out.Series[i].RevenueSom, out.Series[i].Payments = &zero, &none
		}
		rev, err := s.q.StatsDailyRevenue(ctx, from)
		if err != nil {
			return out, err
		}
		for _, r := range rev {
			if d := idx[dayKey(r.Day)]; d != nil {
				som, cnt := r.Som, r.Payments
				d.RevenueSom, d.Payments = &som, &cnt
			}
		}
		sum, err := s.q.AdminSumPayments(ctx, from)
		if err != nil {
			return out, err
		}
		out.Revenue = &sum
	}

	if out.Totals, err = s.q.StatsTotals(ctx, now); err != nil {
		return out, err
	}
	if out.Conversion, err = s.q.StatsConversion(ctx, from); err != nil {
		return out, err
	}
	if out.CityAudio, err = s.q.StatsCityAudio(ctx, from); err != nil {
		return out, err
	}
	if out.TopAnime, err = s.q.StatsTopAnime(ctx, store.StatsTopAnimeParams{Since: since, Lim: 8}); err != nil {
		return out, err
	}
	out.Networks, err = s.q.StatsBusyNetworks(ctx, store.StatsBusyNetworksParams{
		Since: now.Add(-7 * 24 * time.Hour), MinGuests: busyNetworkGuests, Lim: 10,
	})
	return out, err
}

// busyNetworkGuests guests from one network in a week flags it for review.
const busyNetworkGuests = 8

func (h *Handlers) overview(w http.ResponseWriter, r *http.Request) {
	days := queryInt(r, "days", 14, 7, 90)
	out, err := h.svc.Overview(r.Context(), h.actor(r), days)
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, out)
}
