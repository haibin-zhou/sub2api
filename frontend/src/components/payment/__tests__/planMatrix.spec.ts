import { describe, expect, it } from 'vitest'
import { buildPlanMatrix, parsePlanName, type PlanLike } from '../planMatrix'

function plan(id: number, name: string, price: number, extra: Partial<PlanLike> = {}): PlanLike {
  return { id, name, price, currency: 'HKD', sort_order: id, ...extra }
}

describe('parsePlanName', () => {
  it('parses the agreed names', () => {
    expect(parsePlanName('Standard')).toEqual({ tier: 'Standard', seats: 1, warranty: false })
    expect(parsePlanName('Standard x 2')).toEqual({ tier: 'Standard', seats: 2, warranty: false })
    expect(parsePlanName('Standard x 3')).toEqual({ tier: 'Standard', seats: 3, warranty: false })
    expect(parsePlanName('Premium')).toEqual({ tier: 'Premium', seats: 1, warranty: false })
    expect(parsePlanName('Standard 质保')).toEqual({ tier: 'Standard', seats: 1, warranty: true })
    expect(parsePlanName('Standard x 2 质保')).toEqual({ tier: 'Standard', seats: 2, warranty: true })
    expect(parsePlanName('Standard x 3 质保')).toEqual({ tier: 'Standard', seats: 3, warranty: true })
    expect(parsePlanName('Premium x 2')).toEqual({ tier: 'Premium', seats: 2, warranty: false })
    expect(parsePlanName('Premium x 3 质保')).toEqual({ tier: 'Premium', seats: 3, warranty: true })
    expect(parsePlanName('Premium 质保')).toEqual({ tier: 'Premium', seats: 1, warranty: true })
  })

  it('tolerates case, × sign and whitespace differences', () => {
    expect(parsePlanName('standard X 2')).toEqual({ tier: 'Standard', seats: 2, warranty: false })
    expect(parsePlanName('STANDARD×3')).toEqual({ tier: 'Standard', seats: 3, warranty: false })
    expect(parsePlanName('  Standard   ×   2    质保 ')).toEqual({ tier: 'Standard', seats: 2, warranty: true })
    expect(parsePlanName('PREMIUM质保')).toEqual({ tier: 'Premium', seats: 1, warranty: true })
    expect(parsePlanName('Standard\tx\t2')).toEqual({ tier: 'Standard', seats: 2, warranty: false })
  })

  it('returns null for names outside the convention', () => {
    for (const name of ['', 'Pro', 'Standard Plus', 'Standard x', 'Standard x 0', 'Standard x 2 质保 年付', '质保 Standard', 'Standard 2', 'Max x 2'])
      expect(parsePlanName(name)).toBeNull()
  })
})

describe('buildPlanMatrix', () => {
  const plans = [
    plan(8, 'Premium 质保', 1799),
    plan(3, 'Standard x 3', 1050),
    plan(1, 'Standard', 350),
    plan(5, 'Standard x 2 质保', 998),
    plan(2, 'Standard x 2', 700),
    plan(7, 'Premium', 1400),
    plan(4, 'Standard 质保', 499),
    plan(6, 'Standard x 3 质保', 1497),
    plan(9, '老用户专享', 100),
  ]

  it('groups plans into Standard then Premium cards by seats and version', () => {
    const m = buildPlanMatrix(plans)
    expect(m.cards.map((c) => c.tier)).toEqual(['Standard', 'Premium'])
    const [std, prem] = m.cards
    expect(std.usageNote).toBe('约 1.25× Pro 用量')
    expect(prem.usageNote).toBe('约 6.25× Pro 用量')
    expect(std.seatOptions).toEqual([1, 2, 3])
    expect(prem.seatOptions).toEqual([1])
    expect(std.normal[1].id).toBe(1)
    expect(std.normal[2].id).toBe(2)
    expect(std.normal[3].id).toBe(3)
    expect(std.warranty[1].id).toBe(4)
    expect(std.warranty[2].id).toBe(5)
    expect(std.warranty[3].id).toBe(6)
    expect(prem.normal[1].id).toBe(7)
    expect(prem.warranty[1].id).toBe(8)
  })

  it('keeps unmatched plans in original order', () => {
    const m = buildPlanMatrix([plan(20, 'Foo', 1), ...plans, plan(21, 'Bar', 2)])
    expect(m.unmatched.map((p) => p.id)).toEqual([20, 9, 21])
  })

  it('collects seat options from both versions, deduplicated and ascending', () => {
    const m = buildPlanMatrix([plan(1, 'Standard x 3 质保', 1497), plan(2, 'Standard', 350), plan(3, 'Standard 质保', 499)])
    expect(m.cards).toHaveLength(1)
    expect(m.cards[0].seatOptions).toEqual([1, 3])
    expect(m.cards[0].normal[3]).toBeUndefined()
  })

  it('picks the lowest sort_order, then lowest id, for duplicates', () => {
    const m = buildPlanMatrix([
      plan(12, 'Standard', 350, { sort_order: 5 }),
      plan(11, 'standard x 1', 360, { sort_order: 5 }),
      plan(13, 'Standard', 370, { sort_order: 9 }),
      plan(15, 'Premium', 1400, { sort_order: 2 }),
      plan(14, 'Premium', 1500, { sort_order: 1 }),
    ])
    expect(m.cards[0].normal[1].id).toBe(11)
    expect(m.cards[1].normal[1].id).toBe(14)
    // 落选的重复套餐按输入顺序进入 unmatched，由旧卡片兜底显示，不得丢失
    expect(m.unmatched.map((p) => p.id)).toEqual([12, 13, 15])
  })

  it('omits tiers without plans and handles an empty list', () => {
    expect(buildPlanMatrix([plan(7, 'Premium', 1400)]).cards.map((c) => c.tier)).toEqual(['Premium'])
    expect(buildPlanMatrix([])).toEqual({ cards: [], unmatched: [] })
  })
})
