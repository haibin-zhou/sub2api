import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import SubscriptionsView from '../SubscriptionsView.vue'

const { getMySubscriptions, getSubscriptionUsage, getSubscriptionPeriodUsage } = vi.hoisted(() => ({
  getMySubscriptions: vi.fn(),
  getSubscriptionUsage: vi.fn(),
  getSubscriptionPeriodUsage: vi.fn(),
}))

vi.mock('@/api/subscriptions', () => ({
  default: { getMySubscriptions, getSubscriptionUsage, getSubscriptionPeriodUsage },
}))
vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showError: vi.fn(), cachedPublicSettings: null }),
}))
vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn() }),
}))
vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})

function sub(id: number, extra: Record<string, unknown> = {}) {
  return {
    id,
    user_id: 1,
    group_id: id,
    status: 'active',
    starts_at: '2026-09-01T00:00:00Z',
    daily_usage_usd: 0,
    weekly_usage_usd: 0,
    monthly_usage_usd: 0,
    daily_window_start: null,
    weekly_window_start: null,
    monthly_window_start: null,
    created_at: '2026-09-01T00:00:00Z',
    updated_at: '2026-09-01T00:00:00Z',
    expires_at: new Date(Date.now() + 2 * 86400_000).toISOString(),
    group: { id, name: `G${id}`, platform: 'anthropic', rate_multiplier: 1 },
    ...extra,
  }
}

async function mountView() {
  const wrapper = mount(SubscriptionsView, {
    global: { stubs: { AppLayout: { template: '<div><slot /></div>' }, Icon: true } },
  })
  await flushPromises()
  return wrapper
}

const cards = (wrapper: Awaited<ReturnType<typeof mountView>>) => wrapper.findAll('.rounded-2xl')

describe('SubscriptionsView provisioning', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getSubscriptionPeriodUsage.mockResolvedValue([])
    getSubscriptionUsage.mockResolvedValue([
      { group_id: 1, usage: null, error: { type: 'no_available_account' } },
    ])
  })

  it('shows the notice without countdown or renew button, leaving other subscriptions unchanged', async () => {
    getMySubscriptions.mockResolvedValue([sub(1, { provisioning: true }), sub(2, { provisioning: false })])
    const wrapper = await mountView()
    const [preparing, normal] = cards(wrapper)

    expect(preparing.get('[data-testid="preparing-notice-1"]').text()).toBe('userSubscriptions.preparingNotice')
    expect(preparing.text()).toContain('userSubscriptions.preparing')
    expect(preparing.text()).not.toContain('userSubscriptions.expires')
    expect(preparing.text()).not.toContain('userSubscriptions.daysRemaining')
    expect(preparing.text()).not.toContain('payment.renewNow')
    expect(preparing.text()).not.toContain('noAvailableAccount')

    expect(normal.find('[data-testid="preparing-notice-2"]').exists()).toBe(false)
    expect(normal.text()).toContain('userSubscriptions.expires')
    expect(normal.text()).toContain('userSubscriptions.daysRemaining')
    expect(normal.text()).toContain('payment.renewNow')
  })

  it('does not call a subscription expired while its account is still being prepared', async () => {
    getMySubscriptions.mockResolvedValue([
      sub(1, { provisioning: true, status: 'expired', expires_at: '2026-09-02T00:00:00Z' }),
    ])
    const wrapper = await mountView()

    expect(wrapper.find('[data-testid="preparing-notice-1"]').exists()).toBe(true)
    expect(wrapper.text()).not.toContain('userSubscriptions.status.expired')
  })

  it('keeps the renew button on expired subscriptions but not on suspended ones', async () => {
    getMySubscriptions.mockResolvedValue([
      sub(1, { status: 'expired', expires_at: '2026-09-02T00:00:00Z' }),
      sub(2, { status: 'suspended' }),
    ])
    const [expired, suspended] = cards(await mountView())
    expect(expired.text()).toContain('payment.renewNow')
    expect(suspended.text()).not.toContain('payment.renewNow')
  })
})
