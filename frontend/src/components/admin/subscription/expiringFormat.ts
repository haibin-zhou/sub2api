// 到期提醒页共用的时间格式化

type Translate = (key: string, params: Record<string, unknown>) => string

export function formatDateTime(value: string): string {
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return value
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function formatDuration(t: Translate, seconds: number): string {
  const s = Math.max(0, Math.floor(seconds))
  const days = Math.floor(s / 86400)
  const hours = Math.floor((s % 86400) / 3600)
  if (days > 0) return t('admin.expiring.remaining.daysHours', { days, hours })
  if (hours > 0) return t('admin.expiring.remaining.hours', { hours })
  return t('admin.expiring.remaining.minutes', { minutes: Math.floor(s / 60) })
}
