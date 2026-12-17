// Package economy owns energy, currencies and the ledger. Every number comes
// from the economy_config table (see Config); nothing here is hardcoded except
// the fallbacks used when a row is missing or invalid.
package economy

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// Config is the typed view of economy_config. Only keys used so far are mapped;
// each phase adds the ones it needs.
type Config struct {
	EpisodeCost        int // energy per episode
	MaxGuest           int
	MaxUser            int
	RegenEvery         time.Duration
	UnlockFor          time.Duration
	OverflowMultiplier int
	LevelBonusEvery    int
	LevelBonusCap      int
	SignupBonus        int
	EarlyHours         int // VIP-only window for new episodes
	CompletePercent    int // watched share that counts as completed

	// Phase 2: money.
	CrystalPacks        []CrystalPack
	SubPricesSom        Prices // tier -> months -> so'm
	SubPricesCrystal    Prices // tier -> months -> crystals
	MonthDays           int    // days in one subscription month
	EarlyUnlockCrystals int    // crystals for a non-VIP to open an early episode
	VIPMonthlyCrystals  int
	NeonRefill          NeonRefill
	CrystalRefill       CrystalRefill
	Sponsor             SponsorRule
	PendingHours        int // unpaid orders expire after this

	// Phase 3: game layer.
	Game Game

	// Phase 4: shop.
	RarityPrices  map[string]Price // default item price by rarity
	RotationSlots int              // items in the weekly rotating shop

	// Phase 5: city.
	CityGhosts CityGhosts

	// Phase 6: bot.
	BotLoginMinutes int             // a website login through the bot stays open this long
	NotifyKinds     map[string]bool // notification kind -> on for users who did not choose
	NotifyRules     NotifyRules

	// Phase 8: comments and the schedule.
	Comments     CommentRules
	ScheduleDays int // days on the airing schedule, today included
	Yuuki        YuukiRules
}

// YuukiRules limit the Yuuki Café chat.
type YuukiRules struct {
	Daily     map[Tier]int `json:"daily"`      // messages per Tashkent day by tier
	MaxLength int          `json:"max_length"` // longest message, in characters
	History   int          `json:"history"`    // earlier messages sent to the model with a question
	KeepDays  int          `json:"keep_days"`  // chats older than this are deleted
}

// CommentRules limit comments.
type CommentRules struct {
	MaxLength        int `json:"max_length"`         // longest body, in characters
	PerHour          int `json:"per_hour"`           // posts per user per rolling hour
	MinLevel         int `json:"min_level"`          // level needed to post
	HideAfterReports int `json:"hide_after_reports"` // distinct reports that hide a comment until reviewed
}

// NotifyKindList is every bot notification kind, in menu order.
var NotifyKindList = []string{"episode", "energy", "streak", "subscription", "vip", "quests"}

// NotifyRules says when reminders go out and how fast the bot sends.
type NotifyRules struct {
	StreakHour int   `json:"streak_hour"` // Tashkent hour of the "streak breaks tonight" reminder
	QuestsHour int   `json:"quests_hour"` // Tashkent hour of the "new quests" note
	SubDays    []int `json:"sub_days"`    // remind this many days before Premium/VIP ends
	PerRun     int   `json:"per_run"`     // messages sent per worker run
	PerSecond  int   `json:"per_second"`  // send rate (Telegram allows about 30/s)
}

// NotifyOn reports whether kind is on for a user whose own choices are prefs.
func (c Config) NotifyOn(kind string, prefs map[string]bool) bool {
	if v, ok := prefs[kind]; ok {
		return v
	}
	return c.NotifyKinds[kind]
}

// CityGhosts bounds the ghost avatars in the City.
type CityGhosts struct {
	Max   int `json:"max"`
	Hours int `json:"hours"`
}

// Price is an item price in exactly one currency.
type Price struct {
	Neon     int `json:"neon,omitempty"`
	Crystals int `json:"crystals,omitempty"`
}

// Valid reports whether exactly one currency is set and positive.
func (p Price) Valid() bool {
	return (p.Neon > 0) != (p.Crystals > 0) && p.Neon >= 0 && p.Crystals >= 0
}

// CrystalPack is a crystal bundle sold for so'm.
type CrystalPack struct {
	Key      string `json:"key"`
	Crystals int    `json:"crystals"`
	Som      int64  `json:"som"`
}

// Prices maps tier -> months -> price.
type Prices map[Tier]map[int]int64

