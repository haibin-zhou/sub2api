import { beforeEach, describe, expect, it, vi } from 'vitest'

const { get, post } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }))

vi.mock('@/api/client', () => ({ apiClient: { get, post } }))

import { referralAPI } from '@/api/referral'
import { paymentAPI } from '@/api/payment'

describe('referralAPI (user)', () => {
  beforeEach(() => {
    get.mockReset().mockResolvedValue({ data: { items: [] } })
    post.mockReset().mockResolvedValue({ data: {} })
  })

  it('hits the four user routes with params', async () => {
    await referralAPI.getOverview()
    expect(get).toHaveBeenCalledWith('/referral/overview')
    await referralAPI.listInvitees({ page: 2, page_size: 10 })
    expect(get).toHaveBeenCalledWith('/referral/invitees', { params: { page: 2, page_size: 10 } })
    await referralAPI.listCoupons({ status: 'used', page: 1 })
    expect(get).toHaveBeenCalledWith('/referral/coupons', { params: { status: 'used', page: 1 } })
    await referralAPI.listAvailableCoupons()
    expect(get).toHaveBeenCalledWith('/referral/coupons/available')
  })

  it('quotes a subscription with coupon_ids via the payment API', async () => {
    post.mockResolvedValue({ data: { currency: 'HKD', pay_amount: 1 } })
    const res = await paymentAPI.quoteSubscription({ plan_id: 3, payment_type: 'airwallex', coupon_ids: [11, 14] })
    expect(post).toHaveBeenCalledWith('/payment/subscription-quote', { plan_id: 3, payment_type: 'airwallex', coupon_ids: [11, 14] })
    expect(res.data.currency).toBe('HKD')
  })
})
