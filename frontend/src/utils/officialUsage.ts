import type { OfficialSubscriptionUsage, OfficialUsageWindow } from '@/types'

// 官方订阅用量窗口的展示辅助（「我的订阅」页与分组账号折叠组件共用，逻辑同 /quota）。
export const OFFICIAL_WINDOWS = [
  { key: 'five_hour', labelKey: 'userSubscriptions.officialUsage.fiveHour' },
  { key: 'seven_day', labelKey: 'userSubscriptions.officialUsage.sevenDay' },
  { key: 'seven_day_sonnet', labelKey: 'userSubscriptions.officialUsage.sevenDaySonnet' },
  { key: 'seven_day_fable', labelKey: 'userSubscriptions.officialUsage.sevenDayFable' }
] as const

export function officialUsageWindows(usage: OfficialSubscriptionUsage | null | undefined) {
  if (!usage) return []
  const out: Array<{ key: string; labelKey: string; window: OfficialUsageWindow }> = []
  for (const w of OFFICIAL_WINDOWS) {
    const window = usage[w.key]
    if (window) out.push({ key: w.key, labelKey: w.labelKey, window })
  }
  return out
}

export function clampPercent(utilization: number | null | undefined): number {
  const v = Number(utilization)
  if (!Number.isFinite(v)) return 0
  return Math.min(Math.max(v, 0), 100)
}

/** Real rounded utilization like /quota (may exceed 100); only the bar width is clamped. */
export function officialPercent(utilization: number | null | undefined): number {
  const v = Number(utilization)
  return Number.isFinite(v) ? Math.round(v) : 0
}

const pad2 = (n: number) => String(n).padStart(2, '0')

/** Mirrors the /quota command: "HH:mm" when the reset is today (local), otherwise "MM-DD HH:mm". */
export function formatResetsAt(value: string | null | undefined): string {
  if (!value) return ''
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return ''
  const now = new Date()
  const sameDay =
    d.getFullYear() === now.getFullYear() && d.getMonth() === now.getMonth() && d.getDate() === now.getDate()
  const clock = `${pad2(d.getHours())}:${pad2(d.getMinutes())}`
  return sameDay ? clock : `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${clock}`
}

/** Bar color by utilization: ≥90 red, ≥70 orange, else green (same thresholds as subscription limits). */
export function usageBarClass(utilization: number | null | undefined): string {
  const p = clampPercent(utilization)
  if (p >= 90) return 'bg-red-500'
  if (p >= 70) return 'bg-orange-500'
  return 'bg-green-500'
}