// Price returns the price of months of tier, ok=false when not sold.
func (p Prices) Price(t Tier, months int) (int64, bool) {
	v, ok := p[t][months]
	return v, ok && v > 0
}

// NeonRefill sells energy for Neon, a few times per day.
type NeonRefill struct {
	Amount int `json:"amount"`
	Price  int `json:"price"`
	Daily  int `json:"daily"`
}

// CrystalRefill sells +Amount energy for Price, or a full bar for FullPrice.
type CrystalRefill struct {
	Amount    int `json:"amount"`
	Price     int `json:"price"`
	FullPrice int `json:"full_price"`
}

// SponsorRule is the energy reward for a sponsor clip.
type SponsorRule struct {
	Reward     int `json:"reward"`
	Daily      int `json:"daily"`
	MinSeconds int `json:"min_seconds"`
}

// Defaults mirror the seed rows in db/migrations/000002_economy.up.sql.
var Defaults = Config{
	EpisodeCost:        3,
	MaxGuest:           3,
	MaxUser:            8,
	RegenEvery:         120 * time.Minute,
	UnlockFor:          48 * time.Hour,
	OverflowMultiplier: 2,
	LevelBonusEvery:    10,
	LevelBonusCap:      5,
	SignupBonus:        3,
	EarlyHours:         12,
	CompletePercent:    70,

	CrystalPacks: []CrystalPack{
		{Key: "c30", Crystals: 30, Som: 3000}, {Key: "c100", Crystals: 100, Som: 10000},
		{Key: "c520", Crystals: 520, Som: 50000}, {Key: "c1100", Crystals: 1100, Som: 100000},
	},
	SubPricesSom: Prices{
		TierPremium: {1: 19000, 3: 51000, 6: 91000, 12: 159000},
		TierVIP:     {1: 39000, 3: 105000, 6: 187000, 12: 327000},
	},
	SubPricesCrystal: Prices{
		TierPremium: {1: 190, 3: 510, 6: 910, 12: 1590},
		TierVIP:     {1: 390, 3: 1050, 6: 1870, 12: 3270},
	},
	MonthDays:           30,
	EarlyUnlockCrystals: 15,
	VIPMonthlyCrystals:  100,
	NeonRefill:          NeonRefill{Amount: 3, Price: 150, Daily: 2},
	CrystalRefill:       CrystalRefill{Amount: 3, Price: 15, FullPrice: 25},
	Sponsor:             SponsorRule{Reward: 3, Daily: 2, MinSeconds: 15},
	PendingHours:        24,

	Game: DefaultGame,

	RarityPrices: map[string]Price{
		"common": {Neon: 300}, "rare": {Neon: 1200}, "epic": {Crystals: 80}, "legendary": {Crystals: 200},
	},
	RotationSlots: 6,
	CityGhosts:    CityGhosts{Max: 24, Hours: 24},

	BotLoginMinutes: 5,
	NotifyKinds:     map[string]bool{"episode": true, "energy": true, "streak": true, "subscription": true, "vip": true, "quests": false},
	NotifyRules:     NotifyRules{StreakHour: 20, QuestsHour: 10, SubDays: []int{3, 1}, PerRun: 500, PerSecond: 20},

	Comments:     CommentRules{MaxLength: 1000, PerHour: 20, MinLevel: 1, HideAfterReports: 3},
	ScheduleDays: 7,
	Yuuki: YuukiRules{
		Daily:     map[Tier]int{TierFree: 20, TierPremium: 50, TierVIP: 100},
		MaxLength: 500, History: 6, KeepDays: 30,
	},
}

