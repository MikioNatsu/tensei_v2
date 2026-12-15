package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/httpx"
	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

var keyRe = regexp.MustCompile(`^[a-z0-9_]{2,60}$`)

// ---------------------------------------------------------------- quests

// QuestTypes are the actions the game layer tracks.
var QuestTypes = []string{"watch_episode", "finish_anime", "new_genre", "daily_claim", "city_visit", "outfit",
	"rate", "comment", "comment_likes", "follow_studio", "talk_yuuki"}

var (
	questKinds = []string{"daily", "weekly", "chain", "event"}
	questCats  = []string{"watch", "social", "explore"}
)

type QuestIn struct {
	Key      string         `json:"key"` // create only
	Kind     string         `json:"kind"`
	Category string         `json:"category"`
	Type     string         `json:"type"`
	Goal     int32          `json:"goal"`
	Step     int32          `json:"step"`
	Reward   economy.Reward `json:"reward"`
	TitleUz  string         `json:"title_uz"`
	TitleRu  string         `json:"title_ru"`
	StoryUz  string         `json:"story_uz"`
	StoryRu  string         `json:"story_ru"`
	Active   bool           `json:"active"`
	StartsAt *time.Time     `json:"starts_at"`
	EndsAt   *time.Time     `json:"ends_at"`
}

func (in *QuestIn) validate(create bool) error {
	if create && !keyRe.MatchString(in.Key) {
		return invalid("key", "2-60 lowercase letters, digits and _")
	}
	if !slices.Contains(questKinds, in.Kind) {
		return invalid("kind", "one of %s", strings.Join(questKinds, ", "))
	}
	if !slices.Contains(questCats, in.Category) {
		return invalid("category", "one of %s", strings.Join(questCats, ", "))
	}
	if !slices.Contains(QuestTypes, in.Type) {
		return invalid("type", "one of %s", strings.Join(QuestTypes, ", "))
	}
	if in.Goal <= 0 || in.Goal > 1000 {
		return invalid("goal", "1 to 1000")
	}
	if in.Kind == "chain" {
		if in.Step <= 0 || in.Step > 20 {
			return invalid("step", "1 to 20 for a chain step")
		}
	} else {
		in.Step = 0
	}
	rw := in.Reward
	if rw.Neon < 0 || rw.Energy < 0 || rw.XP < 0 || rw.Crystals < 0 || rw.Shards < 0 {
		return invalid("reward", "no negative amounts")
	}
	if rw.Neon > 5000 || rw.Energy > 20 || rw.XP > 5000 || rw.Crystals > 100 || rw.Shards > 5 {
		return invalid("reward", "too generous (neon 5000, energy 20, xp 5000, crystals 100, shards 5)")
	}
	if rw.Empty() {
		return invalid("reward", "give at least one reward")
	}
	for _, t := range []struct {
		f, v string
		req  bool
		max  int
	}{{"title_uz", in.TitleUz, true, 120}, {"title_ru", in.TitleRu, true, 120}, {"story_uz", in.StoryUz, false, 600}, {"story_ru", in.StoryRu, false, 600}} {
		if err := text(t.f, t.v, t.req, t.max); err != nil {
			return err
		}
	}
	if in.StartsAt != nil && in.EndsAt != nil && !in.EndsAt.After(*in.StartsAt) {
		return invalid("ends_at", "after starts_at")
	}
	return nil
}

func (s *Service) SaveQuest(ctx context.Context, a Actor, id int32, in QuestIn) (store.Quest, error) {
	if err := in.validate(id == 0); err != nil {
		return store.Quest{}, err
	}
	reward, _ := json.Marshal(in.Reward)
	var out store.Quest
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		if id == 0 {
			out, err = q.AdminCreateQuest(ctx, store.AdminCreateQuestParams{
				Key: in.Key, Kind: in.Kind, Category: in.Category, Type: in.Type, Goal: in.Goal, Step: in.Step,
				Reward: reward, TitleUz: in.TitleUz, TitleRu: in.TitleRu, StoryUz: in.StoryUz, StoryRu: in.StoryRu,
				Active: in.Active, StartsAt: in.StartsAt, EndsAt: in.EndsAt,
			})
		} else {
			out, err = q.AdminUpdateQuest(ctx, store.AdminUpdateQuestParams{
				ID: id, Kind: in.Kind, Category: in.Category, Type: in.Type, Goal: in.Goal, Step: in.Step,
				Reward: reward, TitleUz: in.TitleUz, TitleRu: in.TitleRu, StoryUz: in.StoryUz, StoryRu: in.StoryRu,
				Active: in.Active, StartsAt: in.StartsAt, EndsAt: in.EndsAt,
			})
		}
		if err != nil {
			return err
		}
		return audit(ctx, q, a, "quest.save", "quest", out.ID, map[string]any{
			"key": out.Key, "kind": in.Kind, "type": in.Type, "goal": in.Goal, "reward": in.Reward, "active": in.Active,
		})
	})
	return out, err
}

