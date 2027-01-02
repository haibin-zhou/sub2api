/**
 * Admin Subscriptions API endpoints
 * Handles user subscription management for administrators
 */

import { apiClient } from '../client'
import type {
  UserSubscription,
  SubscriptionProgress,
  AssignSubscriptionRequest,
  BulkAssignSubscriptionRequest,
  ExtendSubscriptionRequest,
  PaginatedResponse
} from '@/types'

export type SubscriptionBulkAction = 'extend' | 'reset_quota' | 'revoke' | 'restore'

export interface SubscriptionBulkActionRequest {
  subscription_ids: number[]
  action: SubscriptionBulkAction
  days?: number
  daily?: boolean
  weekly?: boolean
  monthly?: boolean
}

export interface SubscriptionBulkActionResult {
  success_count: number
  failed_count: number
  results: Array<{ subscription_id: number; success: boolean; error?: string }>
}

export interface BulkAssignSubscriptionResult {
  success_count: number
  created_count: number
  reused_count: number
  failed_count: number
  subscriptions: UserSubscription[]
  errors: string[]
  statuses?: Record<string, 'created' | 'reused' | 'failed'>
}

export async function bulkAction(
  request: SubscriptionBulkActionRequest,
  idempotencyKey: string
): Promise<SubscriptionBulkActionResult> {
  const { data } = await apiClient.post<SubscriptionBulkActionResult>(
    '/admin/subscriptions/bulk-action',
    request,
    { headers: { 'Idempotency-Key': idempotencyKey } }
  )
  return data
}

/**
 * List all subscriptions with pagination
 * @param page - Page number (default: 1)
 * @param pageSize - Items per page (default: 20)
 * @param filters - Optional filters (status, user_id, group_id, sort_by, sort_order)
 * @returns Paginated list of subscriptions
 */
export async function list(
  page: number = 1,
  pageSize: number = 20,
  filters?: {
    status?: 'active' | 'expired' | 'revoked' | 'suspended'
    user_id?: number
    group_id?: number
    platform?: string
    sort_by?: string
    sort_order?: 'asc' | 'desc'
  },
  options?: {
    signal?: AbortSignal
  }
): Promise<PaginatedResponse<UserSubscription>> {
  const { data } = await apiClient.get<PaginatedResponse<UserSubscription>>(
    '/admin/subscriptions',
    {
      params: {
        page,
        page_size: pageSize,
        ...filters
      },
      signal: options?.signal
    }
  )
  return data
}

/**
 * Get subscription by ID
 * @param id - Subscription ID
 * @returns Subscription details
 */
export async function getById(id: number): Promise<UserSubscription> {
  const { data } = await apiClient.get<UserSubscription>(`/admin/subscriptions/${id}`)
  return data
}

/**
 * Get subscription progress
 * @param id - Subscription ID
 * @returns Subscription progress with usage stats
 */
export async function getProgress(id: number): Promise<SubscriptionProgress> {
  const { data } = await apiClient.get<SubscriptionProgress>(`/admin/subscriptions/${id}/progress`)
  return data
}

/**
 * Assign subscription to user
 * @param request - Assignment request
 * @returns Created subscription
 */
export async function assign(request: AssignSubscriptionRequest): Promise<UserSubscription> {
  const { data } = await apiClient.post<UserSubscription>('/admin/subscriptions/assign', request)
  return data
}

/**
 * Bulk assign subscriptions to multiple users
 * @param request - Bulk assignment request
 * @returns Per-user assignment outcomes and created or reused subscriptions
 */
export async function bulkAssign(
  request: BulkAssignSubscriptionRequest
): Promise<BulkAssignSubscriptionResult> {
  const { data } = await apiClient.post<BulkAssignSubscriptionResult>(
    '/admin/subscriptions/bulk-assign',
    request
  )
  return data
}

/**
 * Extend subscription validity
 * @param id - Subscription ID
 * @param request - Extension request with days
 * @returns Updated subscription
 */
export async function extend(
  id: number,
  request: ExtendSubscriptionRequest
): Promise<UserSubscription> {
  const { data } = await apiClient.post<UserSubscription>(
    `/admin/subscriptions/${id}/extend`,
    request
  )
  return data
}

/**
 * Revoke subscription
 * @param id - Subscription ID
 * @returns Success confirmation
 */
