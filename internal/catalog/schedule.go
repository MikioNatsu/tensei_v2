package catalog

import (
	"context"
	"log/slog"
	"net/http"
	"sort"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// ScheduleHandlers serve the airing schedule: the next episode of airing shows
// (from AniList or the admin panel) and episodes released on the site, by
// Tashkent day. The response is the same for everyone.
type ScheduleHandlers struct {
	q        store.Querier
	settings *economy.Settings
	log      *slog.Logger
	now      func() time.Time
}

func NewScheduleHandlers(q store.Querier, settings *economy.Settings, log *slog.Logger) *ScheduleHandlers {
	return &ScheduleHandlers{q: q, settings: settings, log: log, now: time.Now}
}

func (h *ScheduleHandlers) Mount(r chi.Router) {
	r.Get("/schedule", h.schedule)
}

// Slot is one episode on the schedule.
type Slot struct {
	AnimeID       int64     `json:"anime_id"`
	Slug          string    `json:"slug"`
	TitleUz       string    `json:"title_uz"`
	TitleRu       string    `json:"title_ru"`
	TitleOriginal string    `json:"title_original"`
	PosterURL     string    `json:"poster_url"`
	Kind          string    `json:"kind"`
	VIPOnly       bool      `json:"vip_only"`
	Number        int32     `json:"number"`
	At            time.Time `json:"at"`
	// Released: the episode is on the site already; otherwise it is expected to air then.
	Released      bool   `json:"released"`
	EpisodesTotal *int32 `json:"episodes_total"`
}

// Day is one Tashkent day of the schedule.
type Day struct {
	Date  string `json:"date"` // YYYY-MM-DD, Tashkent
	Slots []Slot `json:"slots"`
}

// Schedule builds days starting today.
type Schedule struct {
	Today string `json:"today"`
	Days  []Day  `json:"days"`
}

func (h *ScheduleHandlers) Build(ctx context.Context) (Schedule, error) {
	now := h.now()
	n := h.settings.Get(ctx).ScheduleDays
	from := tz.StartOfDay(now)
	to := from.AddDate(0, 0, n)
	upcoming, err := h.q.ListScheduleAnime(ctx, store.ListScheduleAnimeParams{FromAt: from, ToAt: to})
	if err != nil {
		return Schedule{}, err
	}
	released, err := h.q.ListReleasedBetween(ctx, store.ListReleasedBetweenParams{FromAt: from, ToAt: to})
	if err != nil {
		return Schedule{}, err
	}
	type key struct {
		anime  int64
		number int32
	}
	seen := map[key]bool{}
	var slots []Slot
	for _, e := range released {
		seen[key{e.AnimeID, e.Number}] = true
		slots = append(slots, Slot{
			AnimeID: e.AnimeID, Slug: e.Slug, TitleUz: e.TitleUz, TitleRu: e.TitleRu, TitleOriginal: e.TitleOriginal,
			PosterURL: e.PosterUrl, Kind: e.Kind, VIPOnly: e.AccessTier == "vip", Number: e.Number, At: e.ReleasedAt,
			Released: e.ReleasedAt.Before(now) || e.ReleasedAt.Equal(now),
		})
	}
	for _, a := range upcoming {
		if seen[key{a.ID, a.NextEpisodeNumber}] {
			continue
		}
		slots = append(slots, Slot{
			AnimeID: a.ID, Slug: a.Slug, TitleUz: a.TitleUz, TitleRu: a.TitleRu, TitleOriginal: a.TitleOriginal,
			PosterURL: a.PosterUrl, Kind: a.Kind, VIPOnly: a.AccessTier == "vip", Number: a.NextEpisodeNumber,
			At: a.NextEpisodeAt, EpisodesTotal: a.EpisodesTotal,
		})
	}
	sort.SliceStable(slots, func(i, j int) bool { return slots[i].At.Before(slots[j].At) })
	out := Schedule{Today: tz.DayKey(now), Days: make([]Day, n)}
	index := map[string]int{}
	for i := range n {
		d := tz.DayKey(from.AddDate(0, 0, i))
		out.Days[i] = Day{Date: d, Slots: []Slot{}}
		index[d] = i
	}
	for _, s := range slots {
		if i, ok := index[tz.DayKey(s.At)]; ok {
			out.Days[i].Slots = append(out.Days[i].Slots, s)
		}
	}
	return out, nil
}

func (h *ScheduleHandlers) schedule(w http.ResponseWriter, r *http.Request) {
	s, err := h.Build(r.Context())
	if err != nil {
		h.log.Error("schedule", "err", err)
		httpx.Error(w, http.StatusInternalServerError, "internal", "Something went wrong.")
		return
	}
	cache(w, 60)
	httpx.JSON(w, http.StatusOK, s)
}
