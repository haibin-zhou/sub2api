export const DEFAULT_PAYMENT_CURRENCY = 'CNY'

const PAYMENT_CURRENCY_SYMBOLS: Record<string, string> = {
  USD: '$',
  CNY: '¥',
  RMB: '¥',
  EUR: '€',
  GBP: '£',
  JPY: '¥',
  HKD: 'HK$',
  TWD: 'NT$',
  KRW: '₩',
  AUD: 'A$',
  CAD: 'C$',
  SGD: 'S$',
  NZD: 'NZ$',
  MOP: 'MOP$',
  MYR: 'RM',
  THB: '฿',
  PHP: '₱',
  INR: '₹',
}

export function normalizePaymentCurrency(currency?: string | null): string {
  const normalized = String(currency || '').trim().toUpperCase()
  return /^[A-Z]{3}$/.test(normalized) ? normalized : DEFAULT_PAYMENT_CURRENCY
}

export function currencySymbol(currency?: string | null): string {
  const normalized = normalizePaymentCurrency(currency)
  return PAYMENT_CURRENCY_SYMBOLS[normalized] || normalized
}

function paymentCurrencyFractionDigits(currency: string): number {
  try {
    return new Intl.NumberFormat(undefined, {
      style: 'currency',
      currency,
    }).resolvedOptions().maximumFractionDigits ?? 2
  } catch {
    return 2
  }
}

export function formatPaymentAmount(amount: number, currency?: string | null, locale?: string): string {
  const normalized = normalizePaymentCurrency(currency)
  const fractionDigits = paymentCurrencyFractionDigits(normalized)
  try {
    const parts = new Intl.NumberFormat(locale || undefined, {
      style: 'currency',
      currency: normalized,
      currencyDisplay: 'narrowSymbol',
      minimumFractionDigits: fractionDigits,
      maximumFractionDigits: fractionDigits,
    }).formatToParts(Number.isFinite(amount) ? amount : 0)
    // narrowSymbol 会把 HKD/TWD/AUD 等也显示成 $，与 USD 无法区分；已登记的币种改用 currencySymbol 的符号（如 HK$）
    const symbol = PAYMENT_CURRENCY_SYMBOLS[normalized]
    return parts.map((p) => (p.type === 'currency' && symbol ? symbol : p.value)).join('')
  } catch {
    return `${normalized} ${(Number.isFinite(amount) ? amount : 0).toFixed(fractionDigits)}`
  }
}

// Goreach：港币套餐旁附美元参考价，给用户一个费用体感（350 HKD ≈ 45 USD，取整，仅展示不参与结算）
const HKD_TO_USD_REFERENCE_RATE = 45 / 350

export function usdReferenceText(amount: number, currency?: string | null): string {
  if (String(currency || '').trim().toUpperCase() !== 'HKD') return ''
  if (!Number.isFinite(amount) || amount <= 0) return ''
  return `US$${Math.round(amount * HKD_TO_USD_REFERENCE_RATE)}`
}
