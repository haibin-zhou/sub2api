package service

import (
	"fmt"
	"log/slog"
	"math"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

// 续订返佣：规则类型、校验、有效规则、生效时间与金额计算。

const (
	RenewalModeNone    = "none"
	RenewalModeFixed   = "fixed"
	RenewalModePercent = "percent"
)

var (
	ErrDistributorRenewalInvalid = infraerrors.BadRequest("DISTRIBUTOR_RENEWAL_INVALID",
		"renewal rule is invalid: fixed needs low_usd and high_usd (0-1000), percent needs percent (0-100), at most 2 decimals")
	ErrDistributorChildRenewalExceeded = infraerrors.BadRequest("DISTRIBUTOR_CHILD_RENEWAL_EXCEEDED",
		"renewal rate exceeds the level-1 rate, or level-1 has no renewal commission")
)

// RenewalRule 续订返佣规则；不属于当前方式的字段为 null。
type RenewalRule struct {
	Mode    string   `json:"mode"`
	LowUSD  *float64 `json:"low_usd"`
	HighUSD *float64 `json:"high_usd"`
	Percent *float64 `json:"percent"`
}

func (r RenewalRule) equal(o RenewalRule) bool {
	same := func(a, b *float64) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }
	return r.Mode == o.Mode && same(r.LowUSD, o.LowUSD) && same(r.HighUSD, o.HighUSD) && same(r.Percent, o.Percent)
}

// normalizeRenewal 校验并清掉不属于当前方式的字段。
func normalizeRenewal(r RenewalRule) (RenewalRule, error) {
	valid := func(a *float64, limit float64) bool {
		return a != nil && !math.IsNaN(*a) && *a >= 0 && *a <= limit && math.Abs(*a*100-math.Round(*a*100)) < 1e-7
	}
	switch r.Mode {
	case RenewalModeNone:
		return RenewalRule{Mode: r.Mode}, nil
	case RenewalModeFixed:
		if valid(r.LowUSD, 1000) && valid(r.HighUSD, 1000) {
			return RenewalRule{Mode: r.Mode, LowUSD: r.LowUSD, HighUSD: r.HighUSD}, nil
		}
	case RenewalModePercent:
		if valid(r.Percent, 100) {
			return RenewalRule{Mode: r.Mode, Percent: r.Percent}, nil
		}
	}
	return RenewalRule{}, ErrDistributorRenewalInvalid
}

