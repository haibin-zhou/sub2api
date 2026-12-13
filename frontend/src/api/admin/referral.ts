/**
 * Admin Referral (邀请裂变) API endpoints — super admin only.
 */
import { apiClient } from '../client'
import type { PaginatedResponse } from '@/types'

export type ReferralRewardStatus = 'pending' | 'issued' | 'void'
export type ReferralCouponStatus = 'available' | 'reserved' | 'used' | 'expired' | 'void'

export interface ReferralRewardView {
  id: number
  inviter_id: number
  inviter_email: string
  invitee_id: number
  invitee_email: string
  order_id: number
  order_completed_at: string
  eligible_at: string
  status: ReferralRewardStatus
  void_reason: string
  coupon_id: number | null
  created_at: string
}

export interface ReferralCouponView {
  id: number
  user_id: number
  user_email: string
  source: string
  source_ref_id: number | null
  face_usd: number
  status: ReferralCouponStatus
  expires_at: string
  order_id: number | null
  discount_amount: number | null
  discount_currency: string | null
  reserved_at: string | null
  used_at: string | null
  /** 作废原因（仅 void 状态有值） */
  void_reason?: string
  created_at: string
}

export interface ReferralSettings {
  enabled: boolean
  coupon_face_usd: number
  coupon_valid_days: number
  eligible_days: number
  max_coupons_per_order: number
  hkd_per_usd: number
  /** Read-only: last time the switch went from off to on. */
  enabled_since: string | null
}

export type ReferralSettingsUpdate = Partial<Omit<ReferralSettings, 'enabled_since'>>

export interface PageParams {
  page?: number
  page_size?: number
}

const BASE = '/admin/referral'

export async function listRewards(
  params: PageParams & { inviter_email?: string; status?: ReferralRewardStatus | '' } = {}
): Promise<PaginatedResponse<ReferralRewardView>> {
  const { data } = await apiClient.get<PaginatedResponse<ReferralRewardView>>(`${BASE}/rewards`, { params })
  return data
}

export async function voidReward(id: number, reason: string): Promise<{ id: number; status: 'void' }> {
  const { data } = await apiClient.post<{ id: number; status: 'void' }>(`${BASE}/rewards/${id}/void`, { reason })
  return data
}

export async function listCoupons(
  params: PageParams & { user_email?: string; status?: ReferralCouponStatus | '' } = {}
): Promise<PaginatedResponse<ReferralCouponView>> {
  const { data } = await apiClient.get<PaginatedResponse<ReferralCouponView>>(`${BASE}/coupons`, { params })
  return data
}

export async function voidCoupon(id: number, reason: string): Promise<{ id: number; status: 'void' }> {
  const { data } = await apiClient.post<{ id: number; status: 'void' }>(`${BASE}/coupons/${id}/void`, { reason })
  return data
}

export async function getSettings(): Promise<ReferralSettings> {
  const { data } = await apiClient.get<ReferralSettings>(`${BASE}/settings`)
  return data
}

/** Partial update: only the provided fields are changed. */
export async function saveSettings(req: ReferralSettingsUpdate): Promise<ReferralSettings> {
  const { data } = await apiClient.put<ReferralSettings>(`${BASE}/settings`, req)
  return data
}

export const referralAdminAPI = { listRewards, voidReward, listCoupons, voidCoupon, getSettings, saveSettings }
export default referralAdminAPI
