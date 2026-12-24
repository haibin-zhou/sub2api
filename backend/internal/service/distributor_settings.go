package service

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
)

const (
	SettingKeyDistributorEnabled        = "distributor_enabled"
	SettingKeyDistributorDefaultLowUSD  = "distributor_default_low_usd"
	SettingKeyDistributorDefaultHighUSD = "distributor_default_high_usd"
	SettingKeyDistributorEligibleDays   = "distributor_eligible_days"
	SettingKeyDistributorPlanTiers      = "distributor_plan_tiers"
	SettingKeyDistributorHolidays       = "distributor_holidays"
	SettingKeyDistributorExtraWorkdays  = "distributor_extra_workdays"
	// SettingKeyDistributorEnabledSince 总开关最近一次由关到开的时间（RFC3339），仅服务端维护。
	SettingKeyDistributorEnabledSince = "distributor_enabled_since"

	// 续订返佣全局默认；since 为由「不返」变「返」的时间，仅服务端维护。
	SettingKeyDistributorRenewalMode    = "distributor_renewal_mode"
	SettingKeyDistributorRenewalLowUSD  = "distributor_renewal_low_usd"
	SettingKeyDistributorRenewalHighUSD = "distributor_renewal_high_usd"
	SettingKeyDistributorRenewalPercent = "distributor_renewal_percent"
	SettingKeyDistributorRenewalSince   = "distributor_renewal_since"

	DistributorTierLow  = "low"
	DistributorTierHigh = "high"
)

var distributorSettingKeys = []string{
	SettingKeyDistributorEnabled, SettingKeyDistributorDefaultLowUSD, SettingKeyDistributorDefaultHighUSD,
	SettingKeyDistributorEligibleDays, SettingKeyDistributorPlanTiers, SettingKeyDistributorHolidays,
	SettingKeyDistributorExtraWorkdays, SettingKeyDistributorEnabledSince,
	SettingKeyDistributorRenewalMode, SettingKeyDistributorRenewalLowUSD, SettingKeyDistributorRenewalHighUSD,
	SettingKeyDistributorRenewalPercent, SettingKeyDistributorRenewalSince,
	// 续订按比例时的换算汇率，只读。
	SettingKeyReferralHKDPerUSD, SettingSubscriptionUSDToCNYRate,
}

type DistributorSettings struct {
	Enabled        bool             `json:"enabled"`
	DefaultLowUSD  float64          `json:"default_low_usd"`
	DefaultHighUSD float64          `json:"default_high_usd"`
	EligibleDays   int              `json:"eligible_days"`
	PlanTiers      map[int64]string `json:"plan_tiers"`
	Holidays       map[string]bool  `json:"-"`
	ExtraWorkdays  map[string]bool  `json:"-"`
	// EnabledSince 总开关最近一次开启时间；零值表示未记录（不限制）。只读，SaveSettings 不按此字段写入。
	EnabledSince time.Time `json:"-"`
	// Renewal 续订返佣全局默认规则。
	Renewal RenewalRule `json:"renewal"`
	// 以下只读，SaveSettings 不按其写入。
	RenewalSince time.Time `json:"-"`
	HKDPerUSD    float64   `json:"-"`
	USDToCNYRate float64   `json:"-"`
}

func parseDistributorSettings(v map[string]string) DistributorSettings {
	st := DistributorSettings{DefaultLowUSD: 5, DefaultHighUSD: 10, EligibleDays: 30,
		PlanTiers: map[int64]string{}, Holidays: map[string]bool{}, ExtraWorkdays: map[string]bool{}}
	st.Enabled = v[SettingKeyDistributorEnabled] == "true"
	if t, err := time.Parse(time.RFC3339, v[SettingKeyDistributorEnabledSince]); err == nil {
		st.EnabledSince = t
	}
	if f, err := strconv.ParseFloat(v[SettingKeyDistributorDefaultLowUSD], 64); err == nil {
		st.DefaultLowUSD = f
	}
	if f, err := strconv.ParseFloat(v[SettingKeyDistributorDefaultHighUSD], 64); err == nil {
		st.DefaultHighUSD = f
	}
	if n, err := strconv.Atoi(v[SettingKeyDistributorEligibleDays]); err == nil {
		st.EligibleDays = n
	}
	var tiers map[string]string
	if json.Unmarshal([]byte(v[SettingKeyDistributorPlanTiers]), &tiers) == nil {
		for k, t := range tiers {
			if id, err := strconv.ParseInt(k, 10, 64); err == nil {
				st.PlanTiers[id] = t
			}
		}
	}
	for key, dst := range map[string]map[string]bool{SettingKeyDistributorHolidays: st.Holidays, SettingKeyDistributorExtraWorkdays: st.ExtraWorkdays} {
		var days []string
		if json.Unmarshal([]byte(v[key]), &days) == nil {
			for _, d := range days {
				dst[d] = true
			}
		}
	}
	st.Renewal = parseGlobalRenewal(v)
	if t, err := time.Parse(time.RFC3339, v[SettingKeyDistributorRenewalSince]); err == nil {
		st.RenewalSince = t
	}
	st.HKDPerUSD = parseReferralSettings(v).HKDPerUSD
	st.USDToCNYRate = normalizeSubscriptionUSDToCNYRate(pcParseFloat(v[SettingSubscriptionUSDToCNYRate], 0))
	return st
}