// Parse builds a Config from economy_config rows. Missing or invalid keys keep
// their default and are reported in problems (the config still loads).
func Parse(rows map[string]json.RawMessage) (cfg Config, problems []string) {
	cfg = Defaults
	posInt := func(key string, dst *int) {
		raw, ok := rows[key]
		if !ok {
			problems = append(problems, key+": missing")
			return
		}
		var v int
		if err := json.Unmarshal(raw, &v); err != nil || v <= 0 {
			problems = append(problems, fmt.Sprintf("%s: want a positive integer, got %s", key, raw))
			return
		}
		*dst = v
	}
	posInt("energy.episode_cost", &cfg.EpisodeCost)
	posInt("energy.max_guest", &cfg.MaxGuest)
	posInt("energy.max_user", &cfg.MaxUser)
	posInt("energy.overflow_multiplier", &cfg.OverflowMultiplier)
	posInt("energy.signup_bonus", &cfg.SignupBonus)
	posInt("subs.early_hours", &cfg.EarlyHours)
	posInt("watch.complete_percent", &cfg.CompletePercent)

	regen, unlock := int(Defaults.RegenEvery/time.Minute), int(Defaults.UnlockFor/time.Hour)
	posInt("energy.regen_minutes", &regen)
	posInt("energy.unlock_hours", &unlock)
	cfg.RegenEvery, cfg.UnlockFor = time.Duration(regen)*time.Minute, time.Duration(unlock)*time.Hour

	if raw, ok := rows["energy.level_bonus"]; ok {
		var lb struct {
			Every int `json:"every_levels"`
			Cap   int `json:"cap"`
		}
		if err := json.Unmarshal(raw, &lb); err != nil || lb.Every <= 0 || lb.Cap < 0 {
			problems = append(problems, fmt.Sprintf("energy.level_bonus: invalid %s", raw))
		} else {
			cfg.LevelBonusEvery, cfg.LevelBonusCap = lb.Every, lb.Cap
		}
	} else {
		problems = append(problems, "energy.level_bonus: missing")
	}
	posInt("subs.month_days", &cfg.MonthDays)
	posInt("subs.early_unlock_crystals", &cfg.EarlyUnlockCrystals)
	posInt("subs.vip_monthly_crystals", &cfg.VIPMonthlyCrystals)
	posInt("payments.pending_hours", &cfg.PendingHours)
	parseMoney(rows, &cfg, &problems)
	parseGame(rows, &cfg.Game, &problems)
	object(rows, "shop.rarity_prices", &cfg.RarityPrices, func(m map[string]Price) bool {
		for _, r := range []string{"common", "rare", "epic", "legendary"} {
			if !m[r].Valid() {
				return false
			}
		}
		return true
	}, &problems)
	object(rows, "shop.rotation_slots", &cfg.RotationSlots, func(v int) bool { return v > 0 && v <= 24 }, &problems)
	object(rows, "city.ghosts", &cfg.CityGhosts, func(g CityGhosts) bool {
		return g.Max >= 0 && g.Max <= 100 && g.Hours > 0 && g.Hours <= 24*7
	}, &problems)
	object(rows, "comments.rules", &cfg.Comments, func(c CommentRules) bool {
		return c.MaxLength >= 10 && c.MaxLength <= 2000 && c.PerHour > 0 && c.PerHour <= 600 &&
			c.MinLevel >= 0 && c.HideAfterReports > 0
	}, &problems)
	object(rows, "schedule.days", &cfg.ScheduleDays, func(v int) bool { return v >= 1 && v <= 14 }, &problems)
	object(rows, "yuuki.rules", &cfg.Yuuki, func(y YuukiRules) bool {
		for _, t := range []Tier{TierFree, TierPremium, TierVIP} {
			if n, ok := y.Daily[t]; !ok || n < 0 || n > 10000 {
				return false
			}
		}
		return len(y.Daily) == 3 && y.MaxLength >= 20 && y.MaxLength <= 2000 &&
			y.History >= 0 && y.History <= 20 && y.KeepDays >= 1 && y.KeepDays <= 365
	}, &problems)
	object(rows, "bot.login_minutes", &cfg.BotLoginMinutes, func(v int) bool { return v >= 1 && v <= 60 }, &problems)
	object(rows, "notify.kinds", &cfg.NotifyKinds, func(m map[string]bool) bool {
		for _, k := range NotifyKindList {
			if _, ok := m[k]; !ok {
				return false
			}
		}
		return len(m) == len(NotifyKindList)
	}, &problems)
	object(rows, "notify.rules", &cfg.NotifyRules, func(r NotifyRules) bool {
		for _, d := range r.SubDays {
			if d < 1 || d > 30 {
				return false
			}
		}
		return r.StreakHour >= 0 && r.StreakHour <= 23 && r.QuestsHour >= 0 && r.QuestsHour <= 23 &&
			r.PerRun > 0 && r.PerRun <= 5000 && r.PerSecond > 0 && r.PerSecond <= 30
	}, &problems)

	if cfg.CompletePercent > 100 {
		problems = append(problems, "watch.complete_percent: above 100")
		cfg.CompletePercent = Defaults.CompletePercent
	}
	return cfg, problems
}

// Source loads economy_config rows.
type Source interface {
	ListEconomyConfig(ctx context.Context) ([]store.EconomyConfig, error)
}

