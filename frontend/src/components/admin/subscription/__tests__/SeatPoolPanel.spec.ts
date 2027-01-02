import { describe, expect, it, vi, beforeEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import SeatPoolPanel from '../SeatPoolPanel.vue'

const api = vi.hoisted(() => ({
  getSeatPool: vi.fn(),
  setSeatPoolMode: vi.fn(),
  setSeatPoolProvision: vi.fn(),
  moveToSeatPool: vi.fn(),
  listIdleAccounts: vi.fn(),
}))
const { showError, showSuccess, showWarning } = vi.hoisted(() => ({ showError: vi.fn(), showSuccess: vi.fn(), showWarning: vi.fn() }))

vi.mock('@/api/admin/subscriptions', () => ({ subscriptionsAPI: api, default: api }))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showError, showSuccess, showWarning }),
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

const ConfirmDialog = {
  props: ['show', 'title', 'message'],
  emits: ['confirm', 'cancel'],
  template: `<div v-if="show">
    <p>{{ message }}</p>
    <button data-testid="ok" @click="$emit('confirm')" />
    <button data-testid="no" @click="$emit('cancel')" />
  </div>`,
}
const stubs = {
  ConfirmDialog,
  Pagination: { props: ['page', 'total', 'pageSize'], emits: ['update:page', 'update:pageSize'], template: '<button data-testid="next" @click="$emit(\'update:page\', page + 1)" />' },
  LoadingSpinner: true,
  Icon: true,
}

function pool(over: Record<string, unknown> = {}) {
  return {
    mode: 'off',
    provision_enabled: false,
    can_change_mode: true,
    summary: { total: 9, in_use: 5, expired: 2, available: 2, unavailable: 1, ungrouped: 1 },
    tiers: [
      { tier: 'standard', group_id: 1, group_name: 'Idle:Standard', problem: '', total: 3, available: 2 },
      { tier: 'premium', group_id: null, group_name: 'Idle:Premium', problem: 'missing', total: 0, available: 0 },
    ],
    pending: [],
    records: [
      { id: 1, group_id: 9, group_name: 'Standard:a@x.com', tier: 'standard', status: 'dry_run', kind: 'reclaim', account_id: 5,
        account_name: 'old@x.com', allocated_account_id: null, allocated_account_name: '',
        subscription_expires_at: '2026-12-22T00:00:00Z', settled_at: null, created_at: '2026-12-22T00:10:00Z' },
    ],
    ...over,
  }
}

const available = { id: 11, name: 'pool@x.com', tier: 'standard', state: 'available', notes: '', reason: '',
  usage_7d_percent: 12.34, entered_at: null }
const broken = { ...available, id: 12, name: 'broken@x.com', state: 'unavailable', reason: 'no_proxy', usage_7d_percent: null }
const free = { ...available, id: 7, name: 'javier', tier: '', state: 'ungrouped', notes: 'n', usage_7d_percent: null }

function idle(items: unknown[], total = items.length) {
  return { items, total, page: 1, page_size: 20, pages: 1 }
}

async function mountPanel() {
  const wrapper = mount(SeatPoolPanel, { global: { stubs } })
  await flushPromises()
  return wrapper
}

