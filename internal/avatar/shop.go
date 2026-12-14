package avatar

import (
	"cmp"
	"context"
	"errors"
	"hash/fnv"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

var rarityRank = map[string]int{"common": 0, "rare": 1, "epic": 2, "legendary": 3}

func sortItems(list []store.Item) {
	slices.SortFunc(list, func(a, b store.Item) int {
		return cmp.Or(cmp.Compare(rarityRank[a.Rarity], rarityRank[b.Rarity]), cmp.Compare(a.Sort, b.Sort), cmp.Compare(a.ID, b.ID))
	})
}

// ShopView is the shop for one viewer.
type ShopView struct {
	Week       string    `json:"week"`
	EndsAt     time.Time `json:"ends_at"` // when the rotation changes
	Rotation   []Item    `json:"rotation"`
	Permanent  []Item    `json:"permanent"`
	Shards     []Item    `json:"shards"`      // the shard catalog
	ShardPrice int       `json:"shard_price"` // shards per shard-catalog item
	Owned      []string  `json:"owned"`       // signed-in viewers
}

// pickRotation chooses a week's items: shuffled with the week as seed (so
// every server picks the same), last week's items last, then one legendary
// and a third epics when the pool has them, the rest rare or common.
func pickRotation(pool []store.Item, prev map[int32]bool, slots int, week string) []store.Item {
	items := slices.Clone(pool)
	h := fnv.New64a()
	h.Write([]byte(week))
	seed := h.Sum64()
	r := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	r.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
	slices.SortStableFunc(items, func(a, b store.Item) int {
		return cmp.Compare(b2i(prev[a.ID]), b2i(prev[b.ID]))
	})
	quota := map[string]int{"epic": slots / 3}
	if slots >= 4 {
		quota["legendary"] = 1
	}
	picked := make([]store.Item, 0, slots)
	used := map[int32]bool{}
	take := func(ok func(store.Item) bool) {
		for _, it := range items {
			if len(picked) >= slots {
				return
			}
			if !used[it.ID] && ok(it) {
				picked, used[it.ID] = append(picked, it), true
			}
		}
	}
	for _, rar := range []string{"legendary", "epic"} {
		n := quota[rar]
		take(func(it store.Item) bool {
			if it.Rarity != rar || n == 0 {
				return false
			}
			n--
			return true
		})
	}
	take(func(it store.Item) bool { return it.Rarity != "legendary" && it.Rarity != "epic" })
	take(func(store.Item) bool { return true })
	sortItems(picked)
	return picked
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// rotation returns this week's rotating items, choosing them on first view.
func (s *Service) rotation(ctx context.Context, q store.Querier, cfg economy.Config, now time.Time) ([]store.Item, error) {
	week := tz.WeekKey(now)
	rows, err := q.ListRotation(ctx, week)
	if err != nil || len(rows) > 0 {
		return rows, err
	}
	pool, err := q.RotationPool(ctx)
	if err != nil || len(pool) == 0 {
		return nil, err
	}
	prevRows, err := q.ListRotation(ctx, tz.WeekKey(tz.StartOfWeek(now).Add(-24*time.Hour)))
	if err != nil {
		return nil, err
	}
	prev := map[int32]bool{}
	for _, p := range prevRows {
		prev[p.ID] = true
	}
	for i, it := range pickRotation(pool, prev, cfg.RotationSlots, week) {
		if err := q.InsertRotation(ctx, store.InsertRotationParams{Week: week, Slot: int32(i), ItemID: it.ID}); err != nil {
			return nil, err
		}
	}
	return q.ListRotation(ctx, week)
}

// Shop returns the shop; userID 0 is a guest.
func (s *Service) Shop(ctx context.Context, userID int64) (ShopView, error) {
	cfg := s.settings.Get(ctx)
	now := s.now()
	rot, err := s.rotation(ctx, s.q, cfg, now)
	if err != nil {
		return ShopView{}, err
	}
	all, err := s.q.ListItems(ctx)
	if err != nil {
		return ShopView{}, err
	}
	v := ShopView{
		Week: tz.WeekKey(now), EndsAt: tz.StartOfWeek(now).AddDate(0, 0, 7),
		Rotation: []Item{}, Permanent: []Item{}, Shards: []Item{}, Owned: []string{},
		ShardPrice: cfg.Game.ShardsPerEpic,
	}
	for _, it := range rot {
		v.Rotation = append(v.Rotation, view(it, cfg))
	}
	sortItems(all)
	for _, it := range all {
		if it.Source == "shop" && it.Permanent {
			v.Permanent = append(v.Permanent, view(it, cfg))
		}
		if it.ShardOk {
			v.Shards = append(v.Shards, view(it, cfg))
		}
	}
	if userID > 0 {
		if v.Owned, err = s.q.ListUserItemKeys(ctx, userID); err != nil {
			return ShopView{}, err
		}
		if v.Owned == nil {
			v.Owned = []string{}
		}
	}
	return v, nil
}

// Purchase is the result of a buy or a shard redemption.
type Purchase struct {
	Item     Item             `json:"item"`
	Balances economy.Balances `json:"balances"`
}

func (s *Service) acquire(ctx context.Context, userID int64, key string, pick func(q store.Querier, cfg economy.Config, it store.Item) (economy.Currency, int64, string, error)) (Purchase, error) {
	var out Purchase
	cfg := s.settings.Get(ctx)
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		it, err := q.GetItemByKey(ctx, key)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoItem
		}
		if err != nil {
			return err
		}
		cur, cost, via, err := pick(q, cfg, it)
		if err != nil {
			return err
		}
		if _, err := q.GrantItem(ctx, store.GrantItemParams{UserID: userID, ItemID: it.ID, AcquiredVia: via}); errors.Is(err, pgx.ErrNoRows) {
			return ErrOwned
		} else if err != nil {
			return err
		}
		reason := "shop_buy"
		if via == "shards" {
			reason = "shard_redeem"
		}
		// Owning the item is the guard against paying twice: the grant and the
		// charge commit together.
		if _, err := economy.Change(ctx, q, userID, cur, -cost, economy.Entry{Reason: reason, RefType: "item", RefID: it.Key}); err != nil {
			return err
		}
		if out.Balances, err = economy.GetBalances(ctx, q, userID); err != nil {
			return err
		}
		out.Item = view(it, cfg)
		return nil
	})
	return out, err
}