func normalizeRenewalPtr(r *RenewalRule) (*RenewalRule, error) {
	if r == nil {
		return nil, nil
	}
	n, err := normalizeRenewal(*r)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// distributorRenewal 分销商自身的续订设置；未设置返回 nil。
func distributorRenewal(d *dbent.Distributor) *RenewalRule {
	if d.RenewalMode == nil {
		return nil
	}
	return &RenewalRule{Mode: *d.RenewalMode, LowUSD: d.RenewalLowUsd, HighUSD: d.RenewalHighUsd, Percent: d.RenewalPercent}
}

// childRenewal 二级的续订规则：未设置即不返。
func childRenewal(d *dbent.Distributor) RenewalRule {
	if r := distributorRenewal(d); r != nil {
		return *r
	}
	return RenewalRule{Mode: RenewalModeNone}
}

// effectiveRenewal 返回生效规则与生效时间（零值表示不限制）。一级未单独设置时用全局默认。
func effectiveRenewal(st DistributorSettings, d *dbent.Distributor) (RenewalRule, time.Time) {
	var since time.Time
	if d.RenewalSince != nil {
		since = *d.RenewalSince
	}
	if d.ParentID != nil {
		return childRenewal(d), since
	}
	if r := distributorRenewal(d); r != nil {
		return *r, since
	}
	if st.RenewalSince.After(since) {
		since = st.RenewalSince
	}
	if st.Renewal.Mode == "" {
		return RenewalRule{Mode: RenewalModeNone}, since
	}
	return st.Renewal, since
}

// displayRenewal 页面展示的生效规则：二级在一级不返时为不返，同一方式时按一级封顶；方式不同时记佣时封顶。
func displayRenewal(st DistributorSettings, d, parent *dbent.Distributor) RenewalRule {
	r, _ := effectiveRenewal(st, d)
	if parent == nil || r.Mode == RenewalModeNone {
		return r
	}
	p, _ := effectiveRenewal(st, parent)
	if p.Mode == RenewalModeNone {
		return p
	}
	if p.Mode == r.Mode {
		least := func(a, b *float64) *float64 {
			if a == nil || b == nil {
				return a
			}
			v := math.Min(*a, *b)
			return &v
		}
		r.LowUSD, r.HighUSD, r.Percent = least(r.LowUSD, p.LowUSD), least(r.HighUSD, p.HighUSD), least(r.Percent, p.Percent)
	}
	return r
}

// validateChildRenewal 一级不返时二级只能不返；同一方式时不得超过一级当前标准。
func validateChildRenewal(st DistributorSettings, parent *dbent.Distributor, child RenewalRule) error {
	if child.Mode == RenewalModeNone {
		return nil
	}
	p, _ := effectiveRenewal(st, parent)
	if p.Mode == RenewalModeNone {
		return ErrDistributorChildRenewalExceeded
	}
	if p.Mode != child.Mode {
		return nil
	}
	over := func(a, b *float64) bool { return a != nil && b != nil && *a > *b }
	if over(child.LowUSD, p.LowUSD) || over(child.HighUSD, p.HighUSD) || over(child.Percent, p.Percent) {
		return ErrDistributorChildRenewalExceeded
	}
	return nil
}

// nextRenewalSince 计算保存后的 renewal_since。old/next 为自身设置（nil = 一级跟随默认 / 二级不返）。
func nextRenewalSince(st DistributorSettings, isChild bool, old *RenewalRule, oldSince *time.Time, next *RenewalRule, now time.Time) *time.Time {
	globalOn := !isChild && st.Renewal.Mode != "" && st.Renewal.Mode != RenewalModeNone
	oldOn := globalOn
	if old != nil {
		oldOn = old.Mode != RenewalModeNone
	}
	switch {
	case next == nil && isChild:
		return nil
	case next == nil: // 一级跟随默认
		if old == nil {
			return oldSince
		}
		if old.Mode == RenewalModeNone && globalOn {
			return &now
		}
		return nil
	case next.Mode == RenewalModeNone:
		return nil
	case !oldOn:
		return &now
	case old == nil && !isChild: // 由跟随默认改为单独设置且之前已在返：沿用当前生效时间
		if !st.RenewalSince.IsZero() && (oldSince == nil || st.RenewalSince.After(*oldSince)) {
			g := st.RenewalSince
			return &g
		}
		return oldSince
	default:
		return oldSince
	}
}

// setRenewalFields 把续订规则与生效时间写入 mutation；nil 清空对应列。
func setRenewalFields(m *dbent.DistributorMutation, r *RenewalRule, since *time.Time) {
	var low, high, percent *float64
	if r != nil {
		m.SetRenewalMode(r.Mode)
		low, high, percent = r.LowUSD, r.HighUSD, r.Percent
	} else {
		m.ClearRenewalMode()
	}
	set := func(v *float64, set func(float64), clear func()) {
		if v != nil {
			set(*v)
		} else {
			clear()
		}
	}
	set(low, m.SetRenewalLowUsd, m.ClearRenewalLowUsd)
	set(high, m.SetRenewalHighUsd, m.ClearRenewalHighUsd)
	set(percent, m.SetRenewalPercent, m.ClearRenewalPercent)
	if since != nil {
		m.SetRenewalSince(*since)
	} else {
		m.ClearRenewalSince()
	}
}

// renewalAmount 按单个分销商的生效规则计算续订订单的金额；不返、生效前完成、固定方式无档位时为 0。
func renewalAmount(st DistributorSettings, o *dbent.PaymentOrder, tier string, tierOK bool, d *dbent.Distributor) (float64, error) {
	rule, since := effectiveRenewal(st, d)
	if rule.Mode == RenewalModeNone || (!since.IsZero() && o.CompletedAt.Before(since)) {
		return 0, nil
	}
	switch rule.Mode {
	case RenewalModeFixed:
		if !tierOK {
			slog.Warn("distributor: plan has no commission tier", "order_id", o.ID, "distributor_id", d.ID)
			return 0, nil
		}
		amount := rule.LowUSD
		if tier == DistributorTierHigh {
			amount = rule.HighUSD
		}
		if amount == nil {
			return 0, fmt.Errorf("distributor %d: fixed renewal rule without amount", d.ID)
		}
		return roundAmount(*amount), nil
	case RenewalModePercent:
		currency := PaymentOrderCurrency(o)
		rate, ok := couponUSDRate(currency, ReferralSettings{HKDPerUSD: st.HKDPerUSD}, st.USDToCNYRate)
		if !ok {
			return 0, fmt.Errorf("no USD rate for payment currency %q", currency)
		}
		if rule.Percent == nil {
			return 0, fmt.Errorf("distributor %d: percent renewal rule without percent", d.ID)
		}
		// 先乘后除，只在结果上四舍五入到分。
		return decimal.NewFromFloat(o.PayAmount).Mul(decimal.NewFromFloat(*rule.Percent)).
			DivRound(decimal.NewFromFloat(rate).Mul(decimal.NewFromInt(100)), 10).Round(2).InexactFloat64(), nil
	default:
		return 0, fmt.Errorf("distributor %d: unknown renewal mode %q", d.ID, rule.Mode)
	}
}

// renewalAmounts 返回总额 R 与二级应得 r（无二级时 r=0）。R 按一级规则，二级按自身规则。
func renewalAmounts(st DistributorSettings, o *dbent.PaymentOrder, tier string, tierOK bool, d, parent *dbent.Distributor) (total, child float64, err error) {
	top := d
	if parent != nil {
		top = parent
	}
	if total, err = renewalAmount(st, o, tier, tierOK, top); err != nil || total == 0 || parent == nil {
		return total, 0, err
	}
	child, err = renewalAmount(st, o, tier, tierOK, d)
	return total, child, err
}