func (h *Handlers) listQuests(w http.ResponseWriter, r *http.Request) {
	rows, err := h.svc.q.AdminListQuests(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows, "types": QuestTypes})
}

func (h *Handlers) createQuest(w http.ResponseWriter, r *http.Request) { h.saveQuest(w, r, 0) }

func (h *Handlers) updateQuest(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	h.saveQuest(w, r, int32(id))
}

func (h *Handlers) saveQuest(w http.ResponseWriter, r *http.Request, id int32) {
	var in QuestIn
	if !decode(w, r, &in) {
		return
	}
	out, err := h.svc.SaveQuest(r.Context(), h.actor(r), id, in)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// ---------------------------------------------------------------- shop items

var (
	itemSlots    = []string{"body", "skin", "hair", "eyes", "top", "bottom", "outfit", "shoes", "accessory", "aura"}
	itemRarities = []string{"common", "rare", "epic", "legendary"}
	itemSources  = []string{"default", "shop", "level", "quest", "vip", "founder"}
)

type ItemIn struct {
	Key           string          `json:"key"` // create only
	Slot          string          `json:"slot"`
	Rarity        string          `json:"rarity"`
	NameUz        string          `json:"name_uz"`
	NameRu        string          `json:"name_ru"`
	Source        string          `json:"source"`
	Permanent     bool            `json:"permanent"`
	ShardOk       bool            `json:"shard_ok"`
	LevelReq      *int32          `json:"level_req"`
	PriceNeon     *int32          `json:"price_neon"`
	PriceCrystals *int32          `json:"price_crystals"`
	Assets        json.RawMessage `json:"assets"`
	Sort          int32           `json:"sort"`
	Active        bool            `json:"active"`
}

func positive(p *int32) *int32 {
	if p == nil || *p <= 0 {
		return nil
	}
	return p
}

func (in *ItemIn) validate(create bool) error {
	if create && !keyRe.MatchString(in.Key) {
		return invalid("key", "2-60 lowercase letters, digits and _")
	}
	if !slices.Contains(itemSlots, in.Slot) {
		return invalid("slot", "one of %s", strings.Join(itemSlots, ", "))
	}
	if !slices.Contains(itemRarities, in.Rarity) {
		return invalid("rarity", "one of %s", strings.Join(itemRarities, ", "))
	}
	if !slices.Contains(itemSources, in.Source) {
		return invalid("source", "one of %s", strings.Join(itemSources, ", "))
	}
	if err := text("name_uz", in.NameUz, true, 80); err != nil {
		return err
	}
	if err := text("name_ru", in.NameRu, true, 80); err != nil {
		return err
	}
	in.LevelReq, in.PriceNeon, in.PriceCrystals = positive(in.LevelReq), positive(in.PriceNeon), positive(in.PriceCrystals)
	if (in.Source == "level") != (in.LevelReq != nil) {
		return invalid("level_req", "set exactly for level items")
	}
	if in.PriceNeon != nil && in.PriceCrystals != nil {
		return invalid("price_crystals", "one price: Neon or Crystals")
	}
	if len(bytes.TrimSpace(in.Assets)) == 0 {
		in.Assets = json.RawMessage("{}")
	}
	var obj map[string]any
	if err := json.Unmarshal(in.Assets, &obj); err != nil {
		return invalid("assets", "a JSON object")
	}
	if len(in.Assets) > 8<<10 {
		return invalid("assets", "too large")
	}
	return nil
}

func (s *Service) SaveItem(ctx context.Context, a Actor, id int32, in ItemIn) (store.Item, error) {
	if err := in.validate(id == 0); err != nil {
		return store.Item{}, err
	}
	var out store.Item
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		if id == 0 {
			out, err = q.AdminCreateItem(ctx, store.AdminCreateItemParams{
				Key: in.Key, Slot: in.Slot, Rarity: in.Rarity, NameUz: in.NameUz, NameRu: in.NameRu, Source: in.Source,
				Permanent: in.Permanent, ShardOk: in.ShardOk, LevelReq: in.LevelReq, PriceNeon: in.PriceNeon,
				PriceCrystals: in.PriceCrystals, Assets: in.Assets, Sort: in.Sort, Active: in.Active,
			})
		} else {
			out, err = q.AdminUpdateItem(ctx, store.AdminUpdateItemParams{
				ID: id, Slot: in.Slot, Rarity: in.Rarity, NameUz: in.NameUz, NameRu: in.NameRu, Source: in.Source,
				Permanent: in.Permanent, ShardOk: in.ShardOk, LevelReq: in.LevelReq, PriceNeon: in.PriceNeon,
				PriceCrystals: in.PriceCrystals, Assets: in.Assets, Sort: in.Sort, Active: in.Active,
			})
		}
		if err != nil {
			return err
		}
		return audit(ctx, q, a, "item.save", "item", out.ID, map[string]any{
			"key": out.Key, "price_neon": in.PriceNeon, "price_crystals": in.PriceCrystals, "active": in.Active,
		})
	})
	return out, err
}

