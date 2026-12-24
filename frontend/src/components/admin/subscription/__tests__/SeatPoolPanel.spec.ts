import { describe, expect, it, vi, beforeEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import SeatPoolPanel from '../SeatPoolPanel.vue'
import ExpiringSubscriptionsView from '@/views/admin/ExpiringSubscriptionsView.vue'

const api = vi.hoisted(() => ({
  getSeatPool: vi.fn(),
  setSeatPoolMode: vi.fn(),
  setSeatPoolProvision: vi.fn(),
  moveToSeatPool: vi.fn(),
  getOpsOverview: vi.fn(),
  listExpiring: vi.fn(),
}))
const { showError, showSuccess } = vi.hoisted(() => ({ showError: vi.fn(), showSuccess: vi.fn() }))

vi.mock('@/api/admin/subscriptions', () => ({ subscriptionsAPI: api, default: api }))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showError, showSuccess }),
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
  AppLayout: { template: '<div><slot /></div>' },
  Pagination: true,
  LoadingSpinner: true,
  Icon: true,
}

function pool(over: Record<string, unknown> = {}) {
  return {
    mode: 'off',
    provision_enabled: false,
    can_change_mode: true,
    tiers: [
      { tier: 'standard', group_id: 1, group_name: 'Idle:Standard', problem: '', total: 3, available: 2 },
      { tier: 'premium', group_id: null, group_name: 'Idle:Premium', problem: 'missing', total: 0, available: 0 },
    ],
    accounts: [
      { id: 11, name: 'pool@x.com', tier: 'standard', notes: '', available: false, reason: 'no_proxy',
        usage_7d_percent: null, entered_at: null },
    ],
    ungrouped: [{ id: 7, name: 'javier', notes: 'n', available: true, reason: '' }],
    pending: [],
    records: [
      { id: 1, group_id: 9, group_name: 'Standard:a@x.com', tier: 'standard', status: 'dry_run', kind: 'reclaim', account_id: 5,
        account_name: 'old@x.com', allocated_account_id: null, allocated_account_name: '',
        subscription_expires_at: '2026-12-22T00:00:00Z', settled_at: null, created_at: '2026-12-22T00:10:00Z' },
    ],
    ...over,
  }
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
    api.getSeatPool.mockResolvedValue(pool())
  })

  it('offers the mode control to admins and read-only text to operators', async () => {
    const admin = await mountPanel()
    expect(admin.find('[data-testid="seat-mode-control"]').exists()).toBe(true)
    expect(admin.get('[data-testid="seat-mode-off"]').attributes('aria-pressed')).toBe('true')

    api.getSeatPool.mockResolvedValue(pool({ can_change_mode: false, mode: 'dry_run' }))
    const operator = await mountPanel()
    expect(operator.find('[data-testid="seat-mode-control"]').exists()).toBe(false)
    expect(operator.get('[data-testid="seat-mode-readonly"]').text()).toBe('admin.expiring.seatPool.mode.dry_run')
    expect(operator.find('[data-testid="seat-move"]').exists()).toBe(true)
  })

  it('shows tier counts, the idle group problem and why an account is unavailable', async () => {
    const wrapper = await mountPanel()
    const standard = wrapper.get('[data-testid="seat-tier-standard"]')
    expect(standard.get('[data-testid="seat-tier-total"]').text()).toBe('3')
    expect(standard.get('[data-testid="seat-tier-available"]').text()).toBe('2')
    expect(standard.find('[data-testid="seat-tier-problem"]').exists()).toBe(false)
    const warning = wrapper.get('[data-testid="seat-tier-premium"] [data-testid="seat-tier-problem"]')
    expect(warning.text()).toContain('tiers.problem.missing')
    expect(warning.text()).toContain('Idle:Premium')
    expect(wrapper.get('[data-testid="seat-accounts"]').text()).toContain('reasons.no_proxy')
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

  it('moves an ungrouped account only after confirmation, then refreshes', async () => {
    api.moveToSeatPool.mockResolvedValue({ account_id: 7, group_id: 1 })
    const wrapper = await mountPanel()
    const button = wrapper.get('[data-testid="seat-move"]')
    expect(button.attributes('disabled')).toBeDefined()

    await wrapper.get('[data-testid="seat-ungrouped"] select').setValue('premium')
    await button.trigger('click')
    expect(api.moveToSeatPool).not.toHaveBeenCalled()

    await wrapper.get('[data-testid="no"]').trigger('click')
    expect(api.moveToSeatPool).not.toHaveBeenCalled()

    api.getSeatPool.mockResolvedValue(pool({ ungrouped: [] }))
    await button.trigger('click')
    await wrapper.get('[data-testid="ok"]').trigger('click')
    await flushPromises()

    expect(api.moveToSeatPool).toHaveBeenCalledWith(7, 'premium')
    expect(api.getSeatPool).toHaveBeenCalledTimes(2)
    expect(wrapper.find('[data-testid="seat-move"]').exists()).toBe(false)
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

  it('keeps the rest of the page working when the seat pool fails to load', async () => {
    api.getSeatPool.mockRejectedValue({ message: 'boom' })
    api.getOpsOverview.mockResolvedValue({
      accounts: { total: 8, active: 6, error: 1, disabled: 1, idle_7d: 2, idle_ratio: 0.25 },
      expiring_soon: 2,
    })
    api.listExpiring.mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20, pages: 0 })
    const wrapper = mount(ExpiringSubscriptionsView, { global: { stubs } })
    await flushPromises()

    expect(wrapper.get('[data-testid="seat-load-error"]').text()).toContain('boom')
    expect(wrapper.find('[data-testid="card-accounts"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="expiring-empty"]').exists()).toBe(true)
    expect(showError).not.toHaveBeenCalled()

    api.getSeatPool.mockResolvedValue(pool())
    await wrapper.get('[data-testid="seat-load-error"] button').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="seat-load-error"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="seat-tier-standard"]').exists()).toBe(true)
  })
})
