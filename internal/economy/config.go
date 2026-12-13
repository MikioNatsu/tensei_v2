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