func (h *Handlers) listItems(w http.ResponseWriter, r *http.Request) {
	rows, err := h.svc.q.AdminListItems(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}

func (h *Handlers) createItem(w http.ResponseWriter, r *http.Request) { h.saveItem(w, r, 0) }

func (h *Handlers) updateItem(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	h.saveItem(w, r, int32(id))
}

func (h *Handlers) saveItem(w http.ResponseWriter, r *http.Request, id int32) {
	var in ItemIn
	if !decode(w, r, &in) {
		return
	}
	out, err := h.svc.SaveItem(r.Context(), h.actor(r), id, in)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// RotationWeek is one week of the rotating shop. Empty means the shop picks
// it by itself the first time someone opens it that week.
type RotationWeek struct {
	Week  string                       `json:"week"`
	Items []store.AdminListRotationRow `json:"items"`
}

func (s *Service) Rotation(ctx context.Context) ([]RotationWeek, error) {
	start := tz.StartOfWeek(s.now())
	var out []RotationWeek
	for _, t := range []time.Time{start, start.AddDate(0, 0, 7)} {
		week := tz.WeekKey(t.Add(time.Hour))
		rows, err := s.q.AdminListRotation(ctx, week)
		if err != nil {
			return nil, err
		}
		out = append(out, RotationWeek{Week: week, Items: rows})
	}
	return out, nil
}

// SetRotation replaces a week's rotation (this week or next).
func (s *Service) SetRotation(ctx context.Context, a Actor, week string, itemIDs []int32) error {
	weeks, err := s.Rotation(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(weeks, func(w RotationWeek) bool { return w.Week == week }) {
		return invalid("week", "this week or next")
	}
	slots := s.settings.Get(ctx).RotationSlots
	if len(itemIDs) > slots {
		return invalid("item_ids", "at most %d items (shop.rotation_slots)", slots)
	}
	seen := map[int32]bool{}
	for _, id := range itemIDs {
		if seen[id] {
			return invalid("item_ids", "item %d twice", id)
		}
		seen[id] = true
	}
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.ClearRotation(ctx, week); err != nil {
			return err
		}
		for i, id := range itemIDs {
			it, err := q.AdminGetItem(ctx, id)
			if err != nil {
				return invalid("item_ids", "no item %d", id)
			}
			if !it.Active || it.Source != "shop" || it.Permanent {
				return invalid("item_ids", "%s is not a rotating shop item", it.Key)
			}
			if err := q.SetRotationSlot(ctx, store.SetRotationSlotParams{Week: week, Slot: int32(i), ItemID: id}); err != nil {
				return err
			}
		}
		return audit(ctx, q, a, "shop.rotation", "week", week, map[string]any{"items": itemIDs})
	})
}

func (h *Handlers) getRotation(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Rotation(r.Context())
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"weeks": out, "slots": h.svc.settings.Get(r.Context()).RotationSlots})
}

