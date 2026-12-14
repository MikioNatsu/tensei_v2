package economy

import (
	"encoding/json"
	"fmt"
	"math"
)

// Game is the game-layer part of the config (phase 3): XP, levels, ranks,
// Neon caps, the login streak, referrals and quest counts.
type Game struct {
	XP            XPRewards
	XPDailyCaps   map[string]int
	Curve         LevelCurve
	XPBoost       map[Tier]float64
	Ranks         []Rank
	NeonDailyCap  int // Neon per Tashkent day from watching
	NeonEpisode   int // Neon per completed episode
	NeonLevelUp   LevelUpNeon
	Streak        []Reward // day 1..7
	ShardsPerEpic int
	Referral      ReferralRule
	MaxFriendTgID int64 // 0 = no account-age check
	Quests        QuestCounts
}

// XPRewards is the XP per action before the tier boost.
type XPRewards struct {
	EpisodeComplete int `json:"episode_complete"`
	AnimeFinish     int `json:"anime_finish"`
	DailyLogin      int `json:"daily_login"`
	StreakDayBonus  int `json:"streak_day_bonus"`
	Comment         int `json:"comment"`
	Rating          int `json:"rating"`
	Review          int `json:"review"`
	Referral        int `json:"referral"`
}

// LevelCurve: XP from level L to L+1 is Base + PerLevel*L.
type LevelCurve struct {
	Base     int `json:"base"`
	PerLevel int `json:"per_level"`
}

// Rank is a Hunter rank that starts at level From.
type Rank struct {
	Rank string `json:"rank"`
	From int    `json:"from"`
}

// LevelUpNeon: reaching level L pays min(PerLevel*L, Cap) Neon.
type LevelUpNeon struct {
	PerLevel int `json:"per_level"`
	Cap      int `json:"cap"`
}

// Reward is a bundle paid by a quest, a streak day or a referral.
type Reward struct {
	Neon     int `json:"neon,omitempty"`
	Energy   int `json:"energy,omitempty"`
	XP       int `json:"xp,omitempty"`
	Crystals int `json:"crystals,omitempty"`
	Shards   int `json:"shards,omitempty"`
}

// Empty reports whether the reward pays nothing.
func (r Reward) Empty() bool { return r == Reward{} }

func (r Reward) valid() bool {
	return r.Neon >= 0 && r.Energy >= 0 && r.XP >= 0 && r.Crystals >= 0 && r.Shards >= 0 && !r.Empty()
}

// ReferralRule: a friend who signs up through a link and completes
// MinEpisodes pays Inviter and Friend; every PremiumBonus.Friends qualified
// friends give the inviter PremiumBonus.Days of Premium.
type ReferralRule struct {
	MinEpisodes  int    `json:"min_episodes"`
	Inviter      Reward `json:"inviter"`
	Friend       Reward `json:"friend"`
	PremiumBonus struct {
		Friends int `json:"friends"`
		Days    int `json:"days"`
	} `json:"premium_bonus"`
}

// QuestCounts is how many quests are handed out per day and per week.
type QuestCounts struct {
	Daily  int `json:"daily"`
	Weekly int `json:"weekly"`
}

// DefaultGame mirrors the seed rows in migrations 000002 and 000007.
var DefaultGame = Game{
	XP:          XPRewards{EpisodeComplete: 10, AnimeFinish: 50, DailyLogin: 10, StreakDayBonus: 2, Comment: 2, Rating: 3, Review: 15, Referral: 100},
	XPDailyCaps: map[string]int{"comment": 10, "rating": 5, "review": 1},
	Curve:       LevelCurve{Base: 50, PerLevel: 25},
	XPBoost:     map[Tier]float64{TierFree: 1, TierPremium: 1.25, TierVIP: 1.5},
	Ranks: []Rank{
		{"E", 1}, {"D", 10}, {"C", 20}, {"B", 35}, {"A", 50}, {"S", 70}, {"SS", 90},
	},
	NeonDailyCap: 400,
	NeonEpisode:  5,
	NeonLevelUp:  LevelUpNeon{PerLevel: 20, Cap: 500},
	Streak: []Reward{
		{Neon: 20}, {Energy: 3}, {Neon: 30}, {Energy: 3}, {Neon: 50}, {Energy: 3}, {Crystals: 10, Shards: 1},
	},
	ShardsPerEpic: 4,
	Referral: func() ReferralRule {
		r := ReferralRule{MinEpisodes: 3, Inviter: Reward{Neon: 50, XP: 100, Energy: 3}, Friend: Reward{Energy: 3}}
		r.PremiumBonus.Friends, r.PremiumBonus.Days = 5, 3
		return r
	}(),
	MaxFriendTgID: 0,
	Quests:        QuestCounts{Daily: 3, Weekly: 5},
}

