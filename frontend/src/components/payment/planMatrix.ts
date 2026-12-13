// Goreach 套餐矩阵：把后台按「档位 × 席位数 × 版本」命名的套餐归并为每档一张价格卡。
// 名称约定（大小写不敏感，x/× 与空格可变）：Standard、Standard x 2、Premium、Standard 质保、Standard x 2 质保……
// 不符合约定的在售套餐、以及同一格位落选的重复套餐，原样放进 unmatched，由旧卡片兜底显示。
import { GOREACH_TIER_USAGE } from '@/components/home/goreachContent'

export type PlanTier = 'Standard' | 'Premium'

export interface ParsedPlanName {
  tier: PlanTier
  seats: number
  warranty: boolean
}

const PLAN_NAME_RE = /^(standard|premium)(?:\s*[x×]\s*(\d+))?(\s*质保)?$/i

export function parsePlanName(name: string): ParsedPlanName | null {
  const match = PLAN_NAME_RE.exec(String(name || '').trim())
  if (!match) return null
  const seats = match[2] === undefined ? 1 : Number(match[2])
  if (!Number.isInteger(seats) || seats < 1) return null
  const tier: PlanTier = match[1].toLowerCase() === 'premium' ? 'Premium' : 'Standard'
  return { tier, seats, warranty: !!match[3] }
}

export interface PlanLike {
  id: number
  name: string
  price: number
  original_price?: number | null
  currency?: string | null
  description?: string | null
  features?: string[] | string | null
  sort_order?: number
}

export interface TierCardModel<P extends PlanLike = PlanLike> {
  tier: PlanTier
  /** 约 1.25× / 6.25× Pro 用量 */
  usageNote: string
  /** 升序、去重，只含实际存在套餐的席位数 */
  seatOptions: number[]
  /** 席位数 → 普通版套餐 */
  normal: Record<number, P>
  /** 席位数 → 质保版套餐 */
  warranty: Record<number, P>
}

export interface PlanMatrix<P extends PlanLike = PlanLike> {
  cards: TierCardModel<P>[]
  unmatched: P[]
}

const TIER_ORDER: PlanTier[] = ['Standard', 'Premium']

/** 同一 (档位, 席位, 版本) 重复时：sort_order 小者优先，再取 id 小者 */
function preferred<P extends PlanLike>(current: P | undefined, candidate: P): P {
  if (!current) return candidate
  const a = current.sort_order ?? Number.MAX_SAFE_INTEGER
  const b = candidate.sort_order ?? Number.MAX_SAFE_INTEGER
  if (b !== a) return b < a ? candidate : current
  return candidate.id < current.id ? candidate : current
}

export function buildPlanMatrix<P extends PlanLike>(plans: P[]): PlanMatrix<P> {
  const byTier = new Map<PlanTier, TierCardModel<P>>()
  const parsedOf = new Map<P, ParsedPlanName | null>()
  for (const plan of plans) {
    const parsed = parsePlanName(plan.name)
    parsedOf.set(plan, parsed)
    if (!parsed) continue
    let card = byTier.get(parsed.tier)
    if (!card) {
      card = { tier: parsed.tier, usageNote: GOREACH_TIER_USAGE[parsed.tier], seatOptions: [], normal: {}, warranty: {} }
      byTier.set(parsed.tier, card)
    }
    const slot = parsed.warranty ? card.warranty : card.normal
    slot[parsed.seats] = preferred(slot[parsed.seats], plan)
    if (!card.seatOptions.includes(parsed.seats)) card.seatOptions.push(parsed.seats)
  }
  // 不符合命名约定的套餐、以及同一格位落选的重复套餐，都按输入顺序进 unmatched（旧卡片兜底，不丢在售套餐）
  const unmatched = plans.filter((plan) => {
    const parsed = parsedOf.get(plan)
    if (!parsed) return true
    const card = byTier.get(parsed.tier)!
    return (parsed.warranty ? card.warranty : card.normal)[parsed.seats] !== plan
  })
  const cards: TierCardModel<P>[] = []
  for (const tier of TIER_ORDER) {
    const card = byTier.get(tier)
    if (!card) continue
    card.seatOptions.sort((a, b) => a - b)
    cards.push(card)
  }
  return { cards, unmatched }
}
