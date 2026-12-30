import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import DistributorCenterView from '../DistributorCenterView.vue'

const { getOverview, listCommissions, listStatements, getStatement, listChildren, createChild, updateChild, showSuccess, showError } = vi.hoisted(() => ({
  listChildren: vi.fn(),
  createChild: vi.fn(),
  updateChild: vi.fn(),
  getOverview: vi.fn(),
  listCommissions: vi.fn(),
  listStatements: vi.fn(),
  getStatement: vi.fn(),
  showSuccess: vi.fn(),
  showError: vi.fn(),
}))

vi.mock('@/api/distributor', () => ({
  distributorAPI: { getOverview, listCommissions, listStatements, getStatement, listChildren, createChild, updateChild },
  default: { getOverview, listCommissions, listStatements, getStatement, listChildren, createChild, updateChild },
}))

const sales = vi.hoisted(() => ({
  listReviews: vi.fn(),
  listCustomers: vi.fn(),
  getOwnerOptions: vi.fn(),
  getContact: vi.fn(),
  getPendingCount: vi.fn(),
}))
vi.mock('@/api/sales', () => ({ salesAPI: sales }))

vi.mock('@/stores/salesBadge', () => ({
  useSalesBadgeStore: () => ({ loadDistributor: vi.fn() }),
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
  BaseDialog: { props: ['show', 'title'], template: '<div v-if="show" data-testid="dialog"><slot /><slot name="footer" /></div>' },
  ConfirmDialog: {
    props: ['show', 'title', 'message'],
    emits: ['confirm', 'cancel'],
    template: '<div v-if="show" data-testid="confirm-dialog">{{ message }}<button data-testid="confirm-ok" @click="$emit(\'confirm\')" /><button data-testid="confirm-cancel" @click="$emit(\'cancel\')" /></div>',
  },
}

const overview = {
  is_distributor: true, status: 'active', aff_code: 'ABC123', invitee_count: 7, converted_count: 3,
  pending_usd: 11.5, unpaid_usd: 22.25, paid_usd: 33, low_usd: 5, high_usd: 10, eligible_days: 30,
}
const page = (items: unknown[]) => ({ items, total: items.length, page: 1, page_size: 20, pages: 1 })

describe('DistributorCenterView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    sales.listReviews.mockResolvedValue(page([]))
    sales.listCustomers.mockResolvedValue(page([]))
    sales.getOwnerOptions.mockResolvedValue([])
    sales.getContact.mockResolvedValue({ wechat: '', wechat_qr: '' })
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

const child = {
  user_id: 21, email: 'kid@x.com', display_name: '小二', status: 'active', suspended_by_admin: false,
  low_amount_usd: 4, high_amount_usd: 12, effective_low_usd: 4, effective_high_usd: 10, aff_code: 'KID',
  invitee_count: 2, converted_count: 1, parent_income_usd: 6, created_at: '2026-12-01T00:00:00Z',
}
const parent = { ...overview, level: 1, can_manage_children: true }

describe('DistributorCenterView sub-distributors', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getOverview.mockResolvedValue(parent)
    listCommissions.mockResolvedValue(page([]))
    listStatements.mockResolvedValue(page([]))
    listChildren.mockResolvedValue(page([child]))
  })

  async function mountView() {
    const w = mount(DistributorCenterView, { global: { stubs } })
    await flushPromises()
    return w
  }
  const toggle = (w: Awaited<ReturnType<typeof mountView>>) => w.get('[data-testid="child-toggle"]')

  it('shows the section and effective amounts for an active level-1', async () => {
    const w = await mountView()
    expect(w.find('[data-testid="children-section"]').exists()).toBe(true)
    expect(w.get('[data-testid="child-amounts"]').text()).toBe('$4.00 / $10.00')
    expect(w.text()).toContain('$6.00')
  })

  it('hides the section for level 2', async () => {
    getOverview.mockResolvedValue({ ...overview, level: 2, can_manage_children: false, status: 'suspended' })
    const w = await mountView()
    expect(w.find('[data-testid="children-section"]').exists()).toBe(false)
    expect(listChildren).not.toHaveBeenCalled()
  })

  it('is read-only for a suspended level-1', async () => {
    getOverview.mockResolvedValue({ ...overview, level: 1, can_manage_children: false, status: 'suspended' })
    const w = await mountView()
    expect(w.find('[data-testid="children-readonly"]').exists()).toBe(true)
    for (const id of ['child-add', 'child-edit', 'child-toggle']) {
      expect(w.get(`[data-testid="${id}"]`).attributes('disabled')).toBeDefined()
    }
  })

  it('locks the toggle when an administrator turned it off', async () => {
    listChildren.mockResolvedValue(page([{ ...child, status: 'suspended', suspended_by_admin: true }]))
    const w = await mountView()
    expect(toggle(w).attributes('disabled')).toBeDefined()
    expect(w.find('[data-testid="child-admin-locked"]').exists()).toBe(true)
    await toggle(w).trigger('click')
    expect(updateChild).not.toHaveBeenCalled()
  })

  it('confirms before turning off; cancel sends nothing', async () => {
    updateChild.mockResolvedValue({ ...child, status: 'suspended' })
    const w = await mountView()
    await toggle(w).trigger('click')
    await w.get('[data-testid="confirm-cancel"]').trigger('click')
    expect(updateChild).not.toHaveBeenCalled()
    expect(toggle(w).attributes('aria-checked')).toBe('true')
    await toggle(w).trigger('click')
    await w.get('[data-testid="confirm-ok"]').trigger('click')
    await flushPromises()
    expect(updateChild).toHaveBeenCalledWith(21, { status: 'suspended' })
    expect(toggle(w).attributes('aria-checked')).toBe('false')
  })

  it('turns on without confirmation and ignores a double click', async () => {
    listChildren.mockResolvedValue(page([{ ...child, status: 'suspended' }]))
    let resolve: (v: unknown) => void = () => {}
    updateChild.mockReturnValue(new Promise((r) => { resolve = r }))
    const w = await mountView()
    await toggle(w).trigger('click')
    await toggle(w).trigger('click')
    expect(w.find('[data-testid="confirm-dialog"]').exists()).toBe(false)
    expect(updateChild).toHaveBeenCalledTimes(1)
    expect(toggle(w).attributes('aria-checked')).toBe('false')
    resolve(child)
    await flushPromises()
    expect(toggle(w).attributes('aria-checked')).toBe('true')
  })

  it('keeps the old state and reports the mapped error when toggling fails', async () => {
    listChildren.mockResolvedValue(page([{ ...child, status: 'suspended' }]))
    updateChild.mockRejectedValue({ status: 409, reason: 'DISTRIBUTOR_LOCKED_BY_ADMIN', message: 'raw' })
    const w = await mountView()
    await toggle(w).trigger('click')
    await flushPromises()
    expect(toggle(w).attributes('aria-checked')).toBe('false')
    expect(showError).toHaveBeenCalledWith(expect.stringContaining('distribution.errors.DISTRIBUTOR_LOCKED_BY_ADMIN'))
    expect(listChildren).toHaveBeenCalledTimes(2)
  })

  it('validates, previews the split and creates', async () => {
    createChild.mockResolvedValue(child)
    const w = await mountView()
    await w.get('[data-testid="child-add"]').trigger('click')
    const form = w.get('#child-distributor-form')
    await form.trigger('submit')
    expect(w.find('[data-testid="child-email-error"]').exists()).toBe(true)
    expect(w.get('[data-testid="child-low-error"]').text()).toContain('amountRequired')
    await w.get('[data-testid="child-email"]').setValue(' kid@x.com ')
    for (const bad of ['5.5', '-1', '1.234']) {
      await w.get('[data-testid="child-low"]').setValue(bad)
      await form.trigger('submit')
      expect(w.get('[data-testid="child-low-error"]').text()).toContain('amountInvalid')
    }
    expect(createChild).not.toHaveBeenCalled()
    await w.get('[data-testid="child-low"]').setValue('1.1')
    await w.get('[data-testid="child-high"]').setValue('10')
    expect(w.get('[data-testid="split-low"]').text()).toContain('{"mine":"$3.90","theirs":"$1.10"}')
    expect(w.get('[data-testid="split-high"]').text()).toContain('{"mine":"$0.00","theirs":"$10.00"}')
    await form.trigger('submit')
    await flushPromises()
    expect(createChild).toHaveBeenCalledWith({ email: 'kid@x.com', display_name: '', low_amount_usd: 1.1, high_amount_usd: 10 })
    expect(w.find('[data-testid="dialog"]').exists()).toBe(false)
  })

  it('edit sends only changed amounts', async () => {
    updateChild.mockResolvedValue(child)
    const w = await mountView()
    await w.get('[data-testid="child-edit"]').trigger('click')
    await w.get('[data-testid="child-low"]').setValue('3')
    await w.get('#child-distributor-form').trigger('submit')
    await flushPromises()
    expect(updateChild).toHaveBeenCalledWith(21, { display_name: '小二', low_amount_usd: 3 })
  })

  it('labels parent-share commissions', async () => {
    listCommissions.mockResolvedValue(page([
      { id: 1, invitee_email: 'a@x.com', plan_name: 'Pro', tier: 'low', amount_usd: 1, status: 'pending',
        order_completed_at: '2026-11-01T00:00:00Z', eligible_at: '2026-12-01T00:00:00Z', role: 'parent', source_distributor_name: '小二' },
      { id: 2, invitee_email: 'b@x.com', plan_name: 'Pro', tier: 'low', amount_usd: 5, status: 'pending',
        order_completed_at: '2026-11-01T00:00:00Z', eligible_at: '2026-12-01T00:00:00Z', role: 'direct', source_distributor_name: '' },
    ]))
    const w = await mountView()
    const tags = w.findAll('[data-testid="role-parent"]')
    expect(tags).toHaveLength(1)
    expect(tags[0].text()).toContain('distribution.parentShare:{"name":"小二"}')
  })
})

