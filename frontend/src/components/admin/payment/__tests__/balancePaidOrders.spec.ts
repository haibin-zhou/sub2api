import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import type { PaymentOrder } from '@/types/payment'
import AdminRefundDialog from '../AdminRefundDialog.vue'
import AdminOrderTable from '../AdminOrderTable.vue'
import OrderTable from '@/components/payment/OrderTable.vue'
import OrderStatusBadge from '@/components/payment/OrderStatusBadge.vue'
import AdminOrdersView from '@/views/admin/orders/AdminOrdersView.vue'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})
const getOrders = vi.hoisted(() => vi.fn())
vi.mock('@/api/admin/payment', () => ({ adminPaymentAPI: { getOrders }, default: { getOrders } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn() }) }))

const order = (overrides: Partial<PaymentOrder> = {}): PaymentOrder => ({
  id: 1, user_id: 10, amount: 350, pay_amount: 350, currency: 'HKD', fee_rate: 0,
  payment_type: 'balance', out_trade_no: 'sub2_bal_1', status: 'COMPLETED',
  order_type: 'subscription', created_at: '2026-12-01', expires_at: '2026-12-02', refund_amount: 0,
  ...overrides,
})
const dialogStub = { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' }

describe('balance-paid orders in admin', () => {
  it('refund dialog says the money goes back to the balance', () => {
    const wrapper = mount(AdminRefundDialog, { props: { show: true, order: order() }, global: { stubs: { BaseDialog: dialogStub } } })
    expect(wrapper.get('[data-testid="refund-to-balance"]').text()).toContain('payment.admin.refundToBalance')
    expect(wrapper.text()).toContain('HK$350.00')
    expect(wrapper.text()).not.toMatch(/(^|[^K])\$350/)
    expect(wrapper.text()).toContain('payment.admin.deductSubscription')
  })

  it('refund dialog for a gateway-paid subscription talks about subscription days, not the balance', () => {
    const wrapper = mount(AdminRefundDialog, {
      props: { show: true, order: order({ payment_type: 'stripe' }), userBalance: 0 },
      global: { stubs: { BaseDialog: dialogStub } },
    })
    expect(wrapper.find('[data-testid="refund-to-balance"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('payment.admin.deductSubscription')
    expect(wrapper.text()).not.toContain('payment.admin.deductBalance')
    expect(wrapper.text()).not.toContain('payment.admin.userBalance')
    expect(wrapper.text()).not.toMatch(/(^|[^K])\$350/)
  })

  it('refund dialog for a top-up still deducts the balance', () => {
    const wrapper = mount(AdminRefundDialog, {
      props: { show: true, order: order({ payment_type: 'stripe', order_type: 'balance' }), userBalance: 500 },
      global: { stubs: { BaseDialog: dialogStub } },
    })
    expect(wrapper.text()).toContain('payment.admin.deductBalance')
    expect(wrapper.text()).toContain('payment.admin.userBalance')
  })

  it('offers refund but no refund status query', async () => {
    getOrders.mockResolvedValue({ data: { items: [
      order(),
      order({ id: 2, status: 'REFUND_PENDING' }),
      order({ id: 3, status: 'REFUND_PENDING', payment_type: 'stripe' }),
    ], total: 3 } })
    const wrapper = mount(AdminOrdersView, {
      global: { stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        OrderTable: { props: ['orders'], template: '<div><div v-for="row in orders" :key="row.id" :data-row="row.id"><slot name="actions" :row="row" /></div></div>' },
        BaseDialog: true, AdminRefundDialog: true, Select: true, Pagination: true, Icon: true,
      } },
    })
    await flushPromises()
    expect(wrapper.get('[data-row="1"]').text()).toContain('payment.admin.refund')
    expect(wrapper.get('[data-row="2"]').text()).not.toContain('payment.admin.queryRefundStatus')
    expect(wrapper.get('[data-row="3"]').text()).toContain('payment.admin.queryRefundStatus')
  })

  it('order list shows a balance order still being activated as paid to its owner and as failed to admins', () => {
    const orders = [
      order({ id: 1, status: 'FAILED' }),
      order({ id: 2, status: 'FAILED', payment_type: 'stripe' }),
      order({ id: 3, status: 'REFUNDED' }),
    ]
    const shown = (showUser: boolean) => mount(OrderTable, {
      props: { orders, loading: false, showUser },
      global: { stubs: { DataTable: {
        props: ['data'],
        template: '<div><div v-for="row in data" :key="row.id"><slot name="cell-status" :value="row.status" :row="row" /></div></div>',
      } } },
    }).findAllComponents(OrderStatusBadge).map((badge) => badge.props('status'))
    expect(shown(false)).toEqual(['PAID', 'FAILED', 'REFUNDED'])
    expect(shown(true)).toEqual(['FAILED', 'FAILED', 'REFUNDED'])
  })

  it('has a filter option and labels', () => {
    const wrapper = mount(AdminOrderTable, {
      props: { orders: [], loading: false, page: 1, pageSize: 20, total: 0 },
      global: { stubs: { DataTable: true, Icon: true, Pagination: true, Select: { name: 'Select', props: ['options'], template: '<div />' } } },
    })
    const values = wrapper.findAllComponents({ name: 'Select' }).flatMap((s) => (s.props('options') as { value: string }[]).map((o) => o.value))
    expect(values).toContain('balance')
    expect(en.payment.methods.balance).toBe('Balance')
    expect(zh.payment.methods.balance).toBe('余额支付')
  })
})
