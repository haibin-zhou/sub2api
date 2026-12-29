import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import GoreachPlanCard from '../GoreachPlanCard.vue'
import { buildPlanMatrix, type PlanLike } from '../planMatrix'

function plan(id: number, name: string, price: number): PlanLike {
  return { id, name, price, currency: 'HKD', sort_order: id }
}

const ALL = [
  plan(1, 'Standard', 350), plan(2, 'Standard x 2', 700), plan(3, 'Standard x 3', 1050),
  plan(4, 'Standard 质保', 499), plan(5, 'Standard x 2 质保', 998), plan(6, 'Standard x 3 质保', 1497),
  plan(7, 'Premium', 1400), plan(8, 'Premium 质保', 1799),
]

function cardOf(plans: PlanLike[], tier: 'Standard' | 'Premium' = 'Standard') {
  const card = buildPlanMatrix(plans).cards.find((c) => c.tier === tier)
  if (!card) throw new Error('missing card')
  return card
}

const mountCard = (props: Record<string, unknown>) => mount(GoreachPlanCard, { props: props as never })

describe('GoreachPlanCard', () => {
  it('renders tier header and defaults to the warranty version with the smallest seat count', async () => {
    const w = mountCard({ card: cardOf(ALL) })
    expect(w.get('[data-testid="plan-tier"]').text()).toBe('Standard')
    expect(w.get('[data-testid="plan-usage"]').text()).toBe('约 1.25× Pro 用量')
    const pill1 = w.get('[data-testid="seat-pill-1"]')
    expect(pill1.classes()).toContain('on')
    expect(pill1.element.tagName).toBe('BUTTON')
    expect(pill1.attributes('type')).toBe('button')
    expect(pill1.attributes('aria-pressed')).toBe('true')
    expect(pill1.attributes('role')).toBeUndefined()
    expect(w.get('[data-testid="seat-pill-2"]').attributes('aria-pressed')).toBe('false')
    const warranty = w.get('[data-testid="ver-warranty"]')
    expect(warranty.classes()).toContain('pick')
    expect(warranty.element.tagName).toBe('BUTTON')
    expect(warranty.attributes('type')).toBe('button')
    expect(warranty.attributes('aria-pressed')).toBe('true')
    expect(warranty.attributes('role')).toBeUndefined()
    expect(warranty.attributes('disabled')).toBeUndefined()
    expect(w.get('[data-testid="ver-normal"]').attributes('aria-pressed')).toBe('false')
    expect(warranty.text()).toContain('推荐 · 有质保')
    expect(warranty.get('.num').text()).toBe('499')
    expect(warranty.get('.usd').text()).toBe('≈ US$64')
    expect(warranty.text()).toContain('HK$')
    expect(warranty.text()).toContain('HKD')
    expect(warranty.text()).toContain('Anthropic · / 30天')
    expect(warranty.get('.ver-seat').text()).toBe('1 席位 HK$499 · 2 席位 HK$998 · 3 席位 HK$1497')
    expect(w.get('[data-testid="ver-normal"]').get('.num').text()).toBe('350')
    expect(w.get('[data-testid="ver-normal"]').classes()).not.toContain('pick')
    expect(w.get('[data-testid="plan-note"]').text()).toContain('多席位价格为单席位 × 席位数')

    await w.get('[data-testid="plan-cta"]').trigger('click')
    expect(w.get('[data-testid="plan-cta"]').text()).toBe('立即开通')
    expect((w.emitted('select')![0][0] as PlanLike).id).toBe(4)
  })

  it('updates price and emitted plan after switching seats and version', async () => {
    const w = mountCard({ card: cardOf(ALL) })
    await w.get('[data-testid="seat-pill-2"]').trigger('click')
    expect(w.get('[data-testid="seat-pill-2"]').classes()).toContain('on')
    expect(w.get('[data-testid="ver-warranty"]').get('.num').text()).toBe('998')
    expect(w.get('[data-testid="ver-warranty"]').get('.usd').text()).toBe('≈ US$128')
    expect(w.get('[data-testid="ver-normal"]').get('.num').text()).toBe('700')
    await w.get('[data-testid="plan-cta"]').trigger('click')
    expect((w.emitted('select')![0][0] as PlanLike).id).toBe(5)

    await w.get('[data-testid="ver-normal"]').trigger('click')
    expect(w.get('[data-testid="ver-normal"]').classes()).toContain('pick')
    expect(w.get('[data-testid="ver-normal"]').attributes('aria-pressed')).toBe('true')
    expect(w.get('[data-testid="ver-warranty"]').classes()).not.toContain('pick')
    expect(w.get('[data-testid="ver-warranty"]').attributes('aria-pressed')).toBe('false')
    await w.get('[data-testid="seat-pill-3"]').trigger('click')
    await w.get('[data-testid="plan-cta"]').trigger('click')
    expect((w.emitted('select')![1][0] as PlanLike).id).toBe(3)
  })

  it('greys out a version missing at the current seat count and falls back to the other', async () => {
    const card = cardOf([plan(1, 'Standard', 350), plan(4, 'Standard 质保', 499), plan(2, 'Standard x 2', 700)])
    const w = mountCard({ card })
    expect(w.get('[data-testid="ver-warranty"]').classes()).toContain('pick')
    await w.get('[data-testid="seat-pill-2"]').trigger('click')
    const warranty = w.get('[data-testid="ver-warranty"]')
    expect(warranty.classes()).toContain('off')
    expect(warranty.attributes('disabled')).toBeDefined()
    expect(warranty.attributes('aria-pressed')).toBe('false')
    expect(w.get('[data-testid="ver-normal"]').classes()).toContain('pick')
    await warranty.trigger('click')
    expect(w.get('[data-testid="ver-normal"]').classes()).toContain('pick')
    await w.get('[data-testid="plan-cta"]').trigger('click')
    expect((w.emitted('select')![0][0] as PlanLike).id).toBe(2)
  })

  it('defaults to normal when the smallest seat has no warranty plan', () => {
    const w = mountCard({ card: cardOf([plan(7, 'Premium', 1400)], 'Premium') })
    expect(w.get('[data-testid="ver-normal"]').classes()).toContain('pick')
    expect(w.get('[data-testid="ver-warranty"]').classes()).toContain('off')
    expect(w.get('[data-testid="ver-warranty"]').attributes('disabled')).toBeDefined()
  })

  it('shows a static seat pill and single-seat note when only one seat option exists', () => {
    const w = mountCard({ card: cardOf(ALL, 'Premium') })
    expect(w.findAll('button.seat-pill')).toHaveLength(0)
    expect(w.get('[data-testid="seat-pill-1"]').element.tagName).toBe('SPAN')
    expect(w.get('[data-testid="seat-pill-1"]').text()).toBe('1 席位')
    expect(w.get('[data-testid="ver-warranty"]').get('.num').text()).toBe('1799')
    expect(w.get('[data-testid="ver-warranty"]').get('.usd').text()).toBe('≈ US$230')
    expect(w.get('[data-testid="ver-warranty"]').get('.ver-seat').text()).toBe('1 席位 · 单账号独立官方席位')
    expect(w.get('[data-testid="plan-note"]').text()).toContain('适合高频调用、多项目并行')
  })

  it('offers Premium in multiple seats priced as single seat × seats', async () => {
    const w = mountCard({
      card: cardOf([
        ...ALL, plan(9, 'Premium x 2', 2800), plan(10, 'Premium x 3', 4200),
        plan(11, 'Premium x 2 质保', 3598), plan(12, 'Premium x 3 质保', 5397),
      ], 'Premium'),
    })
    expect(w.findAll('button.seat-pill').map((p) => p.text())).toEqual(['1 席位', '2 席位', '3 席位'])
    expect(w.get('[data-testid="ver-warranty"]').get('.ver-seat').text()).toBe('1 席位 HK$1799 · 2 席位 HK$3598 · 3 席位 HK$5397')
    expect(w.get('[data-testid="plan-note"]').text()).toContain('多席位价格为单席位 × 席位数')
    await w.get('[data-testid="seat-pill-3"]').trigger('click')
    expect(w.get('[data-testid="ver-normal"]').get('.num').text()).toBe('4200')
    await w.get('[data-testid="plan-cta"]').trigger('click')
    expect((w.emitted('select')![0][0] as PlanLike).id).toBe(12)
  })

  it('supports ctaText, renewal hint and disabled state', async () => {
    const custom = mountCard({ card: cardOf(ALL), ctaText: '去开通' })
    expect(custom.get('[data-testid="plan-cta"]').text()).toBe('去开通')

    const renew = mountCard({ card: cardOf(ALL), renewalPlanIds: [5] })
    expect(renew.get('[data-testid="plan-cta"]').text()).toBe('立即开通')
    await renew.get('[data-testid="seat-pill-2"]').trigger('click')
    expect(renew.get('[data-testid="plan-cta"]').text()).toBe('续费我的席位')

    const off = mountCard({ card: cardOf(ALL), disabled: true })
    expect(off.get('[data-testid="plan-cta"]').attributes('disabled')).toBeDefined()
    await off.get('[data-testid="plan-cta"]').trigger('click')
    expect(off.emitted('select')).toBeUndefined()
  })
})