describe('DistributorCenterView renewal commission', () => {
  const rule = (mode: 'none' | 'fixed' | 'percent', low: number | null = null, high: number | null = null, percent: number | null = null) =>
    ({ mode, low_usd: low, high_usd: high, percent })
  const tenPercent = rule('percent', null, null, 10)

  beforeEach(() => {
    vi.clearAllMocks()
    getOverview.mockResolvedValue({ ...parent, renewal: tenPercent, renewal_count: 4 })
    listCommissions.mockResolvedValue(page([]))
    listStatements.mockResolvedValue(page([]))
    listChildren.mockResolvedValue(page([child]))
    createChild.mockResolvedValue(child)
    updateChild.mockResolvedValue(child)
  })

  async function openForm(testid: 'child-add' | 'child-edit') {
    const w = mount(DistributorCenterView, { global: { stubs } })
    await flushPromises()
    await w.get(`[data-testid="${testid}"]`).trigger('click')
    return w
  }
  async function submit(w: Awaited<ReturnType<typeof openForm>>) {
    await w.get('#child-distributor-form').trigger('submit')
    await flushPromises()
  }

  it('shows own rule, renewal count, child rule and kind tags', async () => {
    listCommissions.mockResolvedValue(page([
      { id: 1, invitee_email: 'a@x.com', plan_name: 'Pro', tier: 'low', amount_usd: 1, status: 'pending', kind: 'renewal',
        order_completed_at: '2026-11-01T00:00:00Z', eligible_at: '2026-12-01T00:00:00Z' },
    ]))
    const w = mount(DistributorCenterView, { global: { stubs } })
    await flushPromises()
    expect(w.get('[data-testid="banner-renewal"]').text()).toContain('distribution.center.renewalPercent')
    expect(w.get('[data-testid="renewal-count"]').text()).toContain('4')
    expect(w.get('[data-testid="child-renewal"]').text()).toBe('distribution.renewal.summary.none')
    expect(w.get('[data-testid="commission-kind"]').text()).toBe('distribution.kind.renewal')
  })

  it('creates with a renewal rule and enforces the parent cap', async () => {
    const w = await openForm('child-add')
    await w.get('[data-testid="child-email"]').setValue('kid@x.com')
    await w.get('[data-testid="child-low"]').setValue('1')
    await w.get('[data-testid="child-high"]').setValue('2')
    await w.get('[data-testid="renewal-mode"]').setValue('percent')
    await w.get('[data-testid="renewal-percent"]').setValue('10.01')
    await submit(w)
    expect(w.get('[data-testid="renewal-error"]').text()).toContain('distribution.renewal.exceeded')
    expect(createChild).not.toHaveBeenCalled()
    await w.get('[data-testid="renewal-percent"]').setValue('6')
    await submit(w)
    expect(createChild).toHaveBeenCalledWith({
      email: 'kid@x.com', display_name: '', low_amount_usd: 1, high_amount_usd: 2, renewal: rule('percent', null, null, 6),
    })
  })

  it('edit omits an untouched rule even when it now exceeds the parent', async () => {
    listChildren.mockResolvedValue(page([{ ...child, renewal: rule('percent', null, null, 20) }]))
    const w = await openForm('child-edit')
    await submit(w)
    expect(updateChild).toHaveBeenCalledWith(21, { display_name: '小二' })
  })

  it('edit submits a changed rule, including switching it off', async () => {
    listChildren.mockResolvedValue(page([{ ...child, renewal: rule('percent', null, null, 6) }]))
    const w = await openForm('child-edit')
    await w.get('[data-testid="renewal-mode"]').setValue('none')
    await submit(w)
    expect(updateChild).toHaveBeenCalledWith(21, { display_name: '小二', renewal: rule('none') })
  })

  it('disables the rule when level 1 has no renewal commission', async () => {
    getOverview.mockResolvedValue({ ...parent, renewal: rule('none') })
    const w = await openForm('child-edit')
    expect(w.get('[data-testid="renewal-mode"]').attributes('disabled')).toBeDefined()
    expect(w.get('[data-testid="renewal-disabled"]').text()).toBe('distribution.renewal.notGranted')
    await submit(w)
    expect(updateChild).toHaveBeenCalledWith(21, { display_name: '小二' })
  })
})

