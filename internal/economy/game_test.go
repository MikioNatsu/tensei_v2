package economy

import (
	"encoding/json"
	"testing"
)

func TestLevelCurve(t *testing.T) {
	g := DefaultGame
	for _, c := range []struct {
		xp    int64
		level int
		into  int64
	}{
		{0, 1, 0}, {74, 1, 74}, {75, 2, 0}, {174, 2, 99}, {175, 3, 0}, {80, 2, 5},
	} {
		if l, into := g.LevelFor(c.xp); l != c.level || into != c.into {
			t.Errorf("LevelFor(%d) = %d,%d want %d,%d", c.xp, l, into, c.level, c.into)
		}
	}
	for level, rank := range map[int]string{1: "E", 9: "E", 10: "D", 34: "C", 35: "B", 69: "A", 70: "S", 90: "SS", 200: "SS"} {
		if got := g.RankFor(level); got != rank {
			t.Errorf("RankFor(%d) = %s, want %s", level, got, rank)
		}
	}
	if g.Boost(TierVIP, 10) != 15 || g.Boost(TierPremium, 10) != 13 || g.Boost(TierFree, 10) != 10 {
		t.Errorf("boost: %d %d %d", g.Boost(TierVIP, 10), g.Boost(TierPremium, 10), g.Boost(TierFree, 10))
	}
	if g.LevelUpNeonFor(2) != 40 || g.LevelUpNeonFor(40) != 500 {
		t.Errorf("level-up neon: %d %d", g.LevelUpNeonFor(2), g.LevelUpNeonFor(40))
	}
	if r := g.StreakReward(7); r.Crystals != 10 || r.Shards != 1 || !g.StreakReward(8).Empty() {
		t.Errorf("streak reward: %+v", r)
	}
}

func TestParseGameConfig(t *testing.T) {
	cfg, problems := Parse(map[string]json.RawMessage{
		"xp.ranks":                  json.RawMessage(`[{"rank":"E","from":2}]`), // must start at level 1
		"streak.rewards":            json.RawMessage(`[{"neon":1}]`),            // must have 7 days
		"subs.xp_boost":             json.RawMessage(`{"free":1,"premium":2,"vip":3}`),
		"referral.max_friend_tg_id": json.RawMessage(`7000000000`),
		"quests.counts":             json.RawMessage(`{"daily":4,"weekly":6}`),
	})
	if !hasProblem(problems, "xp.ranks") || len(cfg.Game.Ranks) != len(DefaultGame.Ranks) {
		t.Fatalf("ranks: %v", problems)
	}
	if !hasProblem(problems, "streak.rewards") || len(cfg.Game.Streak) != 7 {
		t.Fatalf("streak: %v", problems)
	}
	if cfg.Game.XPBoost[TierVIP] != 3 || cfg.Game.MaxFriendTgID != 7000000000 || cfg.Game.Quests.Daily != 4 {
		t.Fatalf("parsed: %+v", cfg.Game)
	}
	if DefaultGame.XPBoost[TierVIP] != 1.5 {
		t.Fatal("parsing must not change the defaults")
	}
}
