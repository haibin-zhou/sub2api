import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'

const getPublicPlans = vi.fn()
vi.mock('@/api/payment', () => ({ paymentAPI: { getPublicPlans: (...args: unknown[]) => getPublicPlans(...args) } }))

const push = vi.fn()
vi.mock('vue-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-router')>()
  return { ...actual, useRouter: () => ({ push }) }
})

import GoreachLanding from '../GoreachLanding.vue'
import {
  GOREACH_ADVANTAGES,
  GOREACH_AFTER_SALES,
  GOREACH_COMPARE_ROWS,
  GOREACH_FAQS,
  GOREACH_HOW_STEPS,
  GOREACH_WORKBENCH,
} from '../goreachContent'

const plan = (id: number, name: string, price: number, sort_order = 0) => ({
  id, name, price, currency: 'HKD', description: '', features: '', sort_order, validity_days: 30, validity_unit: 'days',
})

const CONVENTION_PLANS = [
  plan(1, 'Standard', 350), plan(2, 'Standard x 2', 700), plan(3, 'Standard x 3', 1050), plan(4, 'Premium', 1400),
  plan(5, 'Standard 质保', 499), plan(6, 'Standard x 2 质保', 998), plan(7, 'Standard x 3 质保', 1497),
  plan(8, 'Premium 质保', 1799), plan(9, 'Premium x 2', 2800), plan(10, 'Premium x 2 质保', 3598),
]

function mountLanding(props: { isAuthenticated: boolean; dashboardPath: string; siteLogo?: string }) {
  return mount(GoreachLanding, { props, global: { stubs: { RouterLink: RouterLinkStub } } })
}

function linkTargets(wrapper: ReturnType<typeof mountLanding>, selector?: string) {
  const scope = selector ? wrapper.get(selector) : wrapper
  return scope.findAllComponents(RouterLinkStub).map((link) => link.props('to'))
}

const REGISTER_TO_SUBSCRIPTION = `/register?redirect=${encodeURIComponent('/purchase?tab=subscription')}`

beforeEach(() => {
  push.mockReset()
  // Default: API unavailable → landing falls back to the built-in convention plans.
  getPublicPlans.mockReset().mockRejectedValue(new Error('offline'))
})

