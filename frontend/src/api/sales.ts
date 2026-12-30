/**
 * 销售归属与注册审核：客户（待审核）与分销商端接口。
 */
import { apiClient } from './client'
import type { PaginatedResponse } from '@/types'

export type ReviewStatus = 'pending' | 'approved' | 'rejected'

export interface SalesContact {
  wechat: string
  wechat_qr: string
}

export interface RegistrationReview {
  status: 'none' | ReviewStatus
  submitted_at?: string | null
  reject_reason?: string
  wechat?: string
  contact?: SalesContact & { name: string }
}

export interface ReviewItem {
  user_id: number
  email: string
  wechat: string
  status: ReviewStatus
  invite_code: string
  inviter_email: string
  owner_id: number | null
  owner_name: string
  manager_id: number | null
  manager_name: string
  auto_approved: boolean
  submitted_at: string | null
  reviewed_at: string | null
  reviewed_by_name: string
  reject_reason: string
}

export interface CustomerItem {
  user_id: number
  email: string
  email_masked: boolean
  wechat: string
  status: string
  registered_at: string
  owner_id: number | null
  owner_name: string
  manager_id: number | null
  manager_name: string
  can_change_owner: boolean
  paid_orders: number
  paid_total_hkd: number
  last_paid_at: string | null
  subscriptions: { plan: string; expires_at: string }[] | null
}

export interface OwnerOption {
  id: number
  name: string
  level: number
  is_self: boolean
  is_mine: boolean
}

export interface ReviewListParams {
  status?: ReviewStatus
  keyword?: string
  unassigned?: boolean
  page?: number
  page_size?: number
}

export interface CustomerListParams {
  owner_id?: number
  unassigned?: boolean
  keyword?: string
  page?: number
  page_size?: number
}

export async function getRegistrationReview(): Promise<RegistrationReview> {
  const { data } = await apiClient.get<RegistrationReview>('/user/registration-review')
  return data
}

export async function resubmitRegistrationReview(req: { wechat: string; invite_code?: string }): Promise<RegistrationReview> {
  const { data } = await apiClient.post<RegistrationReview>('/user/registration-review/resubmit', req)
  return data
}

export async function listReviews(params: ReviewListParams): Promise<PaginatedResponse<ReviewItem>> {
  const { data } = await apiClient.get<PaginatedResponse<ReviewItem>>('/distributor/reviews', { params })
  return data
}

export async function getPendingCount(): Promise<number> {
  const { data } = await apiClient.get<{ count: number }>('/distributor/reviews/pending-count')
  return data?.count ?? 0
}

export async function approveReview(userId: number, ownerId?: number): Promise<ReviewItem> {
  const { data } = await apiClient.post<ReviewItem>(`/distributor/reviews/${userId}/approve`, ownerId ? { owner_id: ownerId } : {})
  return data
}

export async function rejectReview(userId: number, reason: string): Promise<ReviewItem> {
  const { data } = await apiClient.post<ReviewItem>(`/distributor/reviews/${userId}/reject`, { reason })
  return data
}

export async function listCustomers(params: CustomerListParams): Promise<PaginatedResponse<CustomerItem>> {
  const { data } = await apiClient.get<PaginatedResponse<CustomerItem>>('/distributor/customers', { params })
  return data
}

export async function changeCustomerOwner(userId: number, ownerId: number, reason: string): Promise<CustomerItem | null> {
  const { data } = await apiClient.put<CustomerItem | null>(`/distributor/customers/${userId}/owner`, { owner_id: ownerId, reason })
  return data
}

export async function getOwnerOptions(): Promise<OwnerOption[]> {
  const { data } = await apiClient.get<OwnerOption[]>('/distributor/owner-options')
  return data || []
}

export async function getContact(): Promise<SalesContact> {
  const { data } = await apiClient.get<SalesContact>('/distributor/contact')
  return data
}

export async function updateContact(req: SalesContact): Promise<SalesContact> {
  const { data } = await apiClient.put<SalesContact>('/distributor/contact', req)
  return data
}

export const salesAPI = {
  getRegistrationReview,
  resubmitRegistrationReview,
  listReviews,
  getPendingCount,
  approveReview,
  rejectReview,
  listCustomers,
  changeCustomerOwner,
  getOwnerOptions,
  getContact,
  updateContact
}
export default salesAPI
