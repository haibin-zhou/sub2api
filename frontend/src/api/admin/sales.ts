/**
 * Admin 销售归属与注册审核接口（/admin/sales，运营管理员不开放）。
 */
import { apiClient } from '../client'
import type { PaginatedResponse } from '@/types'
import type { CustomerItem, CustomerListParams, ReviewItem, ReviewListParams } from '../sales'

export interface SalesOwner {
  id: number
  name: string
  email: string
  level: number
  parent_id: number | null
  status: 'active' | 'suspended'
}

export interface OwnerMapEntry {
  owner_id: number
  owner_name: string
  manager_id: number | null
  manager_name: string
}

export interface OwnerChangeResult {
  updated: number
  failed: { user_id: number; code: string; message: string }[]
}

export interface OwnerChange {
  id: number
  from_owner_id: number | null
  from_name: string
  to_owner_id: number | null
  to_name: string
  source: 'migrate' | 'register' | 'review' | 'manager' | 'admin'
  actor_id: number | null
  actor_name: string
  reason: string
  effective_at: string
}

export interface RegistrationSettings {
  review_enabled: boolean
  invite_required: boolean
  auto_approve: boolean
  remind_minutes: number
  admin_emails: string[]
  contact_wechat: string
  contact_wechat_qr: string
}

export async function listReviews(params: ReviewListParams): Promise<PaginatedResponse<ReviewItem>> {
  const { data } = await apiClient.get<PaginatedResponse<ReviewItem>>('/admin/sales/reviews', { params })
  return data
}

export async function getPendingCount(): Promise<number> {
  const { data } = await apiClient.get<{ count: number }>('/admin/sales/reviews/pending-count')
  return data?.count ?? 0
}

export async function approveReview(userId: number, ownerId?: number): Promise<ReviewItem> {
  const { data } = await apiClient.post<ReviewItem>(`/admin/sales/reviews/${userId}/approve`, ownerId ? { owner_id: ownerId } : {})
  return data
}

export async function rejectReview(userId: number, reason: string): Promise<ReviewItem> {
  const { data } = await apiClient.post<ReviewItem>(`/admin/sales/reviews/${userId}/reject`, { reason })
  return data
}

export async function listOwners(): Promise<SalesOwner[]> {
  const { data } = await apiClient.get<SalesOwner[]>('/admin/sales/owners')
  return data || []
}

export async function listCustomers(params: CustomerListParams): Promise<PaginatedResponse<CustomerItem>> {
  const { data } = await apiClient.get<PaginatedResponse<CustomerItem>>('/admin/sales/customers', { params })
  return data
}

export async function getOwnerMap(userIds: number[]): Promise<Record<string, OwnerMapEntry>> {
  // 后端限制一次最多 200 个
  const result: Record<string, OwnerMapEntry> = {}
  for (let i = 0; i < userIds.length; i += 200) {
    const { data } = await apiClient.post<Record<string, OwnerMapEntry>>('/admin/sales/customers/owner-map', {
      user_ids: userIds.slice(i, i + 200)
    })
    Object.assign(result, data || {})
  }
  return result
}

export async function changeOwners(userIds: number[], ownerId: number | null, reason: string): Promise<OwnerChangeResult> {
  const { data } = await apiClient.put<OwnerChangeResult>('/admin/sales/customers/owner', {
    user_ids: userIds,
    owner_id: ownerId,
    reason
  })
  return data
}

export async function listOwnerChanges(userId: number): Promise<OwnerChange[]> {
  const { data } = await apiClient.get<OwnerChange[]>(`/admin/sales/customers/${userId}/changes`)
  return data || []
}

export async function getSettings(): Promise<RegistrationSettings> {
  const { data } = await apiClient.get<RegistrationSettings>('/admin/sales/settings')
  return data
}

export async function updateSettings(req: RegistrationSettings): Promise<RegistrationSettings> {
  const { data } = await apiClient.put<RegistrationSettings>('/admin/sales/settings', req)
  return data
}

export const salesAdminAPI = {
  listReviews,
  getPendingCount,
  approveReview,
  rejectReview,
  listOwners,
  listCustomers,
  getOwnerMap,
  changeOwners,
  listOwnerChanges,
  getSettings,
  updateSettings
}
export default salesAdminAPI
