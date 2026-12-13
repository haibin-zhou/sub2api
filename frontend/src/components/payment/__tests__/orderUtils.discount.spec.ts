import { describe, expect, it } from 'vitest'
import { orderAmountCurrency, orderCouponDiscount, showCreditedAmountLine } from '../orderUtils'

const base = { order_type: 'subscription', currency: 'HKD', amount: 350, pay_amount: 236.19, discount_amount: 117.3, bonus_amount: 0 }

describe('order discount display helpers', () => {
  it('formats the coupon discount of subscription orders in the order currency', () => {
    expect(orderCouponDiscount(base)).toBe('HK$117.30')
    expect(orderCouponDiscount({ ...base, currency: 'CNY', discount_amount: 72 })).toBe('¥72.00')
  })

  it('returns empty for no discount or balance orders', () => {
    expect(orderCouponDiscount({ ...base, discount_amount: 0 })).toBe('')
    expect(orderCouponDiscount({ ...base, discount_amount: undefined })).toBe('')
    expect(orderCouponDiscount({ ...base, order_type: 'balance' })).toBe('')
  })

  it('shows the USD credited line only for balance orders whose amounts differ or carry a bonus', () => {
    expect(showCreditedAmountLine(base)).toBe(false)
    expect(showCreditedAmountLine({ ...base, discount_amount: 0, pay_amount: 355 })).toBe(false)
    expect(showCreditedAmountLine({ ...base, order_type: 'balance', amount: 100, pay_amount: 108 })).toBe(true)
    expect(showCreditedAmountLine({ ...base, order_type: 'balance', amount: 100, pay_amount: 100 })).toBe(false)
    expect(showCreditedAmountLine({ ...base, order_type: 'balance', amount: 100, pay_amount: 100, bonus_amount: 5 })).toBe(true)
  })

  it('shows the amount of subscription orders in the order currency and balance orders in USD', () => {
    expect(orderAmountCurrency(base)).toBe('HKD')
    expect(orderAmountCurrency({ ...base, currency: undefined })).toBe('CNY')
    expect(orderAmountCurrency({ ...base, order_type: 'balance', currency: 'CNY' })).toBe('USD')
  })
})
