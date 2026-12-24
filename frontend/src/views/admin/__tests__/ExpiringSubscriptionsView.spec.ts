import { describe, expect, it, vi, beforeEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import ExpiringSubscriptionsView from '../ExpiringSubscriptionsView.vue'

const { getOpsOverview, listExpiring, showError } = vi.hoisted(() => ({
  getOpsOverview: vi.fn(),
  listExpiring: vi.fn(),
  showError: vi.fn(),
}))

vi.mock('@/api/admin/subscriptions', () => ({
  subscriptionsAPI: { getOpsOverview, listExpiring },
  default: { getOpsOverview, listExpiring },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showError }),
}))

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) =>
        params ? `${key}:${JSON.stringify(params)}` : key,
    }),
  }
})

const stubs = {
  AppLayout: { template: '<div><slot /></div>' },
  Pagination: { props: ['page', 'total', 'pageSize'], template: '<div data-testid="pagination" />' },
  LoadingSpinner: true,
  Icon: true,
  // 席位池区块有自己的 spec（components/admin/subscription/__tests__/SeatPoolPanel.spec.ts）
  SeatPoolPanel: true,
}

const baseOverview = {
  accounts: { total: 8, active: 6, error: 1, disabled: 1, idle_7d: 2, idle_ratio: 0.25 },
  expiring_soon: 2,
}

const rows = [
  { id: 2, user_id: 2, user_email: 'b@x.com', username: '', group_id: 9, group_name: 'Standard:b@x.com',
    starts_at: '2026-11-14T12:00:00Z', expires_at: '2026-12-13T14:00:00Z', remaining_seconds: 7200, weekly_usage_usd: 1.5 },
  { id: 1, user_id: 1, user_email: 'a@x.com', username: 'alice', group_id: 8, group_name: 'Premium:a@x.com',
    starts_at: '2026-11-18T12:00:00Z', expires_at: '2026-12-18T17:00:00Z', remaining_seconds: 5 * 86400 + 5 * 3600, weekly_usage_usd: 12 },
]

describe('ExpiringSubscriptionsView', () => {
  beforeEach(() => {
    getOpsOverview.mockReset()
    listExpiring.mockReset()
    showError.mockReset()
    listExpiring.mockResolvedValue({ items: rows, total: 2, page: 1, page_size: 20, pages: 1 })
  })

  it('shows account stats and the expiring list soonest-first with remaining time', async () => {
    getOpsOverview.mockResolvedValue({
      ...baseOverview,
      revenue: { paying_users: 5, paid_orders: 11, total_amount: { HKD: 3150, USD: 136 } },
    })
    const wrapper = mount(ExpiringSubscriptionsView, { global: { stubs } })
    await flushPromises()

    expect(listExpiring).toHaveBeenCalledWith(1, 20)
    expect(wrapper.get('[data-testid="card-accounts"]').text()).toContain('8')
    expect(wrapper.get('[data-testid="card-idle"]').text()).toContain('25%')
    expect(wrapper.get('[data-testid="card-paying-users"]').text()).toContain('5')
    const revenue = wrapper.findAll('[data-testid="revenue-amount"]').map((n) => n.text().replace(/\s+/g, ' '))
    expect(revenue).toEqual(['HK$3,150.00 HKD', '$136.00 USD'])

    const remaining = wrapper.findAll('[data-testid="remaining"]')
    expect(remaining).toHaveLength(2)
    expect(remaining[0].text()).toContain('admin.expiring.remaining.hours')
    expect(remaining[0].classes()).toContain('text-red-600')
    expect(remaining[1].text()).toContain('"days":5')
    expect(remaining[1].classes()).not.toContain('text-red-600')
    expect(wrapper.text()).toContain('Standard:b@x.com')
  })

  it('hides revenue cards when the API omits revenue (operator)', async () => {
    getOpsOverview.mockResolvedValue(baseOverview)
    const wrapper = mount(ExpiringSubscriptionsView, { global: { stubs } })
    await flushPromises()

    expect(wrapper.find('[data-testid="card-accounts"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="card-paying-users"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="card-revenue"]').exists()).toBe(false)
  })

  it('shows the empty state when nothing expires', async () => {
    getOpsOverview.mockResolvedValue(baseOverview)
    listExpiring.mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20, pages: 0 })
    const wrapper = mount(ExpiringSubscriptionsView, { global: { stubs } })
    await flushPromises()

    expect(wrapper.find('[data-testid="expiring-empty"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="pagination"]').exists()).toBe(false)
  })
})
