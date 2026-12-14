package progress

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// refAlphabet avoids look-alike characters (0/o, 1/l/i).
const refAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

func newRefCode() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = refAlphabet[int(b[i])%len(refAlphabet)]
	}
	return string(b)
}

// ValidRefCode reports whether s looks like a referral code.
func ValidRefCode(s string) bool {
	if len(s) < 4 || len(s) > 32 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune(refAlphabet, c) {
			return false
		}
	}
	return true
}

// OnSignup links a brand-new user to the inviter whose code they came with.
// Unknown codes are ignored. Runs inside the login transaction.
func (s *Service) OnSignup(ctx context.Context, q store.Querier, userID int64, code string) error {
	code = strings.ToLower(strings.TrimSpace(code))
	if !ValidRefCode(code) {
		return nil
	}
	inviter, err := q.GetUserByRefCode(ctx, &code)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && inviter.ID == userID) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := q.SetReferredBy(ctx, store.SetReferredByParams{ID: userID, InviterID: &inviter.ID}); err != nil {
		return err
	}
	return q.InsertReferral(ctx, store.InsertReferralParams{FriendID: userID, InviterID: inviter.ID})
}

// qualifyReferral checks a pending referral when the friend completes an
// episode: after MinEpisodes it pays both sides, or rejects an account that
// is newer than the admin-set Telegram ID limit. Returns the friend's reward.
func qualifyReferral(ctx context.Context, q store.Querier, cfg economy.Config, friendID int64, now time.Time) (Rewards, error) {
	ref, err := q.GetPendingReferral(ctx, friendID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Rewards{}, nil
	}
	if err != nil {
		return Rewards{}, err
	}
	rule := cfg.Game.Referral
	done, err := q.CountCompletedEpisodes(ctx, friendID)
	if err != nil {
		return Rewards{}, err
	}
	if int(done) < rule.MinEpisodes {
		return Rewards{}, nil
	}
	if limit := cfg.Game.MaxFriendTgID; limit > 0 && ref.FriendTgID > limit {
		return Rewards{}, q.ResolveReferral(ctx, store.ResolveReferralParams{
			FriendID: friendID, Status: "rejected", Reason: "account_too_new", Now: now,
		})
	}
	if err := q.ResolveReferral(ctx, store.ResolveReferralParams{FriendID: friendID, Status: "qualified", Now: now}); err != nil {
		return Rewards{}, err
	}
	fid := fmt.Sprint(friendID)
	if _, err := pay(ctx, q, cfg, ref.InviterID, rule.Inviter, "referral", "referral", fid,
		fmt.Sprintf("ref:%d:inviter", friendID), now); err != nil {
		return Rewards{}, err
	}
	counts, err := q.CountReferrals(ctx, ref.InviterID)
	if err != nil {
		return Rewards{}, err
	}
	if b := rule.PremiumBonus; b.Friends > 0 && b.Days > 0 && int(counts.Qualified)%b.Friends == 0 {
		if _, err := economy.ApplySubscription(ctx, q, cfg, ref.InviterID, economy.SubGrant{
			Tier: economy.TierPremium, Days: b.Days, Source: "referral",
		}, now); err != nil {
			return Rewards{}, err
		}
	}
	return pay(ctx, q, cfg, friendID, rule.Friend, "referral", "referral", fid, fmt.Sprintf("ref:%d:friend", friendID), now)
}

// ReferralInfo is GET /me/referral.
type ReferralInfo struct {
	Code         string         `json:"code"`
	Pending      int            `json:"pending"`
	Qualified    int            `json:"qualified"`
	MinEpisodes  int            `json:"min_episodes"`
	Inviter      economy.Reward `json:"inviter"`
	Friend       economy.Reward `json:"friend"`
	BonusFriends int            `json:"bonus_friends"`
	BonusDays    int            `json:"bonus_days"`
	// ToBonus is how many more qualified friends until the next Premium days.
	ToBonus int `json:"to_bonus"`
}

// Referral returns the user's code (created on first use) and counts.
func (s *Service) Referral(ctx context.Context, userID int64) (ReferralInfo, error) {
	cfg := s.settings.Get(ctx)
	code, err := s.q.GetRefCode(ctx, userID)
	if err != nil {
		return ReferralInfo{}, err
	}
	for i := 0; code == nil && i < 5; i++ {
		c, err := s.q.SetRefCode(ctx, store.SetRefCodeParams{ID: userID, Code: ptr(newRefCode())})
		var pe *pgconn.PgError
		switch {
		case errors.As(err, &pe) && pe.Code == "23505": // taken: try another
		case errors.Is(err, pgx.ErrNoRows): // set concurrently
			code, err = s.q.GetRefCode(ctx, userID)
			if err != nil {
				return ReferralInfo{}, err
			}
		case err != nil:
			return ReferralInfo{}, err
		default:
			code = c
		}
	}
	if code == nil {
		return ReferralInfo{}, errors.New("progress: could not create a referral code")
	}
	counts, err := s.q.CountReferrals(ctx, userID)
	if err != nil {
		return ReferralInfo{}, err
	}
	rule := cfg.Game.Referral
	out := ReferralInfo{
		Code: *code, Pending: int(counts.Pending), Qualified: int(counts.Qualified),
		MinEpisodes: rule.MinEpisodes, Inviter: rule.Inviter, Friend: rule.Friend,
		BonusFriends: rule.PremiumBonus.Friends, BonusDays: rule.PremiumBonus.Days,
	}
	if f := rule.PremiumBonus.Friends; f > 0 {
		out.ToBonus = f - int(counts.Qualified)%f
	}
	return out, nil
}

func ptr[T any](v T) *T { return &v }
