import type { PublicPlan } from '@/api/payment'
import { currencySymbol, usdReferenceText } from '@/components/payment/currency'

// ---- 价格区：优先读取后台「订阅套餐」中在售的套餐（按命名约定归并为 Goreach 价格卡），
// 读取失败或为空时回退到下面的内置套餐。内置套餐 id 均 ≤ 0，点击时不会作为真实套餐 id 传给购买页。
const fallbackPlan = (id: number, name: string, price: number, sortOrder: number): PublicPlan => ({
  id, name, price, currency: 'HKD', description: '', features: '', sort_order: sortOrder,
  validity_days: 30, validity_unit: 'days',
})

export const FALLBACK_PLANS: PublicPlan[] = [
  fallbackPlan(0, 'Standard', 350, 1),
  fallbackPlan(-1, 'Standard x 2', 700, 2),
  fallbackPlan(-2, 'Standard x 3', 1050, 3),
  fallbackPlan(-3, 'Premium', 1400, 4),
  fallbackPlan(-8, 'Premium x 2', 2800, 9),
  fallbackPlan(-9, 'Premium x 3', 4200, 10),
  fallbackPlan(-4, 'Standard 质保', 499, 5),
  fallbackPlan(-5, 'Standard x 2 质保', 998, 6),
  fallbackPlan(-6, 'Standard x 3 质保', 1497, 7),
  fallbackPlan(-7, 'Premium 质保', 1799, 8),
  fallbackPlan(-10, 'Premium x 2 质保', 3598, 11),
  fallbackPlan(-11, 'Premium x 3 质保', 5397, 12),
]

/** 不符合命名约定的在售套餐：在首页以简单卡片兜底显示 */
export interface DisplayPlan {
  key: string
  id: number
  name: string
  description: string
  symbol: string
  priceText: string
  originalText: string
  usdText: string // 港币套餐的美元参考价，非港币为空
  period: string
  features: string[]
}

function formatAmount(n: number): string {
  return Number.isInteger(n) ? String(n) : n.toFixed(2)
}

function formatPeriod(days: number, unit: string): string {
  const u = (unit || 'days').toLowerCase()
  if (u.startsWith('month')) return days === 1 ? '月' : `${days} 个月`
  if (u.startsWith('year')) return days === 1 ? '年' : `${days} 年`
  if (u.startsWith('week')) return days === 1 ? '周' : `${days} 周`
  if (days === 30 || days === 31) return '月'
  if (days === 365) return '年'
  if (days === 7) return '周'
  return `${days} 天`
}

function splitFeatures(raw: string): string[] {
  return (raw || '')
    .split(/\r?\n/)
    .map((line) => line.replace(/^[-•·*\s]+/, '').trim())
    .filter(Boolean)
}

export function toDisplayPlans(plans: PublicPlan[]): DisplayPlan[] {
  const sorted = [...plans].sort((a, b) => a.sort_order - b.sort_order || a.price - b.price)
  return sorted.map((p) => {
    const code = (p.currency || 'USD').toUpperCase()
    return {
      key: `plan-${p.id}`,
      id: p.id,
      name: p.name,
      description: p.description || '',
      symbol: currencySymbol(code),
      priceText: formatAmount(p.price),
      originalText: p.original_price && p.original_price > p.price ? formatAmount(p.original_price) : '',
      usdText: usdReferenceText(p.price, code),
      period: formatPeriod(p.validity_days, p.validity_unit),
      features: splitFeatures(p.features),
    }
  })
}

