import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import CommissionsView from '../CommissionsView.vue'

const { listCommissions, listDistributors, voidCommission, getSettings, getPlans, showError, showSuccess } = vi.hoisted(() => ({
  listCommissions: vi.fn(),
  listDistributors: vi.fn(),
  voidCommission: vi.fn(),
  getSettings: vi.fn(),
  getPlans: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
}))

vi.mock('@/api/admin/distributors', () => ({
  distributorsAdminAPI: { listCommissions, listDistributors, voidCommission, getSettings },
  default: { listCommissions, listDistributors, voidCommission, getSettings },
}))
vi.mock('@/api/admin/payment', () => ({ adminPaymentAPI: { getPlans }, default: { getPlans } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess }) }))
vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) => (params ? `${key}:${JSON.stringify(params)}` : key),
    }),
  }
})

const stubs = {
  AppLayout: { template: '<div><slot /></div>' },
  Pagination: true,
  LoadingSpinner: true,
  Icon: true,
  BaseDialog: { props: ['show', 'title'], template: '<div v-if="show" data-testid="dialog"><slot /><slot name="footer" /></div>' },
}

const mk = (id: number, status: string) => ({
  id, distributor_id: 1, distributor_email: 'd@x.com', invitee_user_id: 2, invitee_email: 'inv@x.com', order_id: 9,
  plan_id: 2, plan_name: 'Pro', tier: 'low', amount_usd: 5, order_completed_at: '2026-11-01T00:00:00Z',
  eligible_at: '2026-12-01T00:00:00Z', status, void_reason: status === 'void' ? '退款' : '', statement_id: null, statement_period: '2026-12',
})

describe('CommissionsView', () => {
  beforeEach(() => {
    for (const m of [listCommissions, listDistributors, voidCommission, getSettings, getPlans, showError, showSuccess]) m.mockReset()
    listDistributors.mockResolvedValue({ items: [], total: 0 })
    listCommissions.mockResolvedValue({ items: [mk(1, 'pending'), mk(2, 'settled'), mk(3, 'void'), mk(4, 'billed')], total: 4, page: 1, page_size: 20, pages: 1 })
    getSettings.mockResolvedValue({ enabled: true, default_low_usd: 5, default_high_usd: 10, eligible_days: 30, plan_tiers: { '2': 'low' }, holidays: [], extra_workdays: [] })
    getPlans.mockResolvedValue({ data: [
      { id: 2, name: 'Pro', for_sale: true },
      { id: 3, name: 'Max', for_sale: true },
      { id: 4, name: 'Old', for_sale: false },
    ] })
  })

  it('F4: pending and billed rows have a void button; void rows show the reason', async () => {
    const w = mount(CommissionsView, { global: { stubs } })
    await flushPromises()
    const rows = w.findAll('[data-testid="commission-row"]')
    expect(rows).toHaveLength(4)
    expect(rows[3].find('[data-testid="void-btn"]').exists()).toBe(true)
    expect(rows[0].find('[data-testid="void-btn"]').exists()).toBe(true)
    expect(rows[1].find('[data-testid="void-btn"]').exists()).toBe(false)
    expect(rows[2].find('[data-testid="void-btn"]').exists()).toBe(false)
    expect(rows[2].text()).toContain('退款')
    expect(rows[0].text()).toContain('$5.00')
  })

  it('F4: informs (not warns) that for-sale plans without a tier earn no commission', async () => {
    const w = mount(CommissionsView, { global: { stubs } })
    await flushPromises()
    const warn = w.get('[data-testid="unmapped-warning"]')
    expect(warn.text()).toContain('admin.distribution.commissions.unmappedInfo')
    expect(warn.text()).toContain('Max')
    expect(warn.text()).not.toContain('Pro')
    expect(warn.text()).not.toContain('Old')
  })

  it('no warning when all for-sale plans are mapped', async () => {
    getSettings.mockResolvedValue({ enabled: true, default_low_usd: 5, default_high_usd: 10, eligible_days: 30, plan_tiers: { '2': 'low', '3': 'high' }, holidays: [], extra_workdays: [] })
    const w = mount(CommissionsView, { global: { stubs } })
    await flushPromises()
    expect(w.find('[data-testid="unmapped-warning"]').exists()).toBe(false)
  })

  it('labels first-order and renewal commissions', async () => {
    listCommissions.mockResolvedValue({
      items: [{ ...mk(1, 'pending'), kind: 'first' }, { ...mk(2, 'pending'), kind: 'renewal' }], total: 2, page: 1, page_size: 20, pages: 1,
    })
    const w = mount(CommissionsView, { global: { stubs } })
    await flushPromises()
    expect(w.findAll('[data-testid="commission-kind"]').map((n) => n.text())).toEqual(['distribution.kind.first', 'distribution.kind.renewal'])
  })

  it('requires a reason to void, then calls the API and reloads', async () => {
    voidCommission.mockResolvedValue({ id: 1, status: 'void' })
    const w = mount(CommissionsView, { global: { stubs } })
    await flushPromises()
    await w.get('[data-testid="void-btn"]').trigger('click')
    await w.get('[data-testid="void-submit"]').trigger('click')
    expect(voidCommission).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalled()
    await w.get('[data-testid="void-reason"]').setValue('  重复  ')
    await w.get('[data-testid="void-submit"]').trigger('click')
    await flushPromises()
    expect(voidCommission).toHaveBeenCalledWith(1, '重复')
    expect(listCommissions).toHaveBeenCalledTimes(2)
  })

  it('passes filters to the API', async () => {
    const w = mount(CommissionsView, { global: { stubs } })
    await flushPromises()
    await w.get('[data-testid="filter-status"]').setValue('pending')
    await flushPromises()
    expect(listCommissions).toHaveBeenLastCalledWith(expect.objectContaining({ status: 'pending', page: 1 }))
  })

  it('F4: voiding a billed commission maps NOT_VOIDABLE errors', async () => {
    voidCommission.mockRejectedValue({ status: 409, reason: 'DISTRIBUTOR_COMMISSION_NOT_VOIDABLE', message: 'no' })
    const w = mount(CommissionsView, { global: { stubs } })
    await flushPromises()
    await w.findAll('[data-testid="commission-row"]')[3].get('[data-testid="void-btn"]').trigger('click')
    await w.get('[data-testid="void-reason"]').setValue('退款')
    await w.get('[data-testid="void-submit"]').trigger('click')
    await flushPromises()
    expect(voidCommission).toHaveBeenCalledWith(4, '退款')
    expect(showError).toHaveBeenCalledWith('admin.distribution.errors.DISTRIBUTOR_COMMISSION_NOT_VOIDABLE')
  })
})
