package economy

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// Tier is a viewer's subscription tier.
type Tier string

const (
	TierFree    Tier = "free"
	TierPremium Tier = "premium"
	TierVIP     Tier = "vip"
)

// ParseTier accepts only the paid tiers.
func ParseTier(s string) (Tier, bool) {
	switch t := Tier(s); t {
	case TierPremium, TierVIP:
		return t, true
	}
	return "", false
}

// Unlimited reports whether the tier has unlimited energy and no ads.
func (t Tier) Unlimited() bool { return t == TierPremium || t == TierVIP }

// Status is a user's subscription state at one moment.
type Status struct {
	Tier Tier `json:"tier"`
	// Until is when the current tier ends; with Premium queued after VIP,
	// PremiumUntil is later than VIPUntil.
	Until        *time.Time `json:"until"`
	PremiumUntil *time.Time `json:"premium_until"`
	VIPUntil     *time.Time `json:"vip_until"`
}

func statusOf(t store.UserTier, now time.Time) Status {
	s := Status{Tier: TierFree}
	if t.VipUntil != nil && t.VipUntil.After(now) {
		s.Tier, s.Until, s.VIPUntil = TierVIP, t.VipUntil, t.VipUntil
	}
	if t.PremiumUntil != nil && t.PremiumUntil.After(now) {
		s.PremiumUntil = t.PremiumUntil
		if s.Tier == TierFree {
			s.Tier, s.Until = TierPremium, t.PremiumUntil
		}
	}
	return s
}

// UserStatus reads a user's subscription state; no row means free.
func UserStatus(ctx context.Context, q store.Querier, userID int64, now time.Time) (Status, error) {
	t, err := q.GetUserTier(ctx, userID)
	if errors.Is(err, errNoRows) {
		return Status{Tier: TierFree}, nil
	}
	if err != nil {
		return Status{}, err
	}
	return statusOf(t, now), nil
}

// OwnerTier is the tier of an owner; guests are always free.
func OwnerTier(ctx context.Context, q store.Querier, o Owner, now time.Time) (Tier, error) {
	if !o.IsUser() {
		return TierFree, nil
	}
	s, err := UserStatus(ctx, q, o.UserID, now)
	return s.Tier, err
}

// SubGrant is a purchase (or gift) of subscription time.
type SubGrant struct {
	Tier          Tier
	Months        int
	Days          int // used when Months is 0 (referral bonus, admin)
	Source        string
	PaymentID     *int64
	PriceCrystals int
	ActorID       *int64
}

// Applied is the outcome of ApplySubscription.
type Applied struct {
	Status           Status `json:"status"`
	ConvertedSeconds int64  `json:"converted_seconds"` // Premium time turned into VIP
	BonusCrystals    int64  `json:"bonus_crystals"`    // first VIP monthly bonus, if granted now
}

