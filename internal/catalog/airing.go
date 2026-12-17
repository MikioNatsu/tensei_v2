package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// AiringSync keeps the next episode of airing shows fresh from AniList, for
// the schedule. Only anime with an AniList id are read; the admin panel can
// type the next episode for the rest.
type AiringSync struct {
	q    store.Querier
	url  string
	http *http.Client
	log  *slog.Logger
	now  func() time.Time
	// Gap is the pause between AniList requests (its public limit is about 30 a minute).
	Gap time.Duration
}

const (
	airingBatch      = 50
	airingMaxBatches = 4
	airingStale      = 6 * time.Hour    // airing/announced shows are re-read this often
	airingDue        = 30 * time.Minute // a show past its announced episode is re-read this soon
)

func NewAiringSync(q store.Querier, url string, log *slog.Logger) *AiringSync {
	return &AiringSync{q: q, url: url, http: &http.Client{Timeout: 20 * time.Second}, log: log, now: time.Now, Gap: 2500 * time.Millisecond}
}

type aniMedia struct {
	ID       int32  `json:"id"`
	Status   string `json:"status"`
	Episodes *int32 `json:"episodes"`
	Next     *struct {
		Episode  int32 `json:"episode"`
		AiringAt int64 `json:"airingAt"`
	} `json:"nextAiringEpisode"`
}

const aniQuery = `query ($ids: [Int]) { Page(perPage: 50) { media(id_in: $ids, type: ANIME) {
  id status episodes nextAiringEpisode { episode airingAt } } } }`

func (s *AiringSync) fetch(ctx context.Context, ids []int32) ([]aniMedia, error) {
	body, _ := json.Marshal(map[string]any{"query": aniQuery, "variables": map[string]any{"ids": ids}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := s.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("anilist: status %d", res.StatusCode)
	}
	var out struct {
		Data struct {
			Page struct {
				Media []aniMedia `json:"media"`
			} `json:"Page"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("anilist: %w", err)
	}
	if len(out.Errors) > 0 && len(out.Data.Page.Media) == 0 {
		return nil, fmt.Errorf("anilist: %s", out.Errors[0].Message)
	}
	return out.Data.Page.Media, nil
}

// airingStatus maps AniList's status to ours; "" keeps the stored one.
func airingStatus(s string) string {
	switch s {
	case "RELEASING", "HIATUS":
		return "airing"
	case "NOT_YET_RELEASED":
		return "announced"
	case "FINISHED", "CANCELLED":
		return "finished"
	}
	return ""
}

func (s *AiringSync) apply(ctx context.Context, id int64, m aniMedia) error {
	p := store.SetAiringParams{ID: id}
	if st := airingStatus(m.Status); st != "" {
		p.Status = &st
	}
	if m.Episodes != nil && *m.Episodes > 0 {
		p.EpisodesTotal = m.Episodes
	}
	if m.Next != nil && m.Next.Episode > 0 && m.Next.AiringAt > 0 {
		n, at := m.Next.Episode, time.Unix(m.Next.AiringAt, 0).UTC()
		p.NextNumber, p.NextAt = &n, &at
	}
	return s.q.SetAiring(ctx, p)
}

// Run syncs up to a few batches of due shows; it returns how many were updated.
func (s *AiringSync) Run(ctx context.Context) (int, error) {
	if s.url == "" {
		return 0, nil
	}
	now := s.now()
	rows, err := s.q.ListAiringToSync(ctx, store.ListAiringToSyncParams{
		StaleBefore: now.Add(-airingStale), Now: now, DueBefore: now.Add(-airingDue), Lim: airingBatch * airingMaxBatches,
	})
	if err != nil {
		return 0, err
	}
	updated := 0
	for i := 0; i < len(rows); i += airingBatch {
		if i > 0 {
			select {
			case <-ctx.Done():
				return updated, ctx.Err()
			case <-time.After(s.Gap):
			}
		}
		chunk := rows[i:min(i+airingBatch, len(rows))]
		ids := make([]int32, len(chunk))
		for j, r := range chunk {
			ids[j] = r.AnilistID
		}
		media, err := s.fetch(ctx, ids)
		if err != nil {
			return updated, err
		}
		byID := make(map[int32]aniMedia, len(media))
		for _, m := range media {
			byID[m.ID] = m
		}
		for _, r := range chunk {
			m, ok := byID[r.AnilistID]
			if !ok {
				// Unknown to AniList: marked, so it waits for the next stale window.
				if err := s.q.MarkAiringSynced(ctx, r.ID); err != nil {
					return updated, err
				}
				continue
			}
			if err := s.apply(ctx, r.ID, m); err != nil {
				return updated, err
			}
			updated++
		}
	}
	if updated > 0 {
		s.log.Info("airing sync", "updated", updated)
	}
	return updated, nil
}
