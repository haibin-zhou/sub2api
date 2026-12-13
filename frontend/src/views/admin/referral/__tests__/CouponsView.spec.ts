import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import CouponsView from '../CouponsView.vue'
import { page, stubs } from './adminReferralMocks'

const { listCoupons, voidCoupon, showError, showSuccess } = vi.hoisted(() => ({
  listCoupons: vi.fn(), voidCoupon: vi.fn(), showError: vi.fn(), showSuccess: vi.fn(),
}))

vi.mock('@/api/admin/referral', () => ({
  referralAdminAPI: { listCoupons, voidCoupon },
  default: { listCoupons, voidCoupon },
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess }) }))
vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})

const coupon = (over: Record<string, unknown> = {}) => ({
  id: 11, user_id: 10, user_email: 'old@corp.com', source: 'referral', source_ref_id: 5, face_usd: 5, status: 'available',
  expires_at: '2027-01-30T00:00:00Z', order_id: null, discount_amount: null, discount_currency: null,
  reserved_at: null, used_at: null, void_reason: '', created_at: '2026-12-01T00:00:00Z', ...over,
})

describe('admin CouponsView', () => {
  beforeEach(() => {
    for (const m of [listCoupons, voidCoupon, showError, showSuccess]) m.mockReset()
    listCoupons.mockResolvedValue(page([
      coupon(),
      coupon({ id: 12, status: 'reserved', order_id: 900, discount_amount: 39.1, discount_currency: 'HKD', reserved_at: '2026-12-20T10:00:00Z' }),
    ]))
    voidCoupon.mockResolvedValue({ id: 11, status: 'void' })
  })

  it('lists coupons with discount currency and offers void only for available', async () => {
    const w = mount(CouponsView, { global: { stubs } })
    await flushPromises()
    const rows = w.findAll('[data-testid="coupon-row"]')
    expect(rows).toHaveLength(2)
    expect(rows[1].text()).toContain('HK$39.10')
    expect(rows[1].text()).toContain('900')
    expect(w.findAll('[data-testid="void-btn"]')).toHaveLength(1)
  })

  it('shows the void reason for voided coupons', async () => {
    listCoupons.mockResolvedValue(page([coupon(), coupon({ id: 13, status: 'void', void_reason: '刷单作废' })]))
    const w = mount(CouponsView, { global: { stubs } })
    await flushPromises()
    const rows = w.findAll('[data-testid="coupon-row"]')
    expect(rows[1].get('[data-testid="coupon-void-reason"]').text()).toContain('刷单作废')
    expect(rows[0].find('[data-testid="coupon-void-reason"]').exists()).toBe(false)
  })

  it('filters by holder email and status', async () => {
    const w = mount(CouponsView, { global: { stubs } })
    await flushPromises()
    await w.get('[data-testid="filter-email"]').setValue('old@')
    await w.get('[data-testid="filter-status"]').setValue('reserved')
    await w.get('[data-testid="search-btn"]').trigger('click')
    await flushPromises()
    expect(listCoupons).toHaveBeenLastCalledWith({ user_email: 'old@', status: 'reserved', page: 1, page_size: 20 })
  })

  it('requires a reason before voiding', async () => {
    const w = mount(CouponsView, { global: { stubs } })
    await flushPromises()
    await w.get('[data-testid="void-btn"]').trigger('click')
    await w.get('[data-testid="void-submit"]').trigger('click')
    await flushPromises()
    expect(voidCoupon).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith('admin.referral.coupons.voidReasonRequired')
    await w.get('[data-testid="void-reason"]').setValue('abuse')
    await w.get('[data-testid="void-submit"]').trigger('click')
    await flushPromises()
    expect(voidCoupon).toHaveBeenCalledWith(11, 'abuse')
  })
})
