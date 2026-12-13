import { formatPaymentAmount } from '@/components/payment/currency'

export function usd(amount: number | null | undefined): string {
  return formatPaymentAmount(Number(amount ?? 0), 'USD')
}

export function formatDateTime(value: string | null | undefined): string {
  if (!value) return '-'
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return value
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function formatDate(value: string | null | undefined): string {
  return formatDateTime(value).slice(0, 10)
}

export function todayString(): string {
  const d = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

/** 解析可选金额输入：空串 = null（恢复默认）；非法返回 undefined。 */
export function parseOptionalAmount(raw: string | number | null | undefined): number | null | undefined {
  if (raw === null || raw === undefined || String(raw).trim() === '') return null
  const n = Number(raw)
  if (!Number.isFinite(n) || n < 0 || n > 1000) return undefined
  return n
}
