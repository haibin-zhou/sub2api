package service

import "time"

// distributorTZ 分销结算统一按北京时间（无夏令时，固定 +8，不依赖系统 tzdata）。
var distributorTZ = time.FixedZone("Asia/Shanghai", 8*3600)

const distributorDateLayout = "2006-01-02"

func DistributorIsWorkday(d time.Time, holidays, extraWorkdays map[string]bool) bool {
	local := d.In(distributorTZ)
	key := local.Format(distributorDateLayout)
	if extraWorkdays[key] {
		return true
	}
	if holidays[key] {
		return false
	}
	wd := local.Weekday()
	return wd != time.Saturday && wd != time.Sunday
}

func DistributorLastWorkdayOfMonth(year int, month time.Month, holidays, extraWorkdays map[string]bool) time.Time {
	d := time.Date(year, month+1, 1, 0, 0, 0, 0, distributorTZ).AddDate(0, 0, -1)
	for d.Month() == month {
		if DistributorIsWorkday(d, holidays, extraWorkdays) {
			return d
		}
		d = d.AddDate(0, 0, -1)
	}
	return time.Date(year, month, 1, 0, 0, 0, 0, distributorTZ) // 理论不可达：整月无工作日
}

// DistributorPeriod 期别 = 结算日所在月份，如 "2026-12"。
func DistributorPeriod(settleDay time.Time) string {
	return settleDay.In(distributorTZ).Format("2006-01")
}
