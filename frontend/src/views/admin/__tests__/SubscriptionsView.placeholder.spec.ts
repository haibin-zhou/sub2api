import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import SubscriptionsView from '../SubscriptionsView.vue'

const { assign, showSuccess, showWarning } = vi.hoisted(() => ({ assign: vi.fn(), showSuccess: vi.fn(), showWarning: vi.fn() }))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    subscriptions: { list: vi.fn().mockResolvedValue({ items: [], total: 0, pages: 0 }), assign },
    groups: { getAll: vi.fn().mockResolvedValue([]) },
    users: { list: vi.fn() }
  }
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn(), showSuccess, showWarning }) }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string, params?: object) => key.split('.').pop() + (params ? JSON.stringify(params) : '') })
}))

async function submit(retirement?: object) {
  assign.mockResolvedValue({ id: 1, placeholder_retirement: retirement })
  const wrapper = mount(SubscriptionsView, { shallow: true })
  await flushPromises()
  const vm = wrapper.vm as any
  vm.assignForm.user_id = 7
  vm.assignForm.group_id = 9
  await vm.handleAssignSubscription()
  await flushPromises()
  wrapper.unmount()
}

describe('assigning a dedicated seat', () => {
  beforeEach(() => vi.clearAllMocks())

  it('reports the revoked placeholder and moved keys', async () => {
    await submit({ revoked_subscription_ids: [62], group_name: 'Standard', moved_key_count: 1 })
    const message = showSuccess.mock.calls[0][0]
    expect(message).toContain('placeholderRevoked{"name":"Standard"}')
    expect(message).toContain('placeholderKeysMoved{"count":1}')
    expect(showWarning).not.toHaveBeenCalled()
  })

  it('warns when the placeholder is held for review', async () => {
    await submit({ revoked_subscription_ids: [], group_name: 'Standard', moved_key_count: 0, hold_reason: 'multiple_orders' })
    expect(showSuccess).toHaveBeenCalledWith('subscriptionAssigned')
    expect(showWarning.mock.calls[0][0]).toContain('placeholderHeld{"name":"Standard"}')
  })

  it('keeps the plain message otherwise', async () => {
    await submit()
    expect(showSuccess).toHaveBeenCalledWith('subscriptionAssigned')
    expect(showWarning).not.toHaveBeenCalled()
  })
})
