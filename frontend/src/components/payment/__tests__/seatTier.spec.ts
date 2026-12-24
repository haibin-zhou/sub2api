import { describe, expect, it } from 'vitest'
import { listSeats, planValidityDays, renewedExpiry, seatForPlan } from '../seatTier'
import type { RenewalSeat, SubscriptionPlan } from '@/types/payment'

const plan = (id: number, groupId: number) => ({ id, group_id: groupId, name: `P${id}` }) as SubscriptionPlan
const seat = (id: number, planGroupId: number, planId: number, expired = false): RenewalSeat => ({
  subscription_id: id, group_id: 100 + id, plan_group_id: planGroupId, plan_id: planId, last_plan_id: planId,
  expired, provisioning: false, expires_at: '2027-01-10T00:00:00Z',
})
const plans = [plan(1, 5), plan(5, 5), plan(2, 6)]
const pick = (seats: RenewalSeat[]) => seatForPlan(listSeats(seats, plans), plans[0])?.seat.subscription_id ?? null

describe('seatTier', () => {
  it('pairs seats with the default plan and every plan of the same tier', () => {
    const seats = listSeats([seat(1, 5, 5), seat(2, 6, 99), seat(3, 9, 1)], plans)
    expect(seats.map((s) => [s.seat.subscription_id, s.plan.id, s.plans.map((p) => p.id)])).toEqual([[1, 5, [1, 5]], [2, 2, [2]]])
    expect(listSeats(undefined, plans)).toEqual([])
  })

  it('prefers the only current seat, then the only expired one, and never guesses', () => {
    expect(pick([seat(1, 5, 1), seat(2, 5, 1, true)])).toBe(1)
    expect(pick([seat(2, 5, 1, true)])).toBe(2)
    expect(pick([seat(1, 5, 1), seat(2, 5, 1)])).toBeNull()
    expect(pick([seat(1, 5, 1, true), seat(2, 5, 1, true)])).toBeNull()
    expect(pick([seat(1, 6, 2)])).toBeNull()
  })

  it('computes validity days like psComputeValidityDays', () => {
    expect(planValidityDays({ validity_days: 30, validity_unit: 'days' })).toBe(30)
    expect(planValidityDays({ validity_days: 1, validity_unit: 'months' })).toBe(30)
    expect(planValidityDays({ validity_days: 2, validity_unit: 'week' })).toBe(14)
  })

  it('extends from current expiry when active, from now when expired', () => {
    const now = new Date('2027-01-01T00:00:00Z')
    expect(renewedExpiry('2027-01-10T00:00:00Z', 30, now).toISOString()).toBe('2027-02-09T00:00:00.000Z')
    expect(renewedExpiry('2026-12-01T00:00:00Z', 30, now).toISOString()).toBe('2027-01-31T00:00:00.000Z')
    expect(renewedExpiry(null, 30, now).toISOString()).toBe('2027-01-31T00:00:00.000Z')
  })
})