// Buy sells a shop item that is on sale this week.
func (s *Service) Buy(ctx context.Context, userID int64, key string) (Purchase, error) {
	week := tz.WeekKey(s.now())
	return s.acquire(ctx, userID, key, func(q store.Querier, cfg economy.Config, it store.Item) (economy.Currency, int64, string, error) {
		if it.Source != "shop" {
			return "", 0, "", ErrNotForSale
		}
		if _, err := s.rotation(ctx, q, cfg, s.now()); err != nil {
			return "", 0, "", err
		}
		ok, err := q.OnSaleThisWeek(ctx, store.OnSaleThisWeekParams{ItemID: it.ID, Week: week})
		if err != nil {
			return "", 0, "", err
		}
		p := priceOf(it, cfg)
		if !ok || !p.Valid() {
			return "", 0, "", ErrNotForSale
		}
		if p.Neon > 0 {
			return economy.Neon, int64(p.Neon), "shop", nil
		}
		return economy.Crystals, int64(p.Crystals), "shop", nil
	})
}

// Redeem trades streak shards for an item from the shard catalog.
func (s *Service) Redeem(ctx context.Context, userID int64, key string) (Purchase, error) {
	return s.acquire(ctx, userID, key, func(_ store.Querier, cfg economy.Config, it store.Item) (economy.Currency, int64, string, error) {
		if !it.ShardOk || cfg.Game.ShardsPerEpic <= 0 {
			return "", 0, "", ErrNotForSale
		}
		return economy.Shards, int64(cfg.Game.ShardsPerEpic), "shards", nil
	})
}
