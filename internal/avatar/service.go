// Package avatar owns cosmetics: the item catalog, what each user owns and
// wears (the loadout), and the shop (permanent basics, a weekly rotation and
// the shard catalog). Prices come from economy_config unless an item sets its
// own.
package avatar

import (
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"log/slog"
	"maps"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/progress"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// Slots in draw order (back to front is the renderer's job).
var Slots = []string{"body", "skin", "hair", "eyes", "top", "bottom", "outfit", "shoes", "accessory", "aura"}

// required slots can never be empty: a missing choice falls back to a default.
var required = map[string]bool{"body": true, "skin": true, "eyes": true}

var (
	ErrNoItem     = errors.New("avatar: no such item")
	ErrNotForSale = errors.New("avatar: item is not for sale")
	ErrOwned      = errors.New("avatar: item already owned")
	ErrBadLoadout = errors.New("avatar: invalid loadout")
)

// LockedError is returned when a loadout uses an item the user cannot wear.
type LockedError struct{ Key string }

func (e *LockedError) Error() string { return "avatar: item locked: " + e.Key }

type Service struct {
	pool     *pgxpool.Pool
	q        *store.Queries
	settings *economy.Settings
	game     *progress.Service
	log      *slog.Logger
	now      func() time.Time
}

type Options struct {
	Pool     *pgxpool.Pool
	Settings *economy.Settings
	Game     *progress.Service // quest tracking for outfit changes; optional
	Log      *slog.Logger
	Now      func() time.Time
}

func NewService(o Options) *Service {
	s := &Service{pool: o.Pool, q: store.New(o.Pool), settings: o.Settings, game: o.Game, log: o.Log, now: o.Now}
	if s.now == nil {
		s.now = time.Now
	}
	return s
}

// Item is the public view of a cosmetic.
type Item struct {
	Key      string          `json:"key"`
	Slot     string          `json:"slot"`
	Rarity   string          `json:"rarity"`
	NameUz   string          `json:"name_uz"`
	NameRu   string          `json:"name_ru"`
	Source   string          `json:"source"`
	Price    *economy.Price  `json:"price,omitempty"` // shop items only
	ShardOK  bool            `json:"shard_ok,omitempty"`
	LevelReq int             `json:"level_req,omitempty"`
	Assets   json.RawMessage `json:"assets"`
}

func priceOf(it store.Item, cfg economy.Config) economy.Price {
	switch {
	case it.PriceNeon != nil:
		return economy.Price{Neon: int(*it.PriceNeon)}
	case it.PriceCrystals != nil:
		return economy.Price{Crystals: int(*it.PriceCrystals)}
	}
	return cfg.RarityPrices[it.Rarity]
}

func view(it store.Item, cfg economy.Config) Item {
	v := Item{
		Key: it.Key, Slot: it.Slot, Rarity: it.Rarity, NameUz: it.NameUz, NameRu: it.NameRu,
		Source: it.Source, ShardOK: it.ShardOk, Assets: it.Assets,
	}
	if it.LevelReq != nil {
		v.LevelReq = int(*it.LevelReq)
	}
	if it.Source == "shop" {
		p := priceOf(it, cfg)
		v.Price = &p
	}
	return v
}

// Catalog lists every active item.
func (s *Service) Catalog(ctx context.Context) ([]Item, error) {
	rows, err := s.q.ListItems(ctx)
	if err != nil {
		return nil, err
	}
	cfg := s.settings.Get(ctx)
	out := make([]Item, 0, len(rows))
	for _, r := range rows {
		out = append(out, view(r, cfg))
	}
	return out, nil
}

// Loadout maps a slot to an item key; "" leaves an optional slot empty.
type Loadout map[string]string

// LookPart is one worn item with the art needed to draw it.
type LookPart struct {
	Key    string          `json:"key"`
	Assets json.RawMessage `json:"assets"`
}

// Look is a resolved loadout: enough to draw the avatar without the catalog.
type Look map[string]LookPart

// State is the wardrobe view of one user.
type State struct {
	Loadout Loadout  `json:"loadout"` // what is worn now (defaults filled in)
	Look    Look     `json:"look"`
	Owned   []string `json:"owned"` // non-default items the user owns
	VIP     bool     `json:"vip"`   // VIP items are wearable
}

// wardrobe is what a user may wear.
type wardrobe struct {
	items map[string]store.Item // every active item by key
	owned map[string]bool
	vip   bool
}

func (w wardrobe) wearable(it store.Item) bool {
	switch it.Source {
	case "default":
		return true
	case "vip":
		return w.vip || w.owned[it.Key]
	}
	return w.owned[it.Key]
}

func (s *Service) wardrobe(ctx context.Context, q store.Querier, userID int64) (wardrobe, []string, error) {
	rows, err := q.ListItems(ctx)
	if err != nil {
		return wardrobe{}, nil, err
	}
	w := wardrobe{items: make(map[string]store.Item, len(rows)), owned: map[string]bool{}}
	for _, r := range rows {
		w.items[r.Key] = r
	}
	keys, err := q.ListUserItemKeys(ctx, userID)
	if err != nil {
		return wardrobe{}, nil, err
	}
	for _, k := range keys {
		w.owned[k] = true
	}
	tier, err := economy.OwnerTier(ctx, q, economy.UserOwner(userID), s.now())
	if err != nil {
		return wardrobe{}, nil, err
	}
	w.vip = tier == economy.TierVIP
	return w, keys, nil
}

// defaults picks the starting look of a user: one default item per slot,
// varied by user id so that ghosts in the city do not all look alike.
func (w wardrobe) defaults(userID int64) Loadout {
	bySlot := map[string][]store.Item{}
	for _, it := range w.items {
		if it.Source == "default" {
			bySlot[it.Slot] = append(bySlot[it.Slot], it)
		}
	}
	out := Loadout{}
	for slot, list := range bySlot {
		sortItems(list)
		h := fnv.New32a()
		h.Write([]byte(strconv.FormatInt(userID, 10) + ":" + slot))
		out[slot] = list[int(h.Sum32()%uint32(len(list)))].Key
	}
	return out
}

// resolve applies a stored loadout over the defaults, dropping items that
// are gone, in the wrong slot or no longer wearable (an expired VIP).
func (w wardrobe) resolve(userID int64, stored Loadout) Loadout {
	out := w.defaults(userID)
	for slot, key := range stored {
		if key == "" {
			if !required[slot] {
				delete(out, slot)
			}
			continue
		}
		if it, ok := w.items[key]; ok && it.Slot == slot && w.wearable(it) {
			out[slot] = key
		}
	}
	return out
}

func (w wardrobe) look(l Loadout) Look {
	out := make(Look, len(l))
	for slot, key := range l {
		if it, ok := w.items[key]; ok {
			out[slot] = LookPart{Key: key, Assets: it.Assets}
		}
	}
	return out
}

func loadStored(ctx context.Context, q store.Querier, userID int64) (Loadout, error) {
	raw, err := q.GetAvatar(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Loadout{}, nil
	}
	if err != nil {
		return nil, err
	}
	var l Loadout
	if err := json.Unmarshal(raw, &l); err != nil || l == nil {
		return Loadout{}, nil // a broken row shows the defaults
	}
	return l, nil
}

func (s *Service) state(ctx context.Context, q store.Querier, userID int64) (State, error) {
	w, keys, err := s.wardrobe(ctx, q, userID)
	if err != nil {
		return State{}, err
	}
	stored, err := loadStored(ctx, q, userID)
	if err != nil {
		return State{}, err
	}
	l := w.resolve(userID, stored)
	if keys == nil {
		keys = []string{}
	}
	return State{Loadout: l, Look: w.look(l), Owned: keys, VIP: w.vip}, nil
}

// State returns the user's wardrobe.
func (s *Service) State(ctx context.Context, userID int64) (State, error) {
	return s.state(ctx, s.q, userID)
}

// LookOf returns what a user wears, for the HUD and the profile.
func (s *Service) LookOf(ctx context.Context, userID int64) (any, error) {
	st, err := s.state(ctx, s.q, userID)
	if err != nil {
		return nil, err
	}
	return st.Look, nil
}

// SaveResult is the wardrobe after a save plus any quest progress it made.
type SaveResult struct {
	State   State             `json:"state"`
	Rewards *progress.Rewards `json:"rewards,omitempty"`
}

// Save validates and stores a new loadout. Slots left out of want keep what
// is worn now.
func (s *Service) Save(ctx context.Context, userID int64, want Loadout) (SaveResult, error) {
	var out SaveResult
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		w, keys, err := s.wardrobe(ctx, q, userID)
		if err != nil {
			return err
		}
		stored, err := loadStored(ctx, q, userID)
		if err != nil {
			return err
		}
		before := w.resolve(userID, stored)
		next := maps.Clone(stored)
		for slot, key := range want {
			if !validSlot(slot) {
				return ErrBadLoadout
			}
			if key == "" {
				if required[slot] {
					return ErrBadLoadout
				}
				next[slot] = ""
				continue
			}
			it, ok := w.items[key]
			if !ok || it.Slot != slot {
				return ErrBadLoadout
			}
			if !w.wearable(it) {
				return &LockedError{Key: key}
			}
			next[slot] = key
		}
		raw, err := json.Marshal(next)
		if err != nil {
			return err
		}
		if err := q.SaveAvatar(ctx, store.SaveAvatarParams{UserID: userID, Loadout: raw}); err != nil {
			return err
		}
		after := w.resolve(userID, next)
		if keys == nil {
			keys = []string{}
		}
		out.State = State{Loadout: after, Look: w.look(after), Owned: keys, VIP: w.vip}
		if s.game != nil && !maps.Equal(before, after) {
			qp, err := s.game.Track(ctx, q, userID, "outfit", 1)
			if err != nil {
				return err
			}
			if len(qp) > 0 {
				out.Rewards = &progress.Rewards{Quests: qp}
			}
		}
		return nil
	})
	return out, err
}

func validSlot(s string) bool {
	for _, v := range Slots {
		if v == s {
			return true
		}
	}
	return false
}

// Wearer is a stored loadout to show to other people.
type Wearer struct {
	UserID  int64
	Loadout json.RawMessage
	VIP     bool
}

// PublicLooks resolves loadouts for display to others (City ghosts). A
// loadout was checked when it was saved, so only items that are gone, and VIP
// items of a lapsed VIP, drop off.
func (s *Service) PublicLooks(ctx context.Context, q store.Querier, ws []Wearer) (map[int64]Look, error) {
	rows, err := q.ListItems(ctx)
	if err != nil {
		return nil, err
	}
	w := wardrobe{items: make(map[string]store.Item, len(rows)), owned: map[string]bool{}}
	for _, r := range rows {
		w.items[r.Key] = r
		if r.Source != "vip" {
			w.owned[r.Key] = true
		}
	}
	out := make(map[int64]Look, len(ws))
	for _, x := range ws {
		var stored Loadout
		if err := json.Unmarshal(x.Loadout, &stored); err != nil || stored == nil {
			stored = Loadout{}
		}
		w.vip = x.VIP
		out[x.UserID] = w.look(w.resolve(x.UserID, stored))
	}
	return out, nil
}