describe('DistributorCenterView sales sections', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    listCommissions.mockResolvedValue(page([]))
    listStatements.mockResolvedValue(page([]))
    listChildren.mockResolvedValue(page([]))
    sales.listReviews.mockResolvedValue(page([]))
    sales.listCustomers.mockResolvedValue(page([]))
    sales.getOwnerOptions.mockResolvedValue([])
    sales.getContact.mockResolvedValue({ wechat: '', wechat_qr: '' })
  })

  async function render(extra: Record<string, unknown>) {
    getOverview.mockResolvedValue({ ...overview, ...extra })
    const w = mount(DistributorCenterView, { global: { stubs } })
    await flushPromises()
    return w
  }

  it('gives level 1 reviews, customers and contact', async () => {
    const w = await render({ level: 1 })
    expect(w.find('[data-testid="review-list"]').exists()).toBe(true)
    expect(w.find('[data-testid="customer-list"]').exists()).toBe(true)
    expect(w.find('[data-testid="my-contact"]').exists()).toBe(true)
  })

  it('gives level 2 a read-only customer list only', async () => {
    sales.listCustomers.mockResolvedValue(page([{
      user_id: 3, email: 'c@example.com', email_masked: false, wechat: '', status: 'active', registered_at: '2026-12-01T00:00:00Z',
      owner_id: 9, owner_name: 'me', manager_id: 8, manager_name: 'boss', can_change_owner: true, paid_orders: 0,
      paid_total_hkd: 0, last_paid_at: null, subscriptions: [],
    }]))
    const w = await render({ level: 2 })
    expect(w.find('[data-testid="customer-row-3"]').exists()).toBe(true)
    expect(w.find('[data-testid="change-owner"]').exists()).toBe(false)
    expect(w.find('[data-testid="review-list"]').exists()).toBe(false)
    expect(w.find('[data-testid="my-contact"]').exists()).toBe(false)
    expect(sales.listReviews).not.toHaveBeenCalled()
    expect(sales.getOwnerOptions).not.toHaveBeenCalled()
    expect(sales.getContact).not.toHaveBeenCalled()
  })

  it('shows no sales sections to a suspended distributor', async () => {
    const w = await render({ level: 1, status: 'suspended' })
    expect(w.find('[data-testid="customer-list"]').exists()).toBe(false)
    expect(sales.listCustomers).not.toHaveBeenCalled()
  })
})
