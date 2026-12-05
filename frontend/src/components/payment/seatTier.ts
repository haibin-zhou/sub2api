// Goreach 专属席位续费：与后端 service/payment_seat_renewal.go 同一规则。
// 套餐绑定占位分组（如「Standard」），名称以「占位分组名:」开头的分组是该档位的专属席位分组。
import type { SubscriptionPlan } from '@/types/payment'
import type { UserSubscription } from '@/types'

export function isSeatGroupOfPlan(groupName: string | null | undefined, planGroupName: string | null | undefined): boolean {
  const prefix = (planGroupName || '').trim()
  const name = (groupName || '').trim()
  if (!prefix) return false
  return name.length > prefix.length + 1 && name.startsWith(`${prefix}:`)
}

export interface SeatEntry {
  subscription: UserSubscription
  plan: SubscriptionPlan
}

/** 用户的专属席位（每个席位配上可用于续费的同档位套餐，取第一个在售套餐） */
export function listSeats(subscriptions: UserSubscription[], plans: SubscriptionPlan[]): SeatEntry[] {
  const seats: SeatEntry[] = []
  for (const subscription of subscriptions) {
    const plan = plans.find((p) => isSeatGroupOfPlan(subscription.group?.name, p.group_name))
    if (plan) seats.push({ subscription, plan })
  }
  return seats
}

/** 用户在该套餐档位上的专属席位 */
export function seatsForPlan(seats: SeatEntry[], plan: SubscriptionPlan): SeatEntry[] {
  return seats.filter((s) => isSeatGroupOfPlan(s.subscription.group?.name, plan.group_name))
}

/** 与后端 psComputeValidityDays 一致：week ×7、month ×30，其余按天 */
export function planValidityDays(plan: Pick<SubscriptionPlan, 'validity_days' | 'validity_unit'>): number {
  const unit = String(plan.validity_unit || 'day').trim().toLowerCase()
  const base = unit.endsWith('s') ? unit.slice(0, -1) : unit
  if (base === 'week') return plan.validity_days * 7
  if (base === 'month') return plan.validity_days * 30
  return plan.validity_days
}

/** 续费后的到期时间：未过期在原到期时间上顺延，已过期（或无到期时间）从现在起算 */
export function renewedExpiry(expiresAt: string | null | undefined, days: number, now: Date = new Date()): Date {
  const current = expiresAt ? new Date(expiresAt) : null
  const base = current && !Number.isNaN(current.getTime()) && current.getTime() > now.getTime() ? current : now
  return new Date(base.getTime() + days * 24 * 60 * 60 * 1000)
}
