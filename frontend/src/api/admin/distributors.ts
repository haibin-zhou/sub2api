/**
 * Admin Distribution (渠道分销佣金) API endpoints
 */

import { apiClient } from '../client'
import type { PaginatedResponse } from '@/types'
import type { CommissionKind, RenewalRule } from '../distributor'

export type { CommissionKind, RenewalRule }

export type DistributorKind = 'blogger' | 'teacher' | 'other'
export type DistributorStatus = 'active' | 'suspended'
export type CommissionStatus = 'pending' | 'billed' | 'settled' | 'void'
export type StatementStatus = 'unpaid' | 'paid'
export type CommissionTier = 'low' | 'high'

export interface DistributorView {
  user_id: number
  email: string
  username: string
  status: DistributorStatus
  kind: DistributorKind
  display_name: string
  notes: string
  low_amount_usd: number | null
  high_amount_usd: number | null
  effective_low_usd: number
  effective_high_usd: number
  aff_code: string
  invitee_count: number
  converted_count: number
  pending_usd: number
  unpaid_usd: number
  paid_usd: number
  certified_at: string
  parent_id: number | null
  parent_email: string
  parent_display_name: string
  level: number
  child_count: number
  suspended_by_admin: boolean
  /** 自身设置；null = 一级跟随默认 / 二级不返 */
  renewal?: RenewalRule | null
  effective_renewal?: RenewalRule
}

export interface DistributorWriteRequest {
  status?: DistributorStatus
  kind?: DistributorKind
  display_name: string
  notes: string
  low_amount_usd?: number | null
  high_amount_usd?: number | null
  renewal?: RenewalRule | null
}

export interface CertifyDistributorRequest extends DistributorWriteRequest {
  user_id: number
}

export interface CommissionView {
  id: number
  distributor_id: number
  distributor_email: string
  invitee_user_id: number
  invitee_email: string
  order_id: number
  plan_id: number
  plan_name: string
  tier: CommissionTier
  amount_usd: number
  order_completed_at: string
  eligible_at: string
  status: CommissionStatus
  void_reason: string
  statement_id: number | null
  statement_period: string
  role?: 'direct' | 'parent'
  kind?: CommissionKind
  source_distributor_name?: string
}

export interface StatementAdjustment {
  amount_usd: number
  reason: string
  by: number
  at: string
}

export interface StatementView {
  id: number
  distributor_id: number
  distributor_email: string
  period: string
  settle_date: string
  commission_count: number
  commission_usd: number
  adjustment_usd: number
  total_usd: number
  adjustments: StatementAdjustment[]
  status: StatementStatus
  paid_at: string | null
  balance_record_id: number | null
  items?: CommissionView[]
}

export interface ConfirmBatchItem {
  id: number
  success: boolean
  total_usd?: number
  reason?: string
  message?: string
}

export interface ConfirmBatchResult {
  results: ConfirmBatchItem[]
  succeeded: number
  failed: number
}

export interface DistributionSettings {
  enabled: boolean
  default_low_usd: number
  default_high_usd: number
  eligible_days: number
  plan_tiers: Record<string, CommissionTier>
  holidays: string[]
  extra_workdays: string[]
  renewal?: RenewalRule
  /** 只读：比例续订返佣折算港币使用的汇率 */
  hkd_per_usd?: number
}

export interface SettlementRunResult {
  period: string
  settle_date: string
  statements: number
  billed: number
  voided: number
  partial_failure: boolean
  error?: string
}

export interface PageParams {
  page?: number
  page_size?: number
}

export interface StatementFilter {
  period?: string
  status?: StatementStatus | ''
  distributor_id?: number
}

const BASE = '/admin/distribution'

export async function listDistributors(
  params: PageParams & { search?: string } = {}
): Promise<PaginatedResponse<DistributorView>> {
  const { data } = await apiClient.get<PaginatedResponse<DistributorView>>(`${BASE}/distributors`, { params })
  return data
}

export async function certify(req: CertifyDistributorRequest): Promise<DistributorView> {
  const { data } = await apiClient.post<DistributorView>(`${BASE}/distributors`, req)
  return data
}