// ApplySubscription adds subscription time. Call inside a transaction.
//
//   - Same tier again extends its end.
//   - VIP while holding Premium time: that time is converted by value
//     (seconds x premium/vip 1-month price) and added to VIP.
//   - Premium while VIP: the Premium time is queued after VIP ends.
//   - A VIP period that starts now grants the first monthly crystal bonus.
func ApplySubscription(ctx context.Context, q store.Querier, cfg Config, userID int64, g SubGrant, now time.Time) (Applied, error) {
	days := g.Days
	if g.Months > 0 {
		days = g.Months * cfg.MonthDays
	}
	if days <= 0 || !g.Tier.Unlimited() {
		return Applied{}, errors.New("economy: invalid subscription grant")
	}
	if err := q.EnsureUserTier(ctx, userID); err != nil {
		return Applied{}, err
	}
	t, err := q.GetUserTierForUpdate(ctx, userID)
	if err != nil {
		return Applied{}, err
	}
	length := time.Duration(days) * 24 * time.Hour
	later := func(a *time.Time, b time.Time) time.Time {
		if a != nil && a.After(b) {
			return *a
		}
		return b
	}
	vipEnd := later(t.VipUntil, now)
	var out Applied
	var starts, ends time.Time
	switch g.Tier {
	case TierPremium:
		starts = later(t.PremiumUntil, vipEnd)
		ends = starts.Add(length)
		t.PremiumUntil = &ends
	case TierVIP:
		if t.PremiumUntil != nil && t.PremiumUntil.After(vipEnd) {
			prem, _ := cfg.SubPricesSom.Price(TierPremium, 1)
			vip, _ := cfg.SubPricesSom.Price(TierVIP, 1)
			left := t.PremiumUntil.Sub(vipEnd)
			out.ConvertedSeconds = int64(left.Seconds() * float64(prem) / float64(vip))
			t.PremiumUntil = &now
		}
		wasVIP := t.VipUntil != nil && t.VipUntil.After(now)
		starts = vipEnd
		ends = starts.Add(length + time.Duration(out.ConvertedSeconds)*time.Second)
		t.VipUntil = &ends
		if !wasVIP {
			next := now.Add(time.Duration(cfg.MonthDays) * 24 * time.Hour)
			t.VipBonusNextAt = &next
			bal, err := grantVIPBonus(ctx, q, cfg, userID, now)
			if err != nil {
				return Applied{}, err
			}
			out.BonusCrystals = bal
		}
	}
	if err := q.SetUserTier(ctx, store.SetUserTierParams{
		UserID: userID, PremiumUntil: t.PremiumUntil, VipUntil: t.VipUntil, VipBonusNextAt: t.VipBonusNextAt,
	}); err != nil {
		return Applied{}, err
	}
	if _, err := q.InsertSubscription(ctx, store.InsertSubscriptionParams{
		UserID: userID, Tier: string(g.Tier), Days: int32(days), StartsAt: starts, EndsAt: ends,
		ConvertedSeconds: out.ConvertedSeconds, Source: g.Source, PaymentID: g.PaymentID,
		PriceCrystals: int32(g.PriceCrystals), ActorID: g.ActorID,
	}); err != nil {
		return Applied{}, err
	}
	out.Status = statusOf(t, now)
	return out, nil
}

// grantVIPBonus credits one monthly VIP bonus dated at; the idem key makes a
// repeat for the same date a no-op. Returns the crystals granted.
func grantVIPBonus(ctx context.Context, q store.Querier, cfg Config, userID int64, at time.Time) (int64, error) {
	_, err := Change(ctx, q, userID, Crystals, int64(cfg.VIPMonthlyCrystals), Entry{
		Reason: "vip_monthly", RefType: "user_tier", RefID: strconv.FormatInt(userID, 10),
		IdemKey: "vip_monthly:" + strconv.FormatInt(userID, 10) + ":" + strconv.FormatInt(at.Unix(), 10),
	})
	if errors.Is(err, ErrAlreadyApplied) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return int64(cfg.VIPMonthlyCrystals), nil
}

// GrantDueVIPBonus pays one due monthly VIP bonus to a user and schedules the
// next. Call inside a transaction; returns false when nothing was due.
func GrantDueVIPBonus(ctx context.Context, q store.Querier, cfg Config, userID int64, now time.Time) (bool, error) {
	t, err := q.GetUserTierForUpdate(ctx, userID)
	if err != nil {
		return false, err
	}
	due := t.VipBonusNextAt
	if due == nil || due.After(now) || t.VipUntil == nil || !t.VipUntil.After(*due) {
		return false, nil
	}
	if _, err := grantVIPBonus(ctx, q, cfg, userID, *due); err != nil {
		return false, err
	}
	next := due.Add(time.Duration(cfg.MonthDays) * 24 * time.Hour)
	return true, q.SetUserTier(ctx, store.SetUserTierParams{
		UserID: userID, PremiumUntil: t.PremiumUntil, VipUntil: t.VipUntil, VipBonusNextAt: &next,
	})
}