describe('SeatPoolPanel', () => {
  beforeEach(() => {
    Object.values(api).forEach((fn) => fn.mockReset())
    showError.mockReset()
    showSuccess.mockReset()
    showWarning.mockReset()
    api.getSeatPool.mockResolvedValue(pool())
    api.listIdleAccounts.mockResolvedValue(idle([available]))
  })

  it('offers the mode control to admins and read-only text to operators', async () => {
    const admin = await mountPanel()
    expect(admin.find('[data-testid="seat-mode-control"]').exists()).toBe(true)
    expect(admin.get('[data-testid="seat-mode-off"]').attributes('aria-pressed')).toBe('true')

    api.getSeatPool.mockResolvedValue(pool({ can_change_mode: false, mode: 'dry_run' }))
    const operator = await mountPanel()
    expect(operator.find('[data-testid="seat-mode-control"]').exists()).toBe(false)
    expect(operator.get('[data-testid="seat-mode-readonly"]').text()).toBe('admin.expiring.seatPool.mode.dry_run')
  })

  it('shows tier counts, and the idle group problem', async () => {
    const wrapper = await mountPanel()
    const standard = wrapper.get('[data-testid="seat-tier-standard"]')
    expect(standard.get('[data-testid="seat-tier-total"]').text()).toBe('3')
    expect(standard.get('[data-testid="seat-tier-available"]').text()).toBe('2')
    expect(standard.find('[data-testid="seat-tier-problem"]').exists()).toBe(false)
    const warning = wrapper.get('[data-testid="seat-tier-premium"] [data-testid="seat-tier-problem"]')
    expect(warning.text()).toContain('tiers.problem.missing')
    expect(warning.text()).toContain('Idle:Premium')
  })

  it('highlights the pending list only when it is non-empty', async () => {
    const empty = await mountPanel()
    expect(empty.get('[data-testid="seat-pending"]').classes()).not.toContain('border-red-300')

    api.getSeatPool.mockResolvedValue(pool({
      pending: [{ group_id: 9, group_name: 'Standard x 2:a@x.com', user_id: 1, user_email: 'a@x.com',
        tier: 'standard', kind: 'reclaim', missing: 2, waiting_since: new Date(Date.now() - 3 * 3600_000).toISOString() }],
    }))
    const wrapper = await mountPanel()
    const pending = wrapper.get('[data-testid="seat-pending"]')
    expect(pending.classes()).toContain('border-red-300')
    expect(pending.text()).toContain('a@x.com')
    expect(pending.text()).toContain('"hours":3')
  })

  it('labels dry-run records', async () => {
    const wrapper = await mountPanel()
    expect(wrapper.get('[data-testid="seat-record"]').text()).toContain('admin.expiring.seatPool.status.dry_run')
  })

  it('summarises the pool and warns when nothing can be allocated', async () => {
    const wrapper = await mountPanel()
    expect(wrapper.get('[data-testid="seat-summary-total"]').text()).toContain('9')
    expect(wrapper.get('[data-testid="seat-summary-inUse"]').text()).toContain('"count":2')
    expect(wrapper.get('[data-testid="seat-summary-idle"]').text()).toContain('"available":2,"unavailable":1,"ungrouped":1')
    expect(wrapper.find('[data-testid="seat-no-stock"]').exists()).toBe(false)

    api.getSeatPool.mockResolvedValue(pool({
      summary: { total: 5, in_use: 5, expired: 0, available: 0, unavailable: 0, ungrouped: 0 },
    }))
    const empty = await mountPanel()
    expect(empty.find('[data-testid="seat-no-stock"]').exists()).toBe(true)
  })

  it('lists allocatable accounts first and pages, filters and searches on the server', async () => {
    api.listIdleAccounts.mockResolvedValue(idle([available], 45))
    const wrapper = await mountPanel()
    expect(api.listIdleAccounts).toHaveBeenLastCalledWith({ page: 1, page_size: 20, state: 'available', tier: undefined, search: undefined })
    expect(wrapper.get('[data-testid="seat-account-row"]').text()).toContain('12.3%')

    await wrapper.get('[data-testid="next"]').trigger('click')
    await flushPromises()
    expect(api.listIdleAccounts).toHaveBeenLastCalledWith(expect.objectContaining({ page: 2 }))

    await wrapper.get('[data-testid="seat-tier-filter"]').setValue('premium')
    await flushPromises()
    expect(api.listIdleAccounts).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1, tier: 'premium' }))

    api.listIdleAccounts.mockResolvedValue(idle([broken]))
    await wrapper.get('[data-testid="seat-tab-unavailable"]').trigger('click')
    await flushPromises()
    expect(api.listIdleAccounts).toHaveBeenLastCalledWith(expect.objectContaining({ state: 'unavailable', tier: 'premium' }))
    expect(wrapper.get('[data-testid="seat-account-row"]').text()).toContain('reasons.no_proxy')

    vi.useFakeTimers()
    await wrapper.get('input[type="text"]').setValue(' bro ')
    vi.advanceTimersByTime(400)
    vi.useRealTimers()
    await flushPromises()
    expect(api.listIdleAccounts).toHaveBeenLastCalledWith(expect.objectContaining({ search: 'bro' }))

    await wrapper.get('[data-testid="seat-tab-ungrouped"]').trigger('click')
    await flushPromises()
    expect(api.listIdleAccounts).toHaveBeenLastCalledWith(expect.objectContaining({ state: 'ungrouped', tier: undefined }))
    expect(wrapper.find('[data-testid="seat-tier-filter"]').exists()).toBe(false)
  })

  it('ignores a slower response from a previous filter', async () => {
    let finishOld: (value: unknown) => void = () => {}
    api.listIdleAccounts.mockReturnValueOnce(new Promise((resolve) => { finishOld = resolve }))
    const wrapper = await mountPanel()
    api.listIdleAccounts.mockResolvedValue(idle([broken]))
    await wrapper.get('[data-testid="seat-tab-unavailable"]').trigger('click')
    await flushPromises()
    finishOld(idle([available]))
    await flushPromises()
    expect(wrapper.get('[data-testid="seat-account-row"]').text()).toContain('broken@x.com')
  })

  it('goes back to the last page when the current one no longer exists', async () => {
    api.listIdleAccounts.mockResolvedValue(idle([available], 21))
    const wrapper = await mountPanel()
    api.listIdleAccounts.mockImplementation(async ({ page }: { page: number }) => idle(page > 1 ? [] : [available], 20))
    await wrapper.get('[data-testid="next"]').trigger('click')
    await flushPromises()
    expect(api.listIdleAccounts).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1 }))
    expect(wrapper.findAll('[data-testid="seat-account-row"]')).toHaveLength(1)
  })

  it('moves an ungrouped account only after confirmation, then refreshes list and overview', async () => {
    api.moveToSeatPool.mockResolvedValue({ account_id: 7, group_id: 1, assigned: [], review: [] })
    api.listIdleAccounts.mockResolvedValue(idle([free]))
    const wrapper = await mountPanel()
    const button = wrapper.get('[data-testid="seat-move"]')
    expect(button.attributes('disabled')).toBeDefined()

    await wrapper.get('[data-testid="seat-move-tier"]').setValue('premium')
    await button.trigger('click')
    await wrapper.get('[data-testid="no"]').trigger('click')
    expect(api.moveToSeatPool).not.toHaveBeenCalled()

    api.listIdleAccounts.mockResolvedValue(idle([]))
    await button.trigger('click')
    await wrapper.get('[data-testid="ok"]').trigger('click')
    await flushPromises()

    expect(api.moveToSeatPool).toHaveBeenCalledWith(7, 'premium')
    expect(api.getSeatPool).toHaveBeenCalledTimes(2)
    expect(wrapper.find('[data-testid="seat-list-empty"]').exists()).toBe(true)
    expect(showSuccess).toHaveBeenCalledWith('admin.expiring.seatPool.ungrouped.moved')
    expect(showWarning).not.toHaveBeenCalled()
  })

  it('names the customers who received accounts and the paid ones needing review', async () => {
    api.moveToSeatPool.mockResolvedValue({
      account_id: 7,
      group_id: 1,
      assigned: [
        { group_id: 3, group_name: 'Standard:a@x.com', user_email: 'a@x.com', accounts: 1 },
        { group_id: 4, group_name: 'Standard x 2:b@x.com', user_email: 'b@x.com', accounts: 2 },
      ],
      review: [{ subscription_id: 9, user_id: 5, user_email: 'c@x.com', group_name: 'Standard', review: 'existing_seat' }],
    })
    api.listIdleAccounts.mockResolvedValue(idle([free]))
    const wrapper = await mountPanel()
    await wrapper.get('[data-testid="seat-move-tier"]').setValue('standard')
    await wrapper.get('[data-testid="seat-move"]').trigger('click')
    await wrapper.get('[data-testid="ok"]').trigger('click')
    await flushPromises()

    const assigned = showSuccess.mock.calls[0][0]
    expect(assigned).toContain('ungrouped.movedAssigned')
    expect(assigned).toContain('a@x.com × 1')
    expect(assigned).toContain('b@x.com × 2')
    const review = showWarning.mock.calls[0][0]
    expect(review).toContain('ungrouped.needsReview')
    expect(review).toContain('c@x.com')
    expect(review).toContain('ungrouped.review.existing_seat')
  })

  it('confirms before switching to on; cancel leaves the mode unchanged', async () => {
    api.setSeatPoolMode.mockResolvedValue({ mode: 'on' })
    const wrapper = await mountPanel()

    await wrapper.get('[data-testid="seat-mode-on"]').trigger('click')
    expect(wrapper.text()).toContain('mode.confirmMessage')
    await wrapper.get('[data-testid="no"]').trigger('click')
    expect(api.setSeatPoolMode).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="seat-mode-off"]').attributes('aria-pressed')).toBe('true')

    api.getSeatPool.mockResolvedValue(pool({ mode: 'on' }))
    await wrapper.get('[data-testid="seat-mode-on"]').trigger('click')
    await wrapper.get('[data-testid="ok"]').trigger('click')
    await flushPromises()
    expect(api.setSeatPoolMode).toHaveBeenCalledWith('on')
    expect(wrapper.get('[data-testid="seat-mode-on"]').attributes('aria-pressed')).toBe('true')
  })

  it('switches to dry run without confirmation and keeps the mode when saving fails', async () => {
    api.setSeatPoolMode.mockRejectedValue({ message: 'forbidden' })
    const wrapper = await mountPanel()
    await wrapper.get('[data-testid="seat-mode-dry_run"]').trigger('click')
    await flushPromises()

    expect(api.setSeatPoolMode).toHaveBeenCalledWith('dry_run')
    expect(showError).toHaveBeenCalledWith('forbidden')
    expect(wrapper.get('[data-testid="seat-mode-off"]').attributes('aria-pressed')).toBe('true')
  })

  it('confirms before turning provisioning on, not before turning it off', async () => {
    api.setSeatPoolProvision.mockImplementation(async (enabled: boolean) => ({ enabled }))
    const wrapper = await mountPanel()

    await wrapper.get('[data-testid="seat-provision-on"]').trigger('click')
    expect(wrapper.text()).toContain('provision.confirmMessage')
    await wrapper.get('[data-testid="no"]').trigger('click')
    expect(api.setSeatPoolProvision).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="seat-provision-off"]').attributes('aria-pressed')).toBe('true')

    api.getSeatPool.mockResolvedValue(pool({ provision_enabled: true }))
    await wrapper.get('[data-testid="seat-provision-on"]').trigger('click')
    await wrapper.get('[data-testid="ok"]').trigger('click')
    await flushPromises()
    expect(api.setSeatPoolProvision).toHaveBeenLastCalledWith(true)
    expect(wrapper.get('[data-testid="seat-provision-on"]').attributes('aria-pressed')).toBe('true')

    api.getSeatPool.mockResolvedValue(pool())
    await wrapper.get('[data-testid="seat-provision-off"]').trigger('click')
    expect(wrapper.find('[data-testid="ok"]').exists()).toBe(false)
    await flushPromises()
    expect(api.setSeatPoolProvision).toHaveBeenLastCalledWith(false)
    expect(api.setSeatPoolMode).not.toHaveBeenCalled()
  })

  it('shows provisioning as read-only text to operators', async () => {
    api.getSeatPool.mockResolvedValue(pool({ can_change_mode: false, provision_enabled: true }))
    const wrapper = await mountPanel()
    expect(wrapper.find('[data-testid="seat-provision-control"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="seat-provision-readonly"]').text()).toBe('admin.expiring.seatPool.provision.on')
  })

  it('distinguishes new setups from renewals and reclaims', async () => {
    const pending = { group_id: 9, group_name: 'Standard:n@x.com', user_id: 1, user_email: 'n@x.com', tier: 'standard',
      missing: 1, waiting_since: '2026-12-22T00:00:00Z' }
    const provision = { id: 2, group_id: 9, group_name: 'Standard:n@x.com', tier: 'standard', status: 'open',
      kind: 'provision', account_id: null, account_name: '', allocated_account_id: null, allocated_account_name: '',
      subscription_expires_at: null, settled_at: null, created_at: '2026-12-22T00:10:00Z' }
    api.getSeatPool.mockResolvedValue(pool({
      pending: [{ ...pending, kind: 'provision' }, { ...pending, group_id: 8, kind: 'reclaim' }],
      records: [provision, { ...provision, id: 3, kind: 'reclaim', account_id: 5,
        subscription_expires_at: '2026-12-22T00:00:00Z' }],
    }))
    const wrapper = await mountPanel()

    expect(wrapper.findAll('[data-testid="seat-pending-kind"]').map((n) => n.text())).toEqual([
      'admin.expiring.seatPool.kinds.provision',
      'admin.expiring.seatPool.kinds.renewal',
    ])
    expect(wrapper.get('[data-testid="seat-pending"]').classes()).toContain('border-red-300')
    expect(wrapper.findAll('[data-testid="seat-record-kind"]').map((n) => n.text())).toEqual([
      'admin.expiring.seatPool.kinds.provision',
      'admin.expiring.seatPool.kinds.reclaim',
    ])
    const [first, second] = wrapper.findAll('[data-testid="seat-record"]')
    expect(first.text()).toContain('admin.expiring.seatPool.provisionOpen')
    expect(first.text()).not.toContain('seatPool.status.open')
    const cells = first.findAll('td').map((n) => n.text())
    expect(cells.slice(-3)).toEqual(['-', '-', '-'])
    expect(second.text()).toContain('admin.expiring.seatPool.status.open')
    expect(second.text()).toContain('#5')
  })

  it('shows load errors in place and recovers on retry', async () => {
    api.getSeatPool.mockRejectedValue({ message: 'boom' })
    api.listIdleAccounts.mockRejectedValue({ message: 'list down' })
    const wrapper = await mountPanel()
    expect(wrapper.get('[data-testid="seat-load-error"]').text()).toContain('boom')
    expect(showError).not.toHaveBeenCalled()

    api.getSeatPool.mockResolvedValue(pool())
    await wrapper.get('[data-testid="seat-load-error"] button').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="seat-load-error"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="seat-list-error"]').text()).toContain('list down')

    api.listIdleAccounts.mockResolvedValue(idle([available]))
    await wrapper.get('[data-testid="seat-list-error"] button').trigger('click')
    await flushPromises()
    expect(wrapper.findAll('[data-testid="seat-account-row"]')).toHaveLength(1)
  })
})
