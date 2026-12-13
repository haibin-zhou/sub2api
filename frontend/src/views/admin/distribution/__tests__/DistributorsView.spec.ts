import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import DistributorsView from '../DistributorsView.vue'

const { listDistributors, bindInvitee, update, certify, listUsers, showError, showSuccess } = vi.hoisted(() => ({
  listDistributors: vi.fn(),
  bindInvitee: vi.fn(),
  update: vi.fn(),
  certify: vi.fn(),
  listUsers: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
}))

vi.mock('@/api/admin/distributors', () => ({
  distributorsAdminAPI: { listDistributors, bindInvitee, update, certify },
  default: { listDistributors, bindInvitee, update, certify },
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
    for (const m of [listDistributors, bindInvitee, update, certify, listUsers, showError, showSuccess]) m.mockReset()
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

  it('suspend toggles status via update keeping other fields', async () => {
    update.mockResolvedValue(row)
    const w = mount(DistributorsView, { global: { stubs } })
    await flushPromises()
    await w.get('[data-testid="toggle-status"]').trigger('click')
    await flushPromises()
    expect(update).toHaveBeenCalledWith(7, expect.objectContaining({ status: 'suspended', display_name: '小博', kind: 'blogger', low_amount_usd: null, high_amount_usd: 12 }))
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
    expect(certify).toHaveBeenCalledWith({ user_id: 5, kind: 'blogger', display_name: '阿新', notes: '', low_amount_usd: null, high_amount_usd: null })
  })
})
