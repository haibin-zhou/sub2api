import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import CustomerList from '../CustomerList.vue'
import { page, stubs } from './helpers'

const { showSuccess, showError } = vi.hoisted(() => ({ showSuccess: vi.fn(), showError: vi.fn() }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess, showError }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({ t: (key: string) => (key.startsWith('sales.errors.') ? `translated:${key}` : key) })
}))

const row = (id: number, over: Record<string, unknown> = {}) => ({
  user_id: id, email: `c${id}@example.com`, email_masked: false, wechat: 'wx', status: 'active',
  registered_at: '2026-12-01T00:00:00Z', owner_id: 5, owner_name: 'Sales A', manager_id: 5, manager_name: 'Sales A',
  can_change_owner: true, paid_orders: 1, paid_total_hkd: 350, last_paid_at: '2026-12-02T00:00:00Z',
  subscriptions: [{ plan: 'Standard', expires_at: '2027-01-01T00:00:00Z' }], ...over
})
const adapter = { list: vi.fn(), changeOwner: vi.fn(), loadOwners: vi.fn(), history: vi.fn() }

async function render(admin = true) {
  const w = mount(CustomerList, { props: { adapter, admin }, global: { stubs } })
  await flushPromises()
  return w
}

describe('CustomerList', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    adapter.list.mockResolvedValue(page([row(1), row(2), row(3, { can_change_owner: false })]))
    adapter.loadOwners.mockResolvedValue([
      { id: 5, name: 'Sales A', level: 1, isMine: true },
      { id: 7, name: 'Sales B', level: 1, isMine: false }
    ])
    adapter.changeOwner.mockResolvedValue({ updated: 2, failed: [] })
    adapter.history.mockResolvedValue([
      { id: 1, from_owner_id: null, from_name: '', to_owner_id: 5, to_name: 'Sales A', source: 'register', actor_id: null, actor_name: '', reason: '', effective_at: '2026-12-01T00:00:00Z' }
    ])
  })

  it('bulk changes only changeable rows and lists per-user failures', async () => {
    adapter.changeOwner.mockResolvedValue({ updated: 1, failed: [{ user_id: 2, code: 'SALES_OWNER_LOCKED', message: 'x' }] })
    const w = await render()
    expect(w.get('[data-testid="select-3"]').attributes('disabled')).toBeDefined()
    await w.get('[data-testid="select-all"]').trigger('change')
    await w.get('[data-testid="bulk-change"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="change-owner-dialog"] select').setValue('7')
    await w.get('[data-testid="change-owner-dialog"]').trigger('submit')
    await flushPromises()
    expect(adapter.changeOwner).toHaveBeenCalledWith([1, 2], 7, '')
    expect(w.get('[data-testid="bulk-failures"]').text()).toContain('c2@example.com: translated:sales.errors.SALES_OWNER_LOCKED')
  })

  it('does not flag sales people themselves as unassigned', async () => {
    const none = { owner_id: null, owner_name: '', manager_id: null, manager_name: '' }
    adapter.list.mockResolvedValue(page([row(7, none), row(8, none)]))
    const w = await render()
    expect(w.get('[data-testid="customer-row-7"]').text()).toContain('sales.customers.isSales')
    expect(w.get('[data-testid="customer-row-7"]').text()).not.toContain('sales.owner.unassigned')
    expect(w.get('[data-testid="customer-row-8"]').text()).toContain('sales.owner.unassigned')
  })

  it('does not change anything until a new owner is chosen, and can clear to unassigned', async () => {
    const w = await render()
    await w.get('[data-testid="change-owner"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="change-owner-dialog"]').trigger('submit')
    expect(adapter.changeOwner).not.toHaveBeenCalled()
    await w.get('[data-testid="change-owner-dialog"] select').setValue('none')
    await w.get('[data-testid="change-owner-dialog"]').trigger('submit')
    await flushPromises()
    expect(adapter.changeOwner).toHaveBeenCalledWith([1], null, '')
  })

  it('filters by unassigned and by sales owner', async () => {
    const w = await render()
    await w.get('select[data-testid="owner-filter"]').setValue('unassigned')
    await flushPromises()
    expect(adapter.list).toHaveBeenLastCalledWith(expect.objectContaining({ unassigned: true, owner_id: undefined }))
    await w.get('select[data-testid="owner-filter"]').setValue('7')
    await flushPromises()
    expect(adapter.list).toHaveBeenLastCalledWith(expect.objectContaining({ owner_id: 7, unassigned: undefined }))
  })

  it('warns a manager before transferring out of their team', async () => {
    const w = await render(false)
    expect(w.find('[data-testid="select-all"]').exists()).toBe(false)
    await w.get('[data-testid="change-owner"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="change-owner-dialog"] select').setValue('7')
    expect(w.find('[data-testid="owner-leaving"]').exists()).toBe(true)
  })

  it('shows the change history', async () => {
    const w = await render()
    await w.get('[data-testid="history"]').trigger('click')
    await flushPromises()
    expect(adapter.history).toHaveBeenCalledWith(1)
    expect(w.get('[data-testid="history-dialog"]').text()).toContain('sales.source.register')
  })
})
