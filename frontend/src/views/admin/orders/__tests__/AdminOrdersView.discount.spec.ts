import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const source = readFileSync(resolve(dirname(fileURLToPath(import.meta.url)), '../AdminOrdersView.vue'), 'utf8')

describe('AdminOrdersView order detail discount', () => {
  it('shows the subscription coupon discount in the order currency', () => {
    expect(source).toContain('orderCouponDiscount(selectedOrder)')
    expect(source).toContain('data-testid="detail-discount"')
  })

  it('shows the subscription amount with the order currency symbol (balance orders use the balance currency)', () => {
    expect(source).toContain('{{ orderAmountSymbol(selectedOrder) }}{{ selectedOrder.amount.toFixed(2) }}')
    expect(source).not.toContain('{{ creditedAmountSymbol }}{{ selectedOrder.amount')
    expect(source).toMatch(/function orderAmountSymbol\([^)]*\)[^{]*\{\s*return order\.order_type === 'balance' \? balanceSymbol\.value : currencySymbol\(orderAmountCurrency\(/)
  })
})
