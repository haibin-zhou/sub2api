/**
 * Referral (老用户裂变：邀请得订阅减免券) user-side API
 */
import { apiClient } from './client'
import type { PaginatedResponse } from '@/types'

export type ReferralIneligibleReason = '' | 'not_subscribed' | 'distributor' | 'disabled'

export interface ReferralOverview {
  enabled: boolean
  eligible: boolean
  ineligible_reason: ReferralIneligibleReason
  /** Only present when eligible. */
  aff_code?: string
  /** Only present when eligible, e.g. "/register?aff=AB12CD". */
  invite_link_path?: string
  invited_count: number
  rewards_pending: number
  rewards_issued: number
  coupons_available: number
  coupon_face_usd: number
  coupon_valid_days: number
  eligible_days: number
  max_coupons_per_order: number
}

export type InviteeRewardStatus = 'none' | 'pending' | 'issued' | 'void'

export interface ReferralInvitee {
  /** Masked email. */
  email: string
  registered_at: string
  reward_status: InviteeRewardStatus
  eligible_at: string | null
  issued_at: string | null
}

export type CouponStatus = 'available' | 'reserved' | 'used' | 'expired' | 'void'

export interface ReferralCoupon {
  id: number
  face_usd: number
  status: CouponStatus
  expires_at: string
  used_at: string | null
  /** In the order's gateway currency (not USD). */
  discount_amount: number | null
  discount_currency: string | null
  created_at: string
}

export interface AvailableCoupon {
  id: number
  face_usd: number
  expires_at: string
}

export interface AvailableCouponsResponse {
  items: AvailableCoupon[]
  max_coupons_per_order: number
}

export interface PageParams {
  page?: number
  page_size?: number
}

export async function getOverview(): Promise<ReferralOverview> {
  const { data } = await apiClient.get<ReferralOverview>('/referral/overview')
  return data
}

export async function listInvitees(params: PageParams = {}): Promise<PaginatedResponse<ReferralInvitee>> {
  const { data } = await apiClient.get<PaginatedResponse<ReferralInvitee>>('/referral/invitees', { params })
  return data
}

export async function listCoupons(
  params: PageParams & { status?: CouponStatus | '' } = {}
): Promise<PaginatedResponse<ReferralCoupon>> {
  const { data } = await apiClient.get<PaginatedResponse<ReferralCoupon>>('/referral/coupons', { params })
  return data
}

/** Coupons usable for a new order, sorted by expires_at ascending (earliest first). */
export async function listAvailableCoupons(): Promise<AvailableCouponsResponse> {
  const { data } = await apiClient.get<AvailableCouponsResponse>('/referral/coupons/available')
  return data
}

export const referralAPI = { getOverview, listInvitees, listCoupons, listAvailableCoupons }
export default referralAPI
