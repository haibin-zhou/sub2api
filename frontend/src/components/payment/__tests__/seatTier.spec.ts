import { describe, expect, it } from 'vitest'
import { isSeatGroupOfPlan, listSeats, planValidityDays, renewedExpiry, seatsForPlan } from '../seatTier'
import type { SubscriptionPlan } from '@/types/payment'
import type { UserSubscription } from '@/types'

const plan = (id: number, groupName: string): SubscriptionPlan =>
  ({ id, group_id: id + 4, group_name: groupName, name: groupName, description: '', price: 1, validity_days: 30, validity_unit: 'days', features: [], for_sale: true, sort_order: 0 }) as SubscriptionPlan
const sub = (id: number, groupName: string, expires = '2027-01-10T00:00:00Z'): UserSubscription =>
  ({ id, user_id: 1, group_id: 100 + id, status: 'active', expires_at: expires, group: { name: groupName } }) as unknown as UserSubscription

describe('seatTier', () => {
  it('matches seat groups by "<plan group>:" prefix, like the backend', () => {
    expect(isSeatGroupOfPlan('Standard:alice@x.com', 'Standard')).toBe(true)
    expect(isSeatGroupOfPlan(' Standard:a ', ' Standard ')).toBe(true)
    expect(isSeatGroupOfPlan('Standard:', 'Standard')).toBe(false)
    expect(isSeatGroupOfPlan('Standard', 'Standard')).toBe(false)
    expect(isSeatGroupOfPlan('Standardized', 'Standard')).toBe(false)
    expect(isSeatGroupOfPlan('Premium:alice@x.com', 'Standard')).toBe(false)
    expect(isSeatGroupOfPlan('Standard:a', '')).toBe(false)
  })

  it('lists seats with their tier plan and filters by plan', () => {
    const plans = [plan(1, 'Standard'), plan(2, 'Premium')]
    const seats = listSeats([sub(1, 'Standard:a@x.com'), sub(2, 'Premium:a@x.com'), sub(3, 'Standard'), sub(4, 'Other')], plans)
    expect(seats.map((s) => [s.subscription.id, s.plan.id])).toEqual([[1, 1], [2, 2]])
    expect(seatsForPlan(seats, plans[0]).map((s) => s.subscription.id)).toEqual([1])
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