export async function revoke(id: number): Promise<{ message: string }> {
  const { data } = await apiClient.post<{ message: string }>(`/admin/subscriptions/${id}/revoke`)
  return data
}

/**
 * Restore revoked subscription
 * @param id - Subscription ID
 * @returns Restored subscription
 */
export async function restore(id: number): Promise<UserSubscription> {
  const { data } = await apiClient.post<UserSubscription>(`/admin/subscriptions/${id}/restore`)
  return data
}

/**
 * Reset daily, weekly, and/or monthly usage quota for a subscription
 * @param id - Subscription ID
 * @param options - Which windows to reset
 * @returns Updated subscription
 */
export async function resetQuota(
  id: number,
  options: { daily: boolean; weekly: boolean; monthly: boolean }
): Promise<UserSubscription> {
  const { data } = await apiClient.post<UserSubscription>(
    `/admin/subscriptions/${id}/reset-quota`,
    options
  )
  return data
}

/**
 * List subscriptions by group
 * @param groupId - Group ID
 * @param page - Page number
 * @param pageSize - Items per page
 * @returns Paginated list of subscriptions in the group
 */
export async function listByGroup(
  groupId: number,
  page: number = 1,
  pageSize: number = 20
): Promise<PaginatedResponse<UserSubscription>> {
  const { data } = await apiClient.get<PaginatedResponse<UserSubscription>>(
    `/admin/groups/${groupId}/subscriptions`,
    {
      params: { page, page_size: pageSize }
    }
  )
  return data
}

/**
 * List subscriptions by user
 * @param userId - User ID
 * @param page - Page number
 * @param pageSize - Items per page
 * @returns Paginated list of user's subscriptions
 */
export async function listByUser(
  userId: number,
  page: number = 1,
  pageSize: number = 20
): Promise<PaginatedResponse<UserSubscription>> {
  const { data } = await apiClient.get<PaginatedResponse<UserSubscription>>(
    `/admin/users/${userId}/subscriptions`,
    {
      params: { page, page_size: pageSize }
    }
  )
  return data
}

// ---- 到期提醒页（用户管理 → 到期提醒）----

export interface OpsAccountStats {
  total: number
  active: number
  error: number
  disabled: number
  idle_7d: number
  idle_ratio: number
}

export interface OpsRevenue {
  paying_users: number
  paid_orders: number
  total_amount: Record<string, number>
}

/** 运营统计；revenue 仅超级管理员返回 */
export interface SubscriptionOpsOverview {
  accounts: OpsAccountStats
  expiring_soon: number
  revenue?: OpsRevenue
}

export interface ExpiringSubscription {
  id: number
  user_id: number
  user_email: string
  username: string
  group_id: number
  group_name: string
  starts_at: string
  expires_at: string
  remaining_seconds: number
  weekly_usage_usd: number
}

export async function getOpsOverview(): Promise<SubscriptionOpsOverview> {
  const { data } = await apiClient.get<SubscriptionOpsOverview>('/admin/subscriptions/ops/overview')
  return data
}

/** 未来 7 天到期的订阅，最快到期在前 */
export async function listExpiring(page: number = 1, pageSize: number = 20): Promise<PaginatedResponse<ExpiringSubscription>> {
  const { data } = await apiClient.get<PaginatedResponse<ExpiringSubscription>>('/admin/subscriptions/ops/expiring', {
    params: { page, page_size: pageSize }
  })
  return data
}

// ---- 席位池（到期提醒页）----

export type SeatPoolMode = 'off' | 'dry_run' | 'on'
export type SeatTier = 'standard' | 'premium'
export type SeatUnavailableReason =
  | ''
  | 'auth_error'
  | 'disabled'
  | 'no_proxy'
  | 'unschedulable'
  | 'rate_limited'
  | 'temp_unavailable'
  | 'multi_group'
export type SeatRecordStatus = 'dry_run' | 'open' | 'allocated' | 'manual'
/** reclaim = 到期回收 / 续费补回；provision = 新客户开通 */
export type SeatRecordKind = 'reclaim' | 'provision'

export interface SeatPoolTier {
  tier: SeatTier
  group_id: number | null
  group_name: string
  problem: '' | 'missing' | 'duplicate' | 'invalid'
  total: number
  available: number
}