export async function update(userId: number, req: DistributorWriteRequest): Promise<DistributorView> {
  const { data } = await apiClient.put<DistributorView>(`${BASE}/distributors/${userId}`, req)
  return data
}

export async function setStatus(userId: number, status: DistributorStatus): Promise<DistributorView> {
  const { data } = await apiClient.put<DistributorView>(`${BASE}/distributors/${userId}/status`, { status })
  return data
}

export async function bindInvitee(
  userId: number,
  inviteeUserId: number
): Promise<{ distributor_id: number; invitee_user_id: number }> {
  const { data } = await apiClient.post<{ distributor_id: number; invitee_user_id: number }>(
    `${BASE}/distributors/${userId}/bind-invitee`,
    { invitee_user_id: inviteeUserId }
  )
  return data
}

export async function listCommissions(
  params: PageParams & { distributor_id?: number; status?: CommissionStatus | '' } = {}
): Promise<PaginatedResponse<CommissionView>> {
  const { data } = await apiClient.get<PaginatedResponse<CommissionView>>(`${BASE}/commissions`, { params })
  return data
}

export async function voidCommission(id: number, reason: string): Promise<{ id: number; status: 'void' }> {
  const { data } = await apiClient.post<{ id: number; status: 'void' }>(`${BASE}/commissions/${id}/void`, { reason })
  return data
}

export async function listStatements(
  params: PageParams & StatementFilter = {}
): Promise<PaginatedResponse<StatementView>> {
  const { data } = await apiClient.get<PaginatedResponse<StatementView>>(`${BASE}/statements`, { params })
  return data
}

export async function getStatement(id: number): Promise<StatementView> {
  const { data } = await apiClient.get<StatementView>(`${BASE}/statements/${id}`)
  return data
}

export async function addAdjustment(id: number, amountUsd: number, reason: string): Promise<StatementView> {
  const { data } = await apiClient.post<StatementView>(`${BASE}/statements/${id}/adjustments`, {
    amount_usd: amountUsd,
    reason
  })
  return data
}

export async function confirmStatement(id: number): Promise<StatementView> {
  const { data } = await apiClient.post<StatementView>(`${BASE}/statements/${id}/confirm`)
  return data
}

export async function confirmBatch(ids: number[]): Promise<ConfirmBatchResult> {
  const { data } = await apiClient.post<ConfirmBatchResult>(`${BASE}/statements/confirm-batch`, { ids })
  return data
}

/** Path (relative to the API base) of the CSV export endpoint, including the query string. */
export function exportStatementsUrl(filter: StatementFilter = {}): string {
  const qs = new URLSearchParams()
  if (filter.period) qs.set('period', filter.period)
  if (filter.status) qs.set('status', filter.status)
  if (filter.distributor_id) qs.set('distributor_id', String(filter.distributor_id))
  const s = qs.toString()
  return `${BASE}/statements/export${s ? `?${s}` : ''}`
}

/** Download the CSV export as a Blob (authenticated through the API client). */
export async function exportStatements(filter: StatementFilter = {}): Promise<Blob> {
  const response = await apiClient.get(exportStatementsUrl(filter), { responseType: 'blob' })
  return response.data
}

export async function getSettings(): Promise<DistributionSettings> {
  const { data } = await apiClient.get<DistributionSettings>(`${BASE}/settings`)
  return data
}

export async function saveSettings(req: Partial<DistributionSettings>): Promise<DistributionSettings> {
  const { data } = await apiClient.put<DistributionSettings>(`${BASE}/settings`, req)
  return data
}

export async function runSettlement(settleDate?: string): Promise<SettlementRunResult> {
  const { data } = await apiClient.post<SettlementRunResult>(
    `${BASE}/settlement/run`,
    settleDate ? { settle_date: settleDate } : {}
  )
  return data
}

export const distributorsAdminAPI = {
  listDistributors,
  certify,
  update,
  setStatus,
  bindInvitee,
  listCommissions,
  voidCommission,
  listStatements,
  getStatement,
  addAdjustment,
  confirmStatement,
  confirmBatch,
  exportStatementsUrl,
  exportStatements,
  getSettings,
  saveSettings,
  runSettlement
}

export default distributorsAdminAPI