// parseGlobalRenewal 缺省或无法解析时视为不返。
func parseGlobalRenewal(v map[string]string) RenewalRule {
	num := func(key string) *float64 {
		if f, err := strconv.ParseFloat(v[key], 64); err == nil {
			return &f
		}
		return nil
	}
	r, err := normalizeRenewal(RenewalRule{Mode: v[SettingKeyDistributorRenewalMode], LowUSD: num(SettingKeyDistributorRenewalLowUSD),
		HighUSD: num(SettingKeyDistributorRenewalHighUSD), Percent: num(SettingKeyDistributorRenewalPercent)})
	if err != nil {
		return RenewalRule{Mode: RenewalModeNone}
	}
	return r
}

func validateDistributorSettings(st DistributorSettings) error {
	if st.DefaultLowUSD < 0 || st.DefaultHighUSD < 0 || st.DefaultLowUSD > 1000 || st.DefaultHighUSD > 1000 {
		return fmt.Errorf("default amounts must be within 0-1000")
	}
	if st.EligibleDays < 1 || st.EligibleDays > 365 {
		return fmt.Errorf("eligible_days must be within 1-365")
	}
	for id, t := range st.PlanTiers {
		if t != DistributorTierLow && t != DistributorTierHigh {
			return fmt.Errorf("plan %d tier must be low or high", id)
		}
	}
	for _, set := range []map[string]bool{st.Holidays, st.ExtraWorkdays} {
		for d := range set {
			if _, err := time.Parse(distributorDateLayout, d); err != nil {
				return fmt.Errorf("invalid date %q (want YYYY-MM-DD)", d)
			}
		}
	}
	return nil
}

func encodeDistributorSettings(st DistributorSettings) map[string]string {
	tiers := map[string]string{}
	for id, t := range st.PlanTiers {
		tiers[strconv.FormatInt(id, 10)] = t
	}
	tj, _ := json.Marshal(tiers)
	list := func(m map[string]bool) string {
		out := make([]string, 0, len(m))
		for d := range m {
			out = append(out, d)
		}
		sort.Strings(out)
		b, _ := json.Marshal(out)
		return string(b)
	}
	amount := func(a *float64) string {
		if a == nil {
			return ""
		}
		return strconv.FormatFloat(*a, 'f', 2, 64)
	}
	return map[string]string{
		SettingKeyDistributorRenewalMode:    st.Renewal.Mode,
		SettingKeyDistributorRenewalLowUSD:  amount(st.Renewal.LowUSD),
		SettingKeyDistributorRenewalHighUSD: amount(st.Renewal.HighUSD),
		SettingKeyDistributorRenewalPercent: amount(st.Renewal.Percent),
		SettingKeyDistributorEnabled:        strconv.FormatBool(st.Enabled),
		SettingKeyDistributorDefaultLowUSD:  strconv.FormatFloat(st.DefaultLowUSD, 'f', 2, 64),
		SettingKeyDistributorDefaultHighUSD: strconv.FormatFloat(st.DefaultHighUSD, 'f', 2, 64),
		SettingKeyDistributorEligibleDays:   strconv.Itoa(st.EligibleDays),
		SettingKeyDistributorPlanTiers:      string(tj),
		SettingKeyDistributorHolidays:       list(st.Holidays),
		SettingKeyDistributorExtraWorkdays:  list(st.ExtraWorkdays),
	}
}

func (st DistributorSettings) TierForPlan(planID int64) (string, bool) {
	t, ok := st.PlanTiers[planID]
	return t, ok
}

func (st DistributorSettings) AmountFor(tier string, d *dbent.Distributor) float64 {
	if tier == DistributorTierHigh {
		if d != nil && d.HighAmountUsd != nil {
			return *d.HighAmountUsd
		}
		return st.DefaultHighUSD
	}
	if d != nil && d.LowAmountUsd != nil {
		return *d.LowAmountUsd
	}
	return st.DefaultLowUSD
}
