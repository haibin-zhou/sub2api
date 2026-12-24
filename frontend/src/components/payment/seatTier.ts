// Goreach 专属席位续费。席位归属哪个档位、默认续哪个套餐由后端判定
// （service/payment_renewal_seats.go），这里只把席位与在售套餐配对。
import type { RenewalSeat, SubscriptionPlan } from '@/types/payment'

export interface SeatEntry {
  seat: RenewalSeat
  /** 默认续费套餐 */
  plan: SubscriptionPlan
  /** 可用于续费该席位的全部在售套餐（普通版 / 质保版） */
  plans: SubscriptionPlan[]
}

export function listSeats(seats: RenewalSeat[] | undefined, plans: SubscriptionPlan[]): SeatEntry[] {
  const out: SeatEntry[] = []
  for (const seat of seats ?? []) {
    const options = plans.filter((p) => p.group_id === seat.plan_group_id)
    const plan = options.find((p) => p.id === seat.plan_id) ?? options[0]
    if (plan) out.push({ seat, plan, plans: options })
  }
  return out
}

/** 选某个套餐时要续的席位：该档位唯一的未到期席位；都已到期时取唯一的到期席位。无法确定时返回 null */
export function seatForPlan(seats: SeatEntry[], plan: SubscriptionPlan): SeatEntry | null {
  const matched = seats.filter((s) => s.seat.plan_group_id === plan.group_id)
  const current = matched.filter((s) => !s.seat.expired)
  const candidates = current.length > 0 ? current : matched
  return candidates.length === 1 ? candidates[0] : null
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
