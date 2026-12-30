import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ReviewList from '../ReviewList.vue'
import { page, stubs } from './helpers'

const { showSuccess, showError } = vi.hoisted(() => ({ showSuccess: vi.fn(), showError: vi.fn() }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess, showError }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({ t: (key: string) => (key.startsWith('sales.errors.') ? `translated:${key}` : key) })
}))

const item = {
  user_id: 11, email: '<img src=x>@example.com', wechat: '<b>wx</b>', status: 'pending', invite_code: 'ABC', inviter_email: '',
  owner_id: 5, owner_name: 'Sales A', manager_id: 5, manager_name: 'Sales A', auto_approved: false,
  submitted_at: '2026-12-30T00:00:00Z', reviewed_at: null, reviewed_by_name: '', reject_reason: ''
}
const adapter = {
  list: vi.fn(),
  approve: vi.fn(),
  reject: vi.fn(),
  loadOwners: vi.fn()
}

async function render(row: Record<string, unknown> = item) {
  adapter.list.mockResolvedValue(page([row]))
  const w = mount(ReviewList, { props: { adapter }, global: { stubs } })
  await flushPromises()
  return w
}

describe('ReviewList', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    adapter.approve.mockResolvedValue({})
    adapter.reject.mockResolvedValue({})
    adapter.loadOwners.mockResolvedValue([
      { id: 5, name: 'Sales A', level: 1, isMine: true },
      { id: 7, name: 'Sales B', level: 1, isMine: false }
    ])
  })

  it('renders user supplied text as text', async () => {
    const w = await render()
    expect(w.text()).toContain('<b>wx</b>')
    expect(w.find('[data-testid="review-row-11"] img').exists()).toBe(false)
    expect(w.find('[data-testid="review-row-11"] b').exists()).toBe(false)
  })

  it('approves keeping the current owner, or with a new owner', async () => {
    const w = await render()
    await w.get('[data-testid="review-approve"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="approve-dialog"]').trigger('submit')
    await flushPromises()
    expect(adapter.approve).toHaveBeenLastCalledWith(11, undefined)

    await w.get('[data-testid="review-approve"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="approve-dialog"] select').setValue('7')
    await w.get('[data-testid="approve-dialog"]').trigger('submit')
    await flushPromises()
    expect(adapter.approve).toHaveBeenLastCalledWith(11, 7)
    expect(w.emitted('changed')).toHaveLength(2)
  })

  it('requires an owner before approving an unassigned applicant', async () => {
    const w = await render({ ...item, owner_id: null, owner_name: '' })
    await w.get('[data-testid="review-approve"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="approve-dialog"]').trigger('submit')
    expect(adapter.approve).not.toHaveBeenCalled()
  })

  it('requires a reason to reject', async () => {
    const w = await render()
    await w.get('[data-testid="review-reject"]').trigger('click')
    await w.get('[data-testid="reject-dialog"]').trigger('submit')
    expect(adapter.reject).not.toHaveBeenCalled()
    await w.get('[data-testid="reject-reason-input"]').setValue('  信息不完整  ')
    await w.get('[data-testid="reject-dialog"]').trigger('submit')
    await flushPromises()
    expect(adapter.reject).toHaveBeenCalledWith(11, '信息不完整')
  })

  it('refreshes when someone else already handled the application', async () => {
    adapter.approve.mockRejectedValue({ status: 409, code: 409, reason: 'REVIEW_ALREADY_HANDLED' })
    const w = await render()
    await w.get('[data-testid="review-approve"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="approve-dialog"]').trigger('submit')
    await flushPromises()
    expect(showError).toHaveBeenCalledWith('translated:sales.errors.REVIEW_ALREADY_HANDLED')
    expect(adapter.list).toHaveBeenCalledTimes(2)
    expect(w.find('[data-testid="approve-dialog"]').exists()).toBe(false)
  })
})