func (h *Handlers) setRotation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ItemIDs []int32 `json:"item_ids"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := h.svc.SetRotation(r.Context(), h.actor(r), chi.URLParam(r, "week"), in.ItemIDs); err != nil {
		h.fail(w, err)
		return
	}
	h.getRotation(w, r)
}

// ---------------------------------------------------------------- sponsor clips

type SponsorIn struct {
	Title             string     `json:"title"`
	VideoURL          string     `json:"video_url"`
	LinkURL           string     `json:"link_url"`
	DurationSeconds   int32      `json:"duration_seconds"`
	DailyCap          int32      `json:"daily_cap"`
	ImpressionsTarget int32      `json:"impressions_target"`
	StartsAt          *time.Time `json:"starts_at"`
	EndsAt            *time.Time `json:"ends_at"`
	Active            bool       `json:"active"`
}

func (in *SponsorIn) validate(now time.Time) error {
	if err := text("title", in.Title, true, 120); err != nil {
		return err
	}
	if in.VideoURL == "" {
		return invalid("video_url", "required")
	}
	if err := assetURL("video_url", in.VideoURL); err != nil {
		return err
	}
	if in.LinkURL != "" && !strings.HasPrefix(in.LinkURL, "https://") && !strings.HasPrefix(in.LinkURL, "http://") {
		return invalid("link_url", "an http(s) URL")
	}
	if in.DurationSeconds < 5 || in.DurationSeconds > 120 {
		return invalid("duration_seconds", "5 to 120")
	}
	if in.DailyCap < 0 || in.ImpressionsTarget < 0 {
		return invalid("daily_cap", "not negative")
	}
	if in.StartsAt == nil {
		in.StartsAt = &now
	}
	if in.EndsAt != nil && !in.EndsAt.After(*in.StartsAt) {
		return invalid("ends_at", "after starts_at")
	}
	return nil
}

func (s *Service) SaveSponsor(ctx context.Context, a Actor, id int64, in SponsorIn) (store.SponsorClip, error) {
	if err := in.validate(s.now()); err != nil {
		return store.SponsorClip{}, err
	}
	var out store.SponsorClip
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		var err error
		if id == 0 {
			out, err = q.AdminCreateSponsorClip(ctx, store.AdminCreateSponsorClipParams{
				Title: in.Title, VideoUrl: in.VideoURL, LinkUrl: in.LinkURL, DurationSeconds: in.DurationSeconds,
				DailyCap: in.DailyCap, ImpressionsTarget: in.ImpressionsTarget, StartsAt: *in.StartsAt, EndsAt: in.EndsAt,
				Active: in.Active,
			})
		} else {
			out, err = q.AdminUpdateSponsorClip(ctx, store.AdminUpdateSponsorClipParams{
				ID: id, Title: in.Title, VideoUrl: in.VideoURL, LinkUrl: in.LinkURL, DurationSeconds: in.DurationSeconds,
				DailyCap: in.DailyCap, ImpressionsTarget: in.ImpressionsTarget, StartsAt: *in.StartsAt, EndsAt: in.EndsAt,
				Active: in.Active,
			})
		}
		if err != nil {
			return err
		}
		return audit(ctx, q, a, "sponsor.save", "sponsor_clip", out.ID, map[string]any{"title": in.Title, "active": in.Active})
	})
	return out, err
}

func (h *Handlers) listSponsor(w http.ResponseWriter, r *http.Request) {
	rows, err := h.svc.q.AdminListSponsorClips(r.Context(), tz.StartOfDay(h.svc.now()))
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}

func (h *Handlers) createSponsor(w http.ResponseWriter, r *http.Request) { h.saveSponsor(w, r, 0) }

func (h *Handlers) updateSponsor(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badID(w)
		return
	}
	h.saveSponsor(w, r, id)
}

func (h *Handlers) saveSponsor(w http.ResponseWriter, r *http.Request, id int64) {
	var in SponsorIn
	if !decode(w, r, &in) {
		return
	}
	out, err := h.svc.SaveSponsor(r.Context(), h.actor(r), id, in)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// ---------------------------------------------------------------- audit log

func (h *Handlers) listAudit(w http.ResponseWriter, r *http.Request) {
	var actor *int64
	if id, ok := queryID(r, "actor"); ok {
		actor = &id
	}
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	rows, err := h.svc.q.AdminListAudit(r.Context(), store.AdminListAuditParams{
		ActorID: actor, TargetType: optStr(r, "target_type"), TargetID: optStr(r, "target_id"),
		Action: optStr(r, "action"), BeforeID: before, Lim: int32(queryInt(r, "limit", 50, 1, 200)),
	})
	if err != nil {
		h.fail(w, err)
		return
	}
	private(w)
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}