describe('GoreachLanding', () => {
  describe('brand logo', () => {
    it('shows the configured site logo in the nav brand', () => {
      const logo = 'data:image/svg+xml;base64,PHN2Zy8+'
      const wrapper = mountLanding({ isAuthenticated: false, dashboardPath: '/dashboard', siteLogo: logo })
      const img = wrapper.get('header.nav .brand img.brand-logo')
      expect(img.attributes('src')).toBe(logo)
      expect(wrapper.find('header.nav .brand .brand-mark').exists()).toBe(false)
    })

    it('falls back to the built-in mark when no site logo is configured', () => {
      const wrapper = mountLanding({ isAuthenticated: false, dashboardPath: '/dashboard' })
      expect(wrapper.find('header.nav .brand img').exists()).toBe(false)
      expect(wrapper.find('header.nav .brand .brand-mark').exists()).toBe(true)
    })
  })

  describe('six sections', () => {
    const wrapper = mountLanding({ isAuthenticated: false, dashboardPath: '/dashboard' })

    it('has a nav with the six section anchors in order', () => {
      const links = wrapper.findAll('header.nav .nav-links a')
      expect(links.map((a) => a.text())).toEqual(['核心利益点', '订阅价格', '售后服务', '方案对比', '使用方式', '常见问题'])
      const ids = links.map((a) => a.attributes('href')!.slice(1))
      expect(ids).toEqual(['top', 'pricing', 'service', 'risk', 'how', 'faq'])
      for (const id of ids) expect(wrapper.find(`section#${id}`).exists()).toBe(true)
    })

    it('renders the intro headline and all six advantages', () => {
      const intro = wrapper.get('section#top')
      expect(intro.text()).toContain('官方企业版席位，一人一号，由 Goreach 托管')
      expect(intro.findAll('.ii')).toHaveLength(6)
      for (const a of GOREACH_ADVANTAGES) expect(intro.text()).toContain(a.title)
    })

    it('renders the after-sales rules, formulas, example and exclusions', () => {
      const svc = wrapper.get('section#service')
      expect(svc.text()).toContain('质保服务与售后规则')
      expect(svc.text()).toContain(GOREACH_AFTER_SALES.refund.formula)
      expect(svc.text()).toContain(GOREACH_AFTER_SALES.reseat.formula)
      expect(svc.text()).toContain('退款与补席二选一')
      expect(svc.text()).toContain(GOREACH_AFTER_SALES.example.refund)
      // 示例按公式计算：质保版 1799、普通版 1400、每天 59.96、已用 10 天 → 退款 (1259.3 − 599.6) × 70% = 461.79；补席 599.6 + 420 = 1019.6
      expect(svc.get('.svc-eg-num').text()).toContain('¥461.79元')
      expect(svc.get('.svc-eg-num').text()).toContain('¥1019.6元')
      expect(svc.findAll('.svc-rules li')).toHaveLength(GOREACH_AFTER_SALES.exclusions.items.length)
      for (const f of GOREACH_AFTER_SALES.footnotes) expect(svc.text()).toContain(f)
    })

    it('renders the policy risk notice and six comparison rows', () => {
      const risk = wrapper.get('section#risk')
      expect(risk.text()).toContain('上游政策风险')
      expect(risk.findAll('table.compare tbody tr')).toHaveLength(GOREACH_COMPARE_ROWS.length)
      expect(risk.text()).toContain('境外主体 + 企业商业卡统一支付')
    })

    it('renders four how-to steps and the workbench apps', () => {
      const how = wrapper.get('section#how')
      expect(how.findAll('.steps .step')).toHaveLength(GOREACH_HOW_STEPS.length)
      expect(how.findAll('.fapp')).toHaveLength(GOREACH_WORKBENCH.apps.length)
      expect(how.text()).toContain(GOREACH_WORKBENCH.title)
    })

    it('renders six FAQ entries as details, the refund one describing warranty rules', () => {
      const faq = wrapper.get('section#faq')
      expect(faq.findAll('details')).toHaveLength(GOREACH_FAQS.length)
      expect(GOREACH_FAQS).toHaveLength(6)
      expect(faq.text()).toContain('退款金额最低为 0 元')
    })

    it('has no demo footer text or edit controls', () => {
      expect(wrapper.text()).not.toContain('DEMO')
      expect(wrapper.text()).not.toContain('占位')
      expect(wrapper.find('[contenteditable]').exists()).toBe(false)
      expect(wrapper.get('footer').text()).toContain('© 2026 Goreach')
    })

    it('links 售后条款 in the footer to the in-page after-sales section', () => {
      const link = wrapper.get('footer a[href="#service"]')
      expect(link.text()).toBe('售后条款')
      expect(wrapper.find('section#service').exists()).toBe(true)
    })
  })

  describe('guest', () => {
    const wrapper = mountLanding({ isAuthenticated: false, dashboardPath: '/dashboard' })

    it('shows login and register entry points in the nav', () => {
      const nav = linkTargets(wrapper, 'header.nav')
      expect(nav).toContain('/login')
      expect(nav).toContain('/register')
    })

    it('links the brand to /home', () => {
      expect(wrapper.get('header.nav').findComponent(RouterLinkStub).props('to')).toBe('/home')
    })

    it('does not show the dashboard entry', () => {
      expect(wrapper.text()).not.toContain('进入控制台')
    })
  })

  describe('authenticated', () => {
    const wrapper = mountLanding({ isAuthenticated: true, dashboardPath: '/admin/dashboard' })

    it('replaces nav login/register with a dashboard button', () => {
      const nav = linkTargets(wrapper, 'header.nav')
      expect(nav).toContain('/admin/dashboard')
      expect(nav).not.toContain('/login')
      expect(nav).not.toContain('/register')
      expect(wrapper.get('.nav-auth').text()).toBe('进入控制台')
    })

    it('has no login or register links anywhere', () => {
      const all = linkTargets(wrapper)
      expect(all.some((to) => String(to).startsWith('/login'))).toBe(false)
      expect(all.some((to) => String(to).startsWith('/register'))).toBe(false)
    })
  })

  describe('pricing fallback (API failure)', () => {
    it('shows Standard and Premium cards with the confirmed warranty prices preselected', async () => {
      const wrapper = mountLanding({ isAuthenticated: false, dashboardPath: '/dashboard' })
      await flushPromises()
      const cards = wrapper.findAll('section#pricing .gp-card')
      expect(cards.map((c) => c.get('[data-testid="plan-tier"]').text())).toEqual(['Standard', 'Premium'])
      expect(cards[0].get('[data-testid="ver-warranty"] .num').text()).toBe('499')
      expect(cards[0].get('[data-testid="ver-normal"] .num').text()).toBe('350')
      expect(cards[1].get('[data-testid="ver-warranty"] .num').text()).toBe('1799')
      expect(cards[1].get('[data-testid="ver-normal"] .num').text()).toBe('1400')
      for (const card of cards)
        expect(card.findAll('.seat-pill').map((p) => p.text())).toEqual(['1 席位', '2 席位', '3 席位'])
      for (const [seats, warranty, normal] of [[2, '3598', '2800'], [3, '5397', '4200']]) {
        await cards[1].get(`[data-testid="seat-pill-${seats}"]`).trigger('click')
        expect(cards[1].get('[data-testid="ver-warranty"] .num').text()).toBe(warranty)
        expect(cards[1].get('[data-testid="ver-normal"] .num').text()).toBe(normal)
      }
    })

    it('sends guests to register, then the subscription tab (no plan id for built-in plans)', async () => {
      const wrapper = mountLanding({ isAuthenticated: false, dashboardPath: '/dashboard' })
      await flushPromises()
      const cta = wrapper.get('section#pricing .gp-card [data-testid="plan-cta"]')
      expect(cta.text()).toBe('注册并开通')
      await cta.trigger('click')
      expect(push).toHaveBeenCalledWith(REGISTER_TO_SUBSCRIPTION)
    })

    it('sends signed-in users straight to the subscription tab', async () => {
      const wrapper = mountLanding({ isAuthenticated: true, dashboardPath: '/dashboard' })
      await flushPromises()
      const cta = wrapper.get('section#pricing .gp-card [data-testid="plan-cta"]')
      expect(cta.text()).toBe('立即开通')
      await cta.trigger('click')
      expect(push).toHaveBeenCalledWith('/purchase?tab=subscription')
    })

    it('keeps the built-in plans when the API returns no plans', async () => {
      getPublicPlans.mockReset().mockResolvedValue({ data: [] })
      const wrapper = mountLanding({ isAuthenticated: false, dashboardPath: '/dashboard' })
      await flushPromises()
      expect(wrapper.findAll('section#pricing .gp-card')).toHaveLength(2)
    })
  })

  describe('pricing from backend plans', () => {
    beforeEach(() => {
      getPublicPlans.mockReset().mockResolvedValue({ data: CONVENTION_PLANS })
    })

    it('sends signed-in users to the payment page with the selected plan', async () => {
      const wrapper = mountLanding({ isAuthenticated: true, dashboardPath: '/dashboard' })
      await flushPromises()
      const [standard, premium] = wrapper.findAll('section#pricing .gp-card')
      await standard.get('[data-testid="plan-cta"]').trigger('click')
      expect(push).toHaveBeenLastCalledWith('/purchase?tab=subscription&plan=5')
      await standard.get('[data-testid="seat-pill-2"]').trigger('click')
      await standard.get('[data-testid="ver-normal"]').trigger('click')
      await standard.get('[data-testid="plan-cta"]').trigger('click')
      expect(push).toHaveBeenLastCalledWith('/purchase?tab=subscription&plan=2')
      await premium.get('[data-testid="plan-cta"]').trigger('click')
      expect(push).toHaveBeenLastCalledWith('/purchase?tab=subscription&plan=8')
      await premium.get('[data-testid="seat-pill-2"]').trigger('click')
      await premium.get('[data-testid="plan-cta"]').trigger('click')
      expect(push).toHaveBeenLastCalledWith('/purchase?tab=subscription&plan=10')
    })

    it('sends guests to register, then back to the chosen plan', async () => {
      const wrapper = mountLanding({ isAuthenticated: false, dashboardPath: '/dashboard' })
      await flushPromises()
      await wrapper.get('section#pricing .gp-card [data-testid="plan-cta"]').trigger('click')
      expect(push).toHaveBeenCalledWith(`/register?redirect=${encodeURIComponent('/purchase?tab=subscription&plan=5')}`)
    })

    it('shows plans outside the naming convention as simple cards', async () => {
      getPublicPlans.mockReset().mockResolvedValue({
        data: [...CONVENTION_PLANS, { ...plan(20, 'Enterprise Custom', 99.5), currency: 'USD', features: '- 专属对接\n• 定制额度' }],
      })
      const wrapper = mountLanding({ isAuthenticated: false, dashboardPath: '/dashboard' })
      await flushPromises()
      expect(wrapper.findAll('section#pricing .gp-card')).toHaveLength(2)
      const extra = wrapper.get('section#pricing .plan-extra')
      expect(extra.get('h3').text()).toBe('Enterprise Custom')
      expect(extra.get('.num').text()).toBe('99.50')
      expect(extra.findAll('li').map((li) => li.text())).toEqual(['专属对接', '定制额度'])
      expect(extra.findComponent(RouterLinkStub).props('to')).toBe(
        `/register?redirect=${encodeURIComponent('/purchase?tab=subscription&plan=20')}`,
      )
    })
  })
})