// Settings caches the parsed config and reloads it at most every TTL, so admin
// changes apply within TTL without a restart.
type Settings struct {
	src Source
	log *slog.Logger
	ttl time.Duration
	now func() time.Time

	mu       sync.Mutex
	cfg      Config
	loadedAt time.Time
}

func NewSettings(src Source, log *slog.Logger, ttl time.Duration) *Settings {
	return &Settings{src: src, log: log, ttl: ttl, now: time.Now}
}

// Get returns the current config. If a reload fails the last good config (or
// Defaults) is used, so a database hiccup never breaks the economy.
func (s *Settings) Get(ctx context.Context) Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loadedAt.IsZero() && s.now().Sub(s.loadedAt) < s.ttl {
		return s.cfg
	}
	rows, err := s.src.ListEconomyConfig(ctx)
	if err != nil {
		s.log.Warn("economy config reload failed; keeping previous", "err", err)
		if s.loadedAt.IsZero() {
			return Defaults
		}
		return s.cfg
	}
	m := make(map[string]json.RawMessage, len(rows))
	for _, r := range rows {
		m[r.Key] = r.Value
	}
	cfg, problems := Parse(m)
	for _, p := range problems {
		s.log.Warn("economy config problem; using default", "problem", p)
	}
	s.cfg, s.loadedAt = cfg, s.now()
	return cfg
}

// Invalidate forces the next Get to reload (call after an admin edit).
func (s *Settings) Invalidate() {
	s.mu.Lock()
	s.loadedAt = time.Time{}
	s.mu.Unlock()
}

// MaxForUser is a free user's max energy including level milestone bonuses.
func (c Config) MaxForUser(bonus int) int {
	if bonus > c.LevelBonusCap {
		bonus = c.LevelBonusCap
	}
	if bonus < 0 {
		bonus = 0
	}
	return c.MaxUser + bonus
}

// object decodes rows[key] into dst when valid(dst) holds; otherwise the
// default stays and the problem is reported.
func object[T any](rows map[string]json.RawMessage, key string, dst *T, valid func(T) bool, problems *[]string) {
	raw, ok := rows[key]
	if !ok {
		*problems = append(*problems, key+": missing")
		return
	}
	var v T
	if err := json.Unmarshal(raw, &v); err != nil || !valid(v) {
		*problems = append(*problems, fmt.Sprintf("%s: invalid %s", key, raw))
		return
	}
	*dst = v
}

func parseMoney(rows map[string]json.RawMessage, cfg *Config, problems *[]string) {
	object(rows, "crystal.packs", &cfg.CrystalPacks, func(ps []CrystalPack) bool {
		seen := map[string]bool{}
		for _, p := range ps {
			if p.Key == "" || seen[p.Key] || p.Crystals <= 0 || p.Som <= 0 {
				return false
			}
			seen[p.Key] = true
		}
		return len(ps) > 0
	}, problems)
	validPrices := func(p Prices) bool {
		for t, byMonths := range p {
			if t != TierPremium && t != TierVIP {
				return false
			}
			for m, v := range byMonths {
				if m <= 0 || v <= 0 {
					return false
				}
			}
		}
		_, prem := p.Price(TierPremium, 1)
		_, vip := p.Price(TierVIP, 1)
		return prem && vip // the 1-month prices set the upgrade rate
	}
	object(rows, "subs.prices_som", &cfg.SubPricesSom, validPrices, problems)
	object(rows, "subs.prices_crystal", &cfg.SubPricesCrystal, validPrices, problems)
	object(rows, "energy.neon_refill", &cfg.NeonRefill, func(r NeonRefill) bool {
		return r.Amount > 0 && r.Price > 0 && r.Daily >= 0
	}, problems)
	object(rows, "energy.crystal_refill", &cfg.CrystalRefill, func(r CrystalRefill) bool {
		return r.Amount > 0 && r.Price > 0 && r.FullPrice > 0
	}, problems)
	object(rows, "energy.sponsor", &cfg.Sponsor, func(r SponsorRule) bool {
		return r.Reward > 0 && r.Daily >= 0 && r.MinSeconds > 0
	}, problems)
}

// Pack finds a crystal pack by key.
func (c Config) Pack(key string) (CrystalPack, bool) {
	for _, p := range c.CrystalPacks {
		if p.Key == key {
			return p, true
		}
	}
	return CrystalPack{}, false
}