/** available = 池中可分配；unavailable = 池中但有问题；ungrouped = 未入池 */
export type SeatIdleState = 'available' | 'unavailable' | 'ungrouped'

export interface SeatIdleAccount {
  id: number
  name: string
  /** 未入池的账号没有档位 */
  tier: SeatTier | ''
  state: SeatIdleState
  notes: string
  reason: SeatUnavailableReason
  usage_7d_percent: number | null
  entered_at: string | null
}

export interface SeatIdleQuery {
  page: number
  page_size: number
  state?: SeatIdleState
  tier?: SeatTier
  search?: string
}

export interface SeatPoolSummary {
  total: number
  in_use: number
  /** 使用中的账号里，客户已到期、尚未回收的 */
  expired: number
  available: number
  unavailable: number
  ungrouped: number
}

export interface SeatPoolPending {
  group_id: number
  group_name: string
  user_id: number
  user_email: string
  tier: SeatTier
  kind: SeatRecordKind
  missing: number
  waiting_since: string
}

export interface SeatPoolRecord {
  id: number
  group_id: number
  group_name: string
  tier: SeatTier
  status: SeatRecordStatus
  kind: SeatRecordKind
  /** 新开通记录没有原账号和到期时间 */
  account_id: number | null
  account_name: string
  allocated_account_id: number | null
  allocated_account_name: string
  subscription_expires_at: string | null
  settled_at: string | null
  created_at: string
}

export interface SeatPoolOverview {
  mode: SeatPoolMode
  /** 新客户自动开通开关 */
  provision_enabled: boolean
  /** 同时控制两个开关的修改权限 */
  can_change_mode: boolean
  summary: SeatPoolSummary
  tiers: SeatPoolTier[]
  pending: SeatPoolPending[]
  records: SeatPoolRecord[]
}

export async function getSeatPool(): Promise<SeatPoolOverview> {
  const { data } = await apiClient.get<SeatPoolOverview>('/admin/subscriptions/ops/seat-pool')
  return data
}

/** 分页查询闲置账号 */
export async function listIdleAccounts(params: SeatIdleQuery): Promise<PaginatedResponse<SeatIdleAccount>> {
  const { data } = await apiClient.get<PaginatedResponse<SeatIdleAccount>>('/admin/subscriptions/ops/seat-pool/accounts', { params })
  return data
}

/** 仅超级管理员 */
export async function setSeatPoolMode(mode: SeatPoolMode): Promise<{ mode: SeatPoolMode }> {
  const { data } = await apiClient.put<{ mode: SeatPoolMode }>('/admin/subscriptions/ops/seat-pool/mode', { mode })
  return data
}

/** 仅超级管理员 */
export async function setSeatPoolProvision(enabled: boolean): Promise<{ enabled: boolean }> {
  const { data } = await apiClient.put<{ enabled: boolean }>('/admin/subscriptions/ops/seat-pool/provision', { enabled })
  return data
}

/** 账号入池后的结果：本次分到账号的客户，以及已付款但需人工核对的客户 */
export interface SeatPoolMoveResult {
  account_id: number
  group_id: number
  assigned: { group_id: number; group_name: string; user_email: string; accounts: number }[]
  review: {
    subscription_id: number
    user_id: number
    user_email: string
    group_name: string
    review: 'multiple_orders' | 'existing_seat' | 'order_status'
  }[]
}

/** 把未分组账号移入对应档位的空闲池，并立即分配给等号的付费客户 */
export async function moveToSeatPool(accountId: number, tier: SeatTier): Promise<SeatPoolMoveResult> {
  const { data } = await apiClient.post<SeatPoolMoveResult>(
    `/admin/subscriptions/ops/seat-pool/accounts/${accountId}`,
    { tier }
  )
  return data
}

export const subscriptionsAPI = {
  list,
  getById,
  getProgress,
  assign,
  bulkAssign,
  bulkAction,
  extend,
  revoke,
  restore,
  resetQuota,
  listByGroup,
  listByUser,
  getOpsOverview,
  listExpiring,
  getSeatPool,
  listIdleAccounts,
  setSeatPoolMode,
  setSeatPoolProvision,
  moveToSeatPool
}

export default subscriptionsAPI
