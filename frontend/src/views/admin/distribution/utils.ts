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

/** 解析可选金额输入：空串 = null（恢复默认）；非法返回 undefined。 */
export function parseOptionalAmount(raw: string | number | null | undefined): number | null | undefined {
  if (raw === null || raw === undefined || String(raw).trim() === '') return null
  const n = Number(raw)
  if (!Number.isFinite(n) || n < 0 || n > 1000) return undefined
  return n
}

/** 后端分销错误码（与 backend/internal/service/distributor_*.go 对齐），有对应 i18n 文案。 */
export const DISTRIBUTOR_ERROR_CODES = [
  'DISTRIBUTOR_STATEMENT_EMPTY',
  'DISTRIBUTOR_STATEMENT_NOT_UNPAID',
  'DISTRIBUTOR_STATEMENT_NEGATIVE',
  'DISTRIBUTOR_STATEMENT_NOT_FOUND',
  'DISTRIBUTOR_USER_DELETED',
  'DISTRIBUTOR_COMMISSION_NOT_VOIDABLE',
  'DISTRIBUTOR_COMMISSION_NOT_PENDING',
  'DISTRIBUTOR_COMMISSION_NOT_FOUND',
  'DISTRIBUTOR_ADJUSTMENT_INVALID',
  'DISTRIBUTOR_SETTLE_DATE_INVALID',
  'DISTRIBUTOR_EXISTS',
  'DISTRIBUTOR_CHILD_FORBIDDEN',
  'DISTRIBUTOR_CHILD_NOT_INVITEE',
  'DISTRIBUTOR_CHILD_AMOUNT_INVALID',
  'DISTRIBUTOR_CHILD_NOT_FOUND',
  'DISTRIBUTOR_LOCKED_BY_ADMIN',
  'DISTRIBUTOR_SUSPENDED',
  'DISTRIBUTOR_RENEWAL_INVALID',
  'DISTRIBUTOR_CHILD_RENEWAL_EXCEEDED',
] as const

/** 按错误码映射为 i18n 文案；未知错误码回退到后端 message，再回退到 fallback。 */
export function distributorErrorText(
  t: (key: string) => string,
  code: string | null | undefined,
  message: string | null | undefined,
  fallback: string
): string {
  if (code && (DISTRIBUTOR_ERROR_CODES as readonly string[]).includes(code)) {
    return t(`admin.distribution.errors.${code}`)
  }
  return message || code || fallback
}
