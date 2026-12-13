import { beforeEach, describe, expect, it, vi } from 'vitest'

const { get, post, put } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))

vi.mock('@/api/client', () => ({ apiClient: { get, post, put } }))

import { referralAdminAPI } from '@/api/admin/referral'

describe('referralAdminAPI', () => {
  beforeEach(() => {
    get.mockReset().mockResolvedValue({ data: { items: [], total: 0 } })
    post.mockReset().mockResolvedValue({ data: { id: 1, status: 'void' } })
    put.mockReset().mockResolvedValue({ data: {} })
  })

  it('lists rewards and coupons with filters', async () => {
    await referralAdminAPI.listRewards({ inviter_email: 'a@', status: 'pending', page: 1, page_size: 20 })
    expect(get).toHaveBeenCalledWith('/admin/referral/rewards', { params: { inviter_email: 'a@', status: 'pending', page: 1, page_size: 20 } })
    await referralAdminAPI.listCoupons({ user_email: 'b@', status: 'available' })
    expect(get).toHaveBeenCalledWith('/admin/referral/coupons', { params: { user_email: 'b@', status: 'available' } })
  })

  it('voids rewards and coupons with a reason', async () => {
    await referralAdminAPI.voidReward(5, 'fraud')
    expect(post).toHaveBeenCalledWith('/admin/referral/rewards/5/void', { reason: 'fraud' })
    await referralAdminAPI.voidCoupon(11, 'abuse')
    expect(post).toHaveBeenCalledWith('/admin/referral/coupons/11/void', { reason: 'abuse' })
  })

  it('reads and partially updates settings', async () => {
    get.mockResolvedValue({ data: { enabled: true } })
    expect((await referralAdminAPI.getSettings()).enabled).toBe(true)
    expect(get).toHaveBeenCalledWith('/admin/referral/settings')
    await referralAdminAPI.saveSettings({ max_coupons_per_order: 2 })
    expect(put).toHaveBeenCalledWith('/admin/referral/settings', { max_coupons_per_order: 2 })
  })
})
