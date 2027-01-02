import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import type { PaymentOrder } from '@/types/payment'
import AdminOrderDetail from '../AdminOrderDetail.vue'
import AdminOrderTable from '../AdminOrderTable.vue'
import AdminRefundDialog from '../AdminRefundDialog.vue'
import OrderTable from '@/components/payment/OrderTable.vue'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) => (params ? `${key}:${JSON.stringify(params)}` : key),
    }),
  }
})

const BaseDialogStub = {
  props: ['show'],
  template: '<div v-if="show"><slot /><slot name="footer" /></div>',
}

const DataTableStub = {
  props: ['data'],
  template: `
    <div>
      <div v-for="row in data" :key="row.id">
        <slot name="cell-pay_amount" :value="row.pay_amount" :row="row" />
      </div>
    </div>
  `,
}

function orderFactory(overrides: Partial<PaymentOrder> = {}): PaymentOrder {
  return {
    id: 1,
    user_id: 10,
    amount: 100,
    pay_amount: 108,
    currency: 'USD',
    fee_rate: 8,
    payment_type: 'stripe',
    out_trade_no: 'sub2_202606250001',
    status: 'COMPLETED',
    order_type: 'subscription',
    created_at: '2026-06-25T10:00:00Z',
    expires_at: '2026-06-25T10:30:00Z',
    refund_amount: 25,
    ...overrides,
  }
}

describe('admin order currency display', () => {
  it('uses order currency for paid/base/fee amounts and USD for credited/refund amounts', () => {
    const wrapper = mount(AdminOrderDetail, {
      props: {
        show: true,
        order: orderFactory({ currency: 'CNY', order_type: 'balance' }),
      },
      global: {
        stubs: {
          BaseDialog: BaseDialogStub,
        },
      },
    })

    const text = wrapper.text()
    expect(text).toContain('¥100.00')
    expect(text).toContain('¥8.00')
    expect(text).toContain('¥108.00')
    expect(text).toContain('$100.00')
    expect(text).toContain('$25.00')
  })

  it('uses order currency for pay_amount and USD for refundable balance amounts', () => {
    const wrapper = mount(AdminRefundDialog, {
      props: {
        show: true,
        order: orderFactory({
          currency: 'USD',
          order_type: 'balance',
          status: 'PARTIALLY_REFUNDED',
          refund_amount: 20,
        }),
        userBalance: 200,
      },
      global: {
        stubs: {
          BaseDialog: BaseDialogStub,
        },
      },
    })

    const text = wrapper.text()
    expect(text).toContain('$108.00')
    expect(text).toContain('$100.00')
    expect(text).toContain('$20.00')
    expect(text).toContain('$80.00')
    expect(text).toContain('$200.00')
  })

  it('renders payment currency consistently in the shared order table', () => {
    // 「到账」行只对余额充值有意义（USD 到账额度）；订阅单见下方用例。
    const wrapper = mount(OrderTable, {
      props: {
        orders: [
          orderFactory({ id: 1, currency: 'USD', amount: 100, pay_amount: 108, order_type: 'balance' }),
          orderFactory({ id: 2, currency: 'CNY', amount: 100, pay_amount: 108, order_type: 'balance' }),
        ],
        loading: false,
        showUser: true,
      },
      global: {
        stubs: {
          DataTable: DataTableStub,
          OrderStatusBadge: true,
        },
      },
    })

    const text = wrapper.text()
    expect(text).toContain('$108.00')
    expect(text).toContain('¥108.00')
    expect(text).toContain('$100.00')
  })

  it('renders payment currency consistently in the admin order table', () => {
    const wrapper = mount(AdminOrderTable, {
      props: {
        orders: [
          orderFactory({ id: 1, currency: 'USD', amount: 100, pay_amount: 108, order_type: 'balance' }),
          orderFactory({ id: 2, currency: 'CNY', amount: 100, pay_amount: 108, order_type: 'balance' }),
        ],
        loading: false,
        page: 1,
        pageSize: 20,
        total: 2,
      },
      global: {
        stubs: {
          DataTable: DataTableStub,
          Icon: true,
          Pagination: true,
          Select: true,
        },
      },
    })

    const text = wrapper.text()
    expect(text).toContain('$108.00')
    expect(text).toContain('¥108.00')
    expect(text).toContain('$100.00')
  })
})

describe('shared order table: subscription discount', () => {
  const mountTable = (orders: PaymentOrder[]) => mount(OrderTable, {
    props: { orders, loading: false },
    global: {
      stubs: { DataTable: DataTableStub, OrderStatusBadge: true },
    },
  })

  it('shows 抵扣 in the order currency for discounted subscription orders and no USD credited line', () => {
    const wrapper = mountTable([
      orderFactory({ id: 7, order_type: 'subscription', currency: 'HKD', amount: 350, pay_amount: 236.19, fee_rate: 1.5, discount_amount: 117.3 }),
    ])
    const discount = wrapper.get('[data-testid="order-discount-7"]')
    expect(discount.text()).toContain('referral.order.discount')
    expect(discount.text()).toContain('HK$117.30')
    expect(wrapper.text()).not.toContain('payment.orders.creditedAmount')
    expect(wrapper.text()).not.toContain('$350.00')
  })

  it('never shows the credited line for subscription orders without discount', () => {
    const wrapper = mountTable([
      orderFactory({ id: 8, order_type: 'subscription', currency: 'HKD', amount: 350, pay_amount: 355.25, discount_amount: 0 }),
    ])
    expect(wrapper.find('[data-testid="order-discount-8"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('payment.orders.creditedAmount')
  })

  it('keeps the credited line for balance orders', () => {
    const wrapper = mountTable([
      orderFactory({ id: 9, order_type: 'balance', currency: 'CNY', amount: 100, pay_amount: 108, discount_amount: 0 }),
    ])
    expect(wrapper.text()).toContain('payment.orders.creditedAmount')
    expect(wrapper.text()).toContain('$100.00')
  })
})

describe('admin order components: subscription orders have no USD credited line', () => {
  const subscription = orderFactory({ id: 7, order_type: 'subscription', currency: 'HKD', amount: 350, pay_amount: 236.19, fee_rate: 1.5, discount_amount: 117.3, refund_amount: 0 })

  it('AdminOrderDetail hides the credited line for subscription orders', () => {
    const wrapper = mount(AdminOrderDetail, {
      props: { show: true, order: subscription },
      global: { stubs: { BaseDialog: BaseDialogStub } },
    })
    expect(wrapper.text()).not.toContain('payment.orders.creditedAmount')
    expect(wrapper.text()).not.toContain('$350.00')
    expect(wrapper.text()).toContain('HK$236.19')
  })

  it('AdminOrderTable hides the credited line for subscription orders but keeps it for balance orders', () => {
    const wrapper = mount(AdminOrderTable, {
      props: {
        orders: [subscription, orderFactory({ id: 8, order_type: 'balance', currency: 'CNY', amount: 100, pay_amount: 108 })],
        loading: false, page: 1, pageSize: 20, total: 2,
      },
      global: { stubs: { DataTable: DataTableStub, Icon: true, Pagination: true, Select: true } },
    })
    const text = wrapper.text()
    expect(text).not.toContain('$350.00')
    expect(text).toContain('HK$236.19')
    expect(text.match(/payment\.orders\.creditedAmount/g)?.length).toBe(1)
    expect(text).toContain('$100.00')
  })
})
