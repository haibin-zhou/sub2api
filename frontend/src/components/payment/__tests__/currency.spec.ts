import { describe, expect, it } from 'vitest'
import { currencySymbol, formatPaymentAmount, usdReferenceText } from '../currency'

describe('formatPaymentAmount', () => {
  it('uses the currency default fraction digits', () => {
    expect(formatPaymentAmount(100, 'JPY', 'en-US')).not.toContain('.00')
    expect(formatPaymentAmount(100, 'KRW', 'en-US')).not.toContain('.00')
    expect(formatPaymentAmount(100, 'HKD', 'en-US')).toContain('.00')
  })

  it('keeps dollar-family currencies distinguishable from USD', () => {
    expect(formatPaymentAmount(350, 'HKD', 'en-US')).toBe('HK$350.00')
    expect(formatPaymentAmount(350, 'HKD', 'zh-CN')).toBe('HK$350.00')
    expect(formatPaymentAmount(1150, 'hkd', 'en-US')).toBe('HK$1,150.00')
    expect(formatPaymentAmount(100, 'TWD', 'en-US')).toContain('NT$')
    expect(formatPaymentAmount(45, 'USD', 'en-US')).toBe('$45.00')
    expect(formatPaymentAmount(45, 'USD', 'zh-CN')).toBe('$45.00')
    expect(formatPaymentAmount(99.5, 'CNY', 'zh-CN')).toBe('¥99.50')
    expect(formatPaymentAmount(10, 'EUR', 'en-US')).toBe('€10.00')
  })
})

describe('currencySymbol', () => {
  it('maps common payment currencies and falls back safely', () => {
    expect(currencySymbol('USD')).toBe('$')
    expect(currencySymbol('cny')).toBe('¥')
    expect(currencySymbol('EUR')).toBe('€')
    expect(currencySymbol('')).toBe('¥')
    expect(currencySymbol('XYZ')).toBe('XYZ')
  })
})

describe('usdReferenceText', () => {
  it('converts HKD prices at 1 USD = 7.82 HKD, rounded to whole dollars', () => {
    const cases: Array<[number, string]> = [
      [350, 'US$45'], [499, 'US$64'], [700, 'US$90'], [998, 'US$128'],
      [1050, 'US$134'], [1400, 'US$179'], [1497, 'US$191'], [1799, 'US$230'],
    ]
    for (const [hkd, usd] of cases) expect(usdReferenceText(hkd, 'HKD')).toBe(usd)
    expect(usdReferenceText(700, 'hkd')).toBe('US$90')
  })

  it('returns empty text for non-HKD or invalid amounts', () => {
    expect(usdReferenceText(350, 'USD')).toBe('')
    expect(usdReferenceText(350, '')).toBe('')
    expect(usdReferenceText(0, 'HKD')).toBe('')
    expect(usdReferenceText(Number.NaN, 'HKD')).toBe('')
  })
})
