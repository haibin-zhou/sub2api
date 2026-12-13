import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import RewardsView from '../RewardsView.vue'
import { page, stubs } from './adminReferralMocks'

const { listRewards, voidReward, showError, showSuccess } = vi.hoisted(() => ({
  listRewards: vi.fn(), voidReward: vi.fn(), showError: vi.fn(), showSuccess: vi.fn(),
}))

vi.mock('@/api/admin/referral', () => ({
  referralAdminAPI: { listRewards, voidReward },
  default: { listRewards, voidReward },
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess }) }))
vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})

const reward = (over: Record<string, unknown> = {}) => ({
  id: 5, inviter_id: 10, inviter_email: 'old@corp.com', invitee_id: 22, invitee_email: 'new@corp.com', order_id: 301,
  order_completed_at: '2026-12-01T08:00:00Z', eligible_at: '2026-12-31T08:00:00Z', status: 'pending', void_reason: '',
  coupon_id: null, created_at: '2026-12-01T08:00:05Z', ...over,
})

describe('admin RewardsView', () => {
  beforeEach(() => {
    for (const m of [listRewards, voidReward, showError, showSuccess]) m.mockReset()
    listRewards.mockResolvedValue(page([reward(), reward({ id: 6, status: 'issued', coupon_id: 11 }), reward({ id: 7, status: 'void', void_reason: 'fraud' })]))
    voidReward.mockResolvedValue({ id: 5, status: 'void' })
  })

  it('lists rewards with full emails and offers void only for pending', async () => {
    const w = mount(RewardsView, { global: { stubs } })
    await flushPromises()
    const rows = w.findAll('[data-testid="reward-row"]')
    expect(rows).toHaveLength(3)
    expect(rows[0].text()).toContain('old@corp.com')
    expect(rows[0].text()).toContain('new@corp.com')
    expect(rows[2].text()).toContain('fraud')
    expect(w.findAll('[data-testid="void-btn"]')).toHaveLength(1)
  })

  it('filters by inviter email and status', async () => {
    const w = mount(RewardsView, { global: { stubs } })
    await flushPromises()
    await w.get('[data-testid="filter-email"]').setValue('old@')
    await w.get('[data-testid="filter-status"]').setValue('pending')
    await w.get('[data-testid="search-btn"]').trigger('click')
    await flushPromises()
    expect(listRewards).toHaveBeenLastCalledWith({ inviter_email: 'old@', status: 'pending', page: 1, page_size: 20 })
  })

  it('requires a reason before voiding', async () => {
    const w = mount(RewardsView, { global: { stubs } })
    await flushPromises()
    await w.get('[data-testid="void-btn"]').trigger('click')
    await w.get('[data-testid="void-reason"]').setValue('   ')
    await w.get('[data-testid="void-submit"]').trigger('click')
    await flushPromises()
    expect(voidReward).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith('admin.referral.rewards.voidReasonRequired')

    await w.get('[data-testid="void-reason"]').setValue(' fraud ')
    await w.get('[data-testid="void-submit"]').trigger('click')
    await flushPromises()
    expect(voidReward).toHaveBeenCalledWith(5, 'fraud')
    expect(listRewards).toHaveBeenCalledTimes(2)
  })

  it('maps known error codes to localized messages', async () => {
    voidReward.mockRejectedValue({ reason: 'REFERRAL_REWARD_NOT_VOIDABLE', message: 'raw' })
    const w = mount(RewardsView, { global: { stubs } })
    await flushPromises()
    await w.get('[data-testid="void-btn"]').trigger('click')
    await w.get('[data-testid="void-reason"]').setValue('x')
    await w.get('[data-testid="void-submit"]').trigger('click')
    await flushPromises()
    expect(showError).toHaveBeenCalledWith('admin.referral.errors.REFERRAL_REWARD_NOT_VOIDABLE')
  })
})
