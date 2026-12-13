import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import DistributorCenterView from '../DistributorCenterView.vue'

const { getOverview, listCommissions, listStatements, getStatement, showSuccess, showError } = vi.hoisted(() => ({
  getOverview: vi.fn(),
  listCommissions: vi.fn(),
  listStatements: vi.fn(),
  getStatement: vi.fn(),
  showSuccess: vi.fn(),
  showError: vi.fn(),
}))

vi.mock('@/api/distributor', () => ({
  distributorAPI: { getOverview, listCommissions, listStatements, getStatement },
  default: { getOverview, listCommissions, listStatements, getStatement },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showSuccess, showError }),
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({ copyToClipboard: vi.fn().mockResolvedValue(true) }),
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
  Pagination: true,
  LoadingSpinner: true,
  Icon: true,
}

const overview = {
  is_distributor: true, status: 'active', aff_code: 'ABC123', invitee_count: 7, converted_count: 3,
  pending_usd: 11.5, unpaid_usd: 22.25, paid_usd: 33, low_usd: 5, high_usd: 10, eligible_days: 30,
}
const page = (items: unknown[]) => ({ items, total: items.length, page: 1, page_size: 20, pages: 1 })

describe('DistributorCenterView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    listCommissions.mockResolvedValue(page([
      { id: 1, invitee_email: 'a***@x***.com', plan_name: 'Pro', tier: 'low', amount_usd: 5,
        order_completed_at: '2026-11-01T00:00:00Z', eligible_at: '2026-12-01T00:00:00Z', status: 'pending' },
    ]))
    listStatements.mockResolvedValue(page([
      { id: 9, period: '2026-11', commission_count: 2, total_usd: 15, status: 'paid', paid_at: '2026-11-30T00:00:00Z',
        adjustments: [] },
    ]))
    getStatement.mockResolvedValue({
      id: 9, period: '2026-11', commission_count: 2, total_usd: 15, status: 'paid', adjustments: [
        { amount_usd: -1, reason: 'refund-adj', by: 1, at: '2026-11-30T00:00:00Z' }],
      items: [{ id: 2, invitee_email: 'z***@m***.org', plan_name: 'Max', tier: 'high', amount_usd: 10,
        order_completed_at: '2026-10-01T00:00:00Z', status: 'settled' }],
    })
  })

  it('shows not-distributor notice and does not load lists', async () => {
    getOverview.mockResolvedValue({ is_distributor: false })
    const w = mount(DistributorCenterView, { global: { stubs } })
    await flushPromises()
    expect(w.text()).toContain('distribution.center.notDistributor')
    expect(listCommissions).not.toHaveBeenCalled()
    expect(listStatements).not.toHaveBeenCalled()
  })

  it('renders three amount cards, invite link, and banner params', async () => {
    getOverview.mockResolvedValue(overview)
    const w = mount(DistributorCenterView, { global: { stubs } })
    await flushPromises()
    const text = w.text()
    expect(text).toContain('$11.50')
    expect(text).toContain('$22.25')
    expect(text).toContain('$33.00')
    expect(w.find('[data-testid="invite-link"]').text()).toContain('aff=ABC123')
    expect(text).toContain('"days":30')
    expect(text).toContain('a***@x***.com')
  })

  it('expands a statement to show masked invitee and adjustments', async () => {
    getOverview.mockResolvedValue(overview)
    const w = mount(DistributorCenterView, { global: { stubs } })
    await flushPromises()
    await w.find('[data-testid="statement-row-9"]').trigger('click')
    await flushPromises()
    expect(getStatement).toHaveBeenCalledWith(9)
    const detail = w.find('[data-testid="statement-detail-9"]').text()
    expect(detail).toContain('z***@m***.org')
    expect(detail).toContain('refund-adj')
  })

  it('F6: commissions load failure shows an error state, not the empty state', async () => {
    getOverview.mockResolvedValue(overview)
    listCommissions.mockRejectedValue({ status: 500, message: 'down' })
    const w = mount(DistributorCenterView, { global: { stubs } })
    await flushPromises()
    expect(w.find('[data-testid="commissions-error"]').exists()).toBe(true)
    expect(w.text()).not.toContain('distribution.center.noCommissions')
  })

  it('F6: void commissions show their void reason', async () => {
    getOverview.mockResolvedValue(overview)
    listCommissions.mockResolvedValue(page([
      { id: 3, invitee_email: 'b***@x***.com', plan_name: 'Pro', tier: 'low', amount_usd: 5,
        order_completed_at: '2026-11-01T00:00:00Z', eligible_at: '2026-12-01T00:00:00Z', status: 'void', void_reason: '订单退款' },
    ]))
    const w = mount(DistributorCenterView, { global: { stubs } })
    await flushPromises()
    expect(w.text()).toContain('订单退款')
  })
})