func parseGame(rows map[string]json.RawMessage, g *Game, problems *[]string) {
	object(rows, "xp.rewards", &g.XP, func(x XPRewards) bool {
		return x.EpisodeComplete >= 0 && x.AnimeFinish >= 0 && x.DailyLogin >= 0 && x.StreakDayBonus >= 0 &&
			x.Comment >= 0 && x.Rating >= 0 && x.Review >= 0 && x.Referral >= 0
	}, problems)
	object(rows, "xp.daily_caps", &g.XPDailyCaps, func(m map[string]int) bool {
		for _, v := range m {
			if v < 0 {
				return false
			}
		}
		return true
	}, problems)
	object(rows, "xp.level_curve", &g.Curve, func(c LevelCurve) bool {
		return c.Base > 0 && c.PerLevel >= 0
	}, problems)
	object(rows, "subs.xp_boost", &g.XPBoost, func(m map[Tier]float64) bool {
		for _, t := range []Tier{TierFree, TierPremium, TierVIP} {
			if v, ok := m[t]; !ok || v <= 0 || v > 10 {
				return false
			}
		}
		return true
	}, problems)
	object(rows, "xp.ranks", &g.Ranks, func(rs []Rank) bool {
		if len(rs) == 0 || rs[0].From != 1 {
			return false
		}
		for i, r := range rs {
			if r.Rank == "" || (i > 0 && r.From <= rs[i-1].From) {
				return false
			}
		}
		return true
	}, problems)
	posInt := func(key string, dst *int) {
		object(rows, key, dst, func(v int) bool { return v > 0 }, problems)
	}
	posInt("neon.daily_cap", &g.NeonDailyCap)
	posInt("neon.episode_complete", &g.NeonEpisode)
	posInt("streak.shards_per_epic", &g.ShardsPerEpic)
	object(rows, "neon.level_up", &g.NeonLevelUp, func(l LevelUpNeon) bool {
		return l.PerLevel >= 0 && l.Cap >= 0
	}, problems)
	object(rows, "streak.rewards", &g.Streak, func(rs []Reward) bool {
		if len(rs) != 7 {
			return false
		}
		for _, r := range rs {
			if !r.valid() {
				return false
			}
		}
		return true
	}, problems)
	object(rows, "referral", &g.Referral, func(r ReferralRule) bool {
		return r.MinEpisodes > 0 && r.PremiumBonus.Friends >= 0 && r.PremiumBonus.Days >= 0 &&
			(r.Inviter.Empty() || r.Inviter.valid()) && (r.Friend.Empty() || r.Friend.valid())
	}, problems)
	object(rows, "referral.max_friend_tg_id", &g.MaxFriendTgID, func(v int64) bool { return v >= 0 }, problems)
	object(rows, "quests.counts", &g.Quests, func(c QuestCounts) bool {
		return c.Daily >= 0 && c.Weekly >= 0 && c.Daily <= 10 && c.Weekly <= 20
	}, problems)
}

// XPToNext is the XP needed to go from level to level+1.
func (g Game) XPToNext(level int) int64 {
	return int64(g.Curve.Base) + int64(g.Curve.PerLevel)*int64(level)
}

// LevelFor returns the level reached with totalXP and the XP collected inside
// that level. Levels start at 1.
func (g Game) LevelFor(totalXP int64) (level int, into int64) {
	level, into = 1, totalXP
	for level < 1000 {
		need := g.XPToNext(level)
		if into < need {
			break
		}
		into -= need
		level++
	}
	return level, into
}

// RankFor returns the Hunter rank of a level.
func (g Game) RankFor(level int) string {
	rank := g.Ranks[0].Rank
	for _, r := range g.Ranks {
		if level >= r.From {
			rank = r.Rank
		}
	}
	return rank
}

// Boost applies the tier's XP multiplier, rounding to the nearest whole XP
// (never below 1 for a positive base).
func (g Game) Boost(t Tier, base int) int {
	m, ok := g.XPBoost[t]
	if !ok {
		m = 1
	}
	v := int(math.Round(float64(base) * m))
	if base > 0 && v < 1 {
		v = 1
	}
	return v
}

// LevelUpNeonFor is the Neon paid for reaching level.
func (g Game) LevelUpNeonFor(level int) int {
	return min(g.NeonLevelUp.PerLevel*level, g.NeonLevelUp.Cap)
}

// StreakReward returns the reward of cycle day (1..7).
func (g Game) StreakReward(day int) Reward {
	if day < 1 || day > len(g.Streak) {
		return Reward{}
	}
	return g.Streak[day-1]
}

func (r Reward) String() string {
	return fmt.Sprintf("neon=%d energy=%d xp=%d crystals=%d shards=%d", r.Neon, r.Energy, r.XP, r.Crystals, r.Shards)
}
