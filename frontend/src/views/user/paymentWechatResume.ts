import type { LocationQuery, LocationQueryRaw } from 'vue-router'
import type { SubscriptionPlan } from '@/types/payment'
import { normalizeVisibleMethod } from '@/components/payment/paymentFlow'

export interface ParsedWechatResumeRoute {
  orderAmount: number
  orderType: 'balance' | 'subscription'
  paymentType: string
  planId?: number
  openid?: string
  wechatResumeToken?: string
}

function readQueryString(query: LocationQuery, key: string): string {
  const value = query[key]
  if (Array.isArray(value)) {
    return typeof value[0] === 'string' ? value[0] : ''
  }
  return typeof value === 'string' ? value : ''
}

export function hasWechatResumeQuery(query: LocationQuery): boolean {
  if (readQueryString(query, 'wechat_resume') === '1') {
    return true
  }
  return readQueryString(query, 'wechat_resume_token') !== ''
    || readQueryString(query, 'openid') !== ''
}

export function parseWechatResumeRoute(
  query: LocationQuery,
  plans: SubscriptionPlan[],
  fallbackBalanceAmount: number,
): ParsedWechatResumeRoute | null {
  if (!hasWechatResumeQuery(query)) {
    return null
  }

  const wechatResumeToken = readQueryString(query, 'wechat_resume_token')
  const paymentType = normalizeVisibleMethod(readQueryString(query, 'payment_type')) || 'wxpay'
  const planId = Number.parseInt(readQueryString(query, 'plan_id'), 10)
  const hasPlanId = Number.isFinite(planId) && planId > 0
  const orderType = readQueryString(query, 'order_type') === 'subscription' || hasPlanId
    ? 'subscription'
    : 'balance'

  if (wechatResumeToken) {
    return {
      wechatResumeToken,
      paymentType,
      orderType,
      orderAmount: 0,
      planId: hasPlanId ? planId : undefined,
    }
  }

  const openid = readQueryString(query, 'openid')
  if (!openid) {
    return null
  }

  const rawAmount = Number.parseFloat(readQueryString(query, 'amount'))
  const orderAmount = Number.isFinite(rawAmount) && rawAmount > 0
    ? rawAmount
    : (orderType === 'subscription'
      ? (plans.find(plan => plan.id === planId)?.price ?? 0)
      : fallbackBalanceAmount)

  return {
    openid,
    paymentType,
    orderType,
    orderAmount,
    planId: hasPlanId ? planId : undefined,
  }
}

export function stripWechatResumeQuery(query: LocationQuery): LocationQueryRaw {
  const nextQuery: LocationQueryRaw = { ...query }
  delete nextQuery.wechat_resume
  delete nextQuery.wechat_resume_token
  delete nextQuery.openid
  delete nextQuery.state
  delete nextQuery.scope
  delete nextQuery.payment_type
  delete nextQuery.amount
  delete nextQuery.order_type
  delete nextQuery.plan_id
  return nextQuery
}

/**
 * 微信 OAuth 跳转前记下本单所选减免券：回跳后用 resume token 下单（券在服务端 token 里，前端拿不到），
 * JSAPI 失败转扫码时需用同一组券重新下单。仅本标签页有效（sessionStorage），读取即清除。
 */
export const WECHAT_RESUME_COUPONS_STORAGE_KEY = 'payment_wechat_resume_coupons'

type StorageLike = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>

export function saveWechatResumeCoupons(storage: StorageLike | undefined, planId: number | undefined, couponIds: number[] | undefined): void {
  if (!storage) return
  try {
    if (!planId || !couponIds?.length) {
      storage.removeItem(WECHAT_RESUME_COUPONS_STORAGE_KEY)
      return
    }
    storage.setItem(WECHAT_RESUME_COUPONS_STORAGE_KEY, JSON.stringify({ planId, couponIds }))
  } catch {
    // storage 不可用时放弃：回退扫码将不带券（会提示用户）
  }
}

export function takeWechatResumeCoupons(storage: StorageLike | undefined, planId: number | undefined): number[] {
  if (!storage) return []
  try {
    const raw = storage.getItem(WECHAT_RESUME_COUPONS_STORAGE_KEY)
    storage.removeItem(WECHAT_RESUME_COUPONS_STORAGE_KEY)
    if (!raw || !planId) return []
    const parsed = JSON.parse(raw) as { planId?: unknown; couponIds?: unknown }
    if (parsed.planId !== planId || !Array.isArray(parsed.couponIds)) return []
    return parsed.couponIds
      .filter((id): id is number => Number.isInteger(id) && id > 0)
      .sort((a, b) => a - b)
  } catch {
    return []
  }
}
