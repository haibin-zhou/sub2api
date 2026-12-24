import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import DistributorsView from '../DistributorsView.vue'

const { listDistributors, bindInvitee, update, setStatus, certify, listUsers, showError, showSuccess } = vi.hoisted(() => ({
  listDistributors: vi.fn(),
  bindInvitee: vi.fn(),
  update: vi.fn(),
  setStatus: vi.fn(),
  certify: vi.fn(),
  listUsers: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
}))

vi.mock('@/api/admin/distributors', () => ({
  distributorsAdminAPI: { listDistributors, bindInvitee, update, setStatus, certify },
  default: { listDistributors, bindInvitee, update, setStatus, certify },
}))
vi.mock('@/api/admin/users', () => ({ list: listUsers, default: { list: listUsers } }))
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

const row = {
  user_id: 7, email: 'dist@x.com', username: 'd', status: 'active', kind: 'blogger', display_name: '小博',
  notes: '', low_amount_usd: null, high_amount_usd: 12, effective_low_usd: 5, effective_high_usd: 12,
  aff_code: 'CODE1', invitee_count: 3, converted_count: 2, pending_usd: 5, unpaid_usd: 15, paid_usd: 10,
  certified_at: '2026-12-01T00:00:00Z',
}

describe('DistributorsView', () => {
  beforeEach(() => {
    for (const m of [listDistributors, bindInvitee, update, setStatus, certify, listUsers, showError, showSuccess]) m.mockReset()
    listDistributors.mockResolvedValue({ items: [row], total: 1, page: 1, page_size: 20, pages: 1 })
  })

  it('renders rows with default-marked amounts and money', async () => {
    const w = mount(DistributorsView, { global: { stubs } })
    await flushPromises()
    const tr = w.get('[data-testid="distributor-row"]')
    expect(tr.text()).toContain('dist@x.com')
    expect(tr.text()).toContain('admin.distribution.kind.blogger')
    expect(tr.text()).toContain('$5.00') // effective low (default)
    expect(tr.text()).toContain('$12.00')
    expect(tr.find('[data-testid="low-default"]').exists()).toBe(true)
    expect(tr.find('[data-testid="high-default"]').exists()).toBe(false)
    expect(tr.text()).toContain('$15.00')
  })

  it('copies the invite link with the aff code', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const w = mount(DistributorsView, { global: { stubs } })
    await flushPromises()
    await w.get('[data-testid="copy-link"]').trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith(`${location.origin}/register?aff=CODE1`)
    expect(showSuccess).toHaveBeenCalled()
  })

  it('shows the Chinese-key hint when bind fails with INVITEE_HAS_ORDERS', async () => {
    listUsers.mockResolvedValue({ items: [{ id: 99, email: 'inv@x.com', username: '' }] })
    bindInvitee.mockRejectedValue({ status: 409, reason: 'DISTRIBUTOR_INVITEE_HAS_ORDERS', message: 'raw' })
    const w = mount(DistributorsView, { global: { stubs } })
    await flushPromises()
    await w.get('[data-testid="bind-btn"]').trigger('click')
    await w.get('[data-testid="user-picker-input"]').setValue('inv')
    await w.get('[data-testid="user-picker-search"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="user-picker-option"]').trigger('click')
    await w.get('[data-testid="bind-submit"]').trigger('click')
    await flushPromises()
    expect(bindInvitee).toHaveBeenCalledWith(7, 99)
    expect(showError).toHaveBeenCalledWith('admin.distribution.distributors.bindHasOrders')
  })

  it('confirms before turning off and warns about sub-distributors', async () => {
    listDistributors.mockResolvedValue({ items: [{ ...row, level: 1, child_count: 2 }], total: 1, page: 1, page_size: 20, pages: 1 })
    setStatus.mockResolvedValue(row)
    const w = mount(DistributorsView, { global: { stubs } })
    await flushPromises()
    expect(w.get('[data-testid="child-count"]').text()).toContain('"count":2')
    await w.get('[data-testid="toggle-status"]').trigger('click')
    expect(w.get('[data-testid="dialog"]').text()).toContain('disableWithChildren')
    await w.findAll('[data-testid="dialog"] button')[0].trigger('click')
    expect(setStatus).not.toHaveBeenCalled()
    await w.get('[data-testid="toggle-status"]').trigger('click')
    await w.findAll('[data-testid="dialog"] button')[1].trigger('click')
    await flushPromises()
    expect(setStatus).toHaveBeenCalledWith(7, 'suspended')
    expect(update).not.toHaveBeenCalled()
  })

  it('turns on directly and keeps the old state when it fails', async () => {
    listDistributors.mockResolvedValue({ items: [{ ...row, status: 'suspended' }], total: 1, page: 1, page_size: 20, pages: 1 })
    setStatus.mockRejectedValue({ status: 500, message: 'boom' })
    const w = mount(DistributorsView, { global: { stubs } })
    await flushPromises()
    await w.get('[data-testid="toggle-status"]').trigger('click')
    await flushPromises()
    expect(setStatus).toHaveBeenCalledWith(7, 'active')
    expect(w.get('[data-testid="toggle-status"]').attributes('aria-checked')).toBe('false')
    expect(showError).toHaveBeenCalledWith('boom')
  })

  it('level-2 edit requires amounts, never sends status and shows backend errors', async () => {
    listDistributors.mockResolvedValue({
      items: [{ ...row, level: 2, parent_email: 'p@x.com', parent_display_name: '老大', low_amount_usd: 4, high_amount_usd: 8 }],
      total: 1, page: 1, page_size: 20, pages: 1,
    })
    update.mockRejectedValue({ status: 400, reason: 'DISTRIBUTOR_CHILD_AMOUNT_INVALID', message: 'raw' })
    const w = mount(DistributorsView, { global: { stubs } })
    await flushPromises()
    expect(w.get('[data-testid="level-cell"]').text()).toContain('老大')
    await w.get('[data-testid="edit-btn"]').trigger('click')
    expect(w.find('[data-testid="level2-hint"]').exists()).toBe(true)
    await w.get('[data-testid="form-low"]').setValue('')
    await w.get('[data-testid="form-submit"]').trigger('click')
    expect(update).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith('admin.distribution.distributors.level2AmountRequired')
    await w.get('[data-testid="form-low"]').setValue('9')
    await w.get('[data-testid="form-submit"]').trigger('click')
    await flushPromises()
    expect(update).toHaveBeenCalledWith(7, { kind: 'blogger', display_name: '小博', notes: '', low_amount_usd: 9, high_amount_usd: 8, renewal: null })
    expect(showError).toHaveBeenCalledWith('admin.distribution.errors.DISTRIBUTOR_CHILD_AMOUNT_INVALID')
  })

  it('certifies a new distributor after searching the user', async () => {
    listUsers.mockResolvedValue({ items: [{ id: 5, email: 'new@x.com', username: '' }] })
    certify.mockResolvedValue(row)
    const w = mount(DistributorsView, { global: { stubs } })
    await flushPromises()
    await w.get('[data-testid="certify-btn"]').trigger('click')
    await w.get('[data-testid="user-picker-input"]').setValue('new')
    await w.get('[data-testid="user-picker-search"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="user-picker-option"]').trigger('click')
    await w.get('[data-testid="form-display-name"]').setValue('阿新')
    await w.get('[data-testid="form-submit"]').trigger('click')
    await flushPromises()
    expect(listUsers).toHaveBeenCalledWith(1, 10, { search: 'new' })
    expect(certify).toHaveBeenCalledWith({ user_id: 5, kind: 'blogger', display_name: '阿新', notes: '', low_amount_usd: null, high_amount_usd: null, renewal: null })
  })

  it('shows the renewal line and marks the default', async () => {
    const effective_renewal = { mode: 'percent', low_usd: null, high_usd: null, percent: 10 }
    listDistributors.mockResolvedValue({ items: [{ ...row, renewal: null, effective_renewal }], total: 1, page: 1, page_size: 20, pages: 1 })
    const w = mount(DistributorsView, { global: { stubs } })
    await flushPromises()
    expect(w.get('[data-testid="renewal-line"]').text()).toContain('distribution.renewal.summary.percent:{"percent":10}')
    expect(w.find('[data-testid="renewal-default"]').exists()).toBe(true)
  })

  it('edit loads the own rule, validates it and submits it or null for follow-default', async () => {
    const renewal = { mode: 'fixed', low_usd: 3, high_usd: 6, percent: null }
    listDistributors.mockResolvedValue({
      items: [{ ...row, renewal, effective_renewal: renewal }], total: 1, page: 1, page_size: 20, pages: 1,
    })
    update.mockResolvedValue(row)
    const w = mount(DistributorsView, { global: { stubs } })
    await flushPromises()
    expect(w.find('[data-testid="renewal-default"]').exists()).toBe(false)
    await w.get('[data-testid="edit-btn"]').trigger('click')
    await w.get('[data-testid="renewal-low"]').setValue('1000.5')
    await w.get('[data-testid="form-submit"]').trigger('click')
    expect(update).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith('distribution.renewal.invalid')
    await w.get('[data-testid="renewal-low"]').setValue('4')
    await w.get('[data-testid="form-submit"]').trigger('click')
    await flushPromises()
    expect(update.mock.calls[0][1].renewal).toEqual({ ...renewal, low_usd: 4 })
    await w.get('[data-testid="edit-btn"]').trigger('click')
    await w.get('[data-testid="renewal-mode"]').setValue('default')
    await w.get('[data-testid="form-submit"]').trigger('click')
    await flushPromises()
    expect(update.mock.calls[1][1].renewal).toBeNull()
  })
})
