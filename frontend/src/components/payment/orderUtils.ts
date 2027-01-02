/**
 * Shared utility functions for payment order display.
 * Used by AdminOrderDetail, AdminOrderTable, AdminRefundDialog, AdminOrdersView, etc.
 */

import { formatPaymentAmount, normalizePaymentCurrency } from './currency'

const STATUS_BADGE_MAP: Record<string, string> = {
  PENDING: 'badge-warning',
  PAID: 'badge-info',
  RECHARGING: 'badge-info',
  COMPLETED: 'badge-success',
  EXPIRED: 'badge-secondary',
  CANCELLED: 'badge-secondary',
  FAILED: 'badge-danger',
  REFUND_REQUESTED: 'badge-warning',
  REFUNDING: 'badge-warning',
  REFUND_PENDING: 'badge-warning',
  PARTIALLY_REFUNDED: 'badge-warning',
  REFUNDED: 'badge-info',
  REFUND_FAILED: 'badge-danger',
}

const REFUNDABLE_STATUSES = ['COMPLETED', 'PARTIALLY_REFUNDED', 'REFUND_REQUESTED', 'REFUND_FAILED']

export function statusBadgeClass(status: string): string {
  return STATUS_BADGE_MAP[status] || 'badge-secondary'
}

/**
 * 用户看到的订单状态：余额订单失败只表示开通未完成（款已扣，系统会自动重试），
 * 显示「已支付」，避免用户以为没付成又买一次。管理员仍看原始状态。
 */
export function customerOrderStatus<T extends string>(status: T, paymentType: string | undefined): T | 'PAID' {
  return paymentType === 'balance' && status === 'FAILED' ? 'PAID' : status
}

export function canRefund(status: string): boolean {
  return REFUNDABLE_STATUSES.includes(status)
}

export function formatOrderDateTime(dateStr: string): string {
  if (!dateStr) return '-'
  return new Date(dateStr).toLocaleString()
}

interface OrderAmountFields {
  order_type?: string
  currency?: string
  amount: number
  pay_amount: number
  discount_amount?: number
  bonus_amount?: number
}

/**
 * 订阅减免券抵扣额（订单网关币种，如 HK$117.30）；非订阅单或无抵扣返回空串。
 */
export function orderCouponDiscount(order: OrderAmountFields): string {
  if (order.order_type !== 'subscription') return ''
  const discount = Number(order.discount_amount ?? 0)
  if (!Number.isFinite(discount) || discount <= 0) return ''
  return formatPaymentAmount(discount, order.currency)
}

/**
 * 订单 amount 的币种：余额充值是到账美元额度（USD）；订阅单是套餐价，按订单网关币种展示。
 */
export function orderAmountCurrency(order: Pick<OrderAmountFields, 'order_type' | 'currency'>): string {
  return order.order_type === 'subscription' ? normalizePaymentCurrency(order.currency) : 'USD'
}

/**
 * 「到账 $amount」行只对余额充值有意义（到账的是美元额度）。订阅单的 amount 是套餐价、
 * pay_amount 是网关币种实付（含换算/抵扣/手续费），两者不同不代表「到账」，不显示该行。
 */
export function showCreditedAmountLine(order: OrderAmountFields): boolean {
  if (order.order_type === 'subscription') return false
  return order.amount !== order.pay_amount || (order.bonus_amount ?? 0) > 0
}
