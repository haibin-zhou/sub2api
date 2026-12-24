/**
 * Distributor (channel commission) user-side API
 */
import { apiClient } from './client'
import type { PaginatedResponse } from '@/types'

export type RenewalMode = 'none' | 'fixed' | 'percent'

/** 续订返佣规则；不属于当前方式的字段为 null。 */
export interface RenewalRule {
  mode: RenewalMode
  low_usd: number | null
  high_usd: number | null
  percent: number | null
}

export type CommissionKind = 'first' | 'renewal'

export interface DistributorOverview {
  is_distributor: boolean
  status?: 'active' | 'suspended'
  aff_code?: string
  invitee_count: number
  converted_count: number
  pending_usd: number
  unpaid_usd: number
  paid_usd: number
  low_usd: number
  high_usd: number
  eligible_days: number
  /** 1 = 一级分销商，2 = 二级分销商 */
  level?: number
  /** 启用中的一级分销商 */
  can_manage_children?: boolean
  /** 自身有效的续订返佣规则 */
  renewal?: RenewalRule
  /** 直接客户产生的未作废续订佣金笔数 */
  renewal_count?: number
}

export type CommissionRole = 'direct' | 'parent'

export interface ChildDistributor {
  user_id: number
  email: string
  display_name: string
  status: 'active' | 'suspended'
  suspended_by_admin: boolean
  low_amount_usd: number
  high_amount_usd: number
  effective_low_usd: number
  effective_high_usd: number
  aff_code: string
  invitee_count: number
  converted_count: number
  parent_income_usd: number
  created_at: string
  renewal?: RenewalRule
}

export interface CreateChildRequest {
  email: string
  display_name: string
  low_amount_usd: number
  high_amount_usd: number
  renewal?: RenewalRule
}

export interface UpdateChildRequest {
  display_name?: string
  low_amount_usd?: number
  high_amount_usd?: number
  status?: 'active' | 'suspended'
  renewal?: RenewalRule
}

export type CommissionStatus = 'pending' | 'billed' | 'settled' | 'void'

export interface DistributorCommission {
  id: number
  invitee_email: string
  plan_id?: number
  plan_name: string
  tier: 'low' | 'high'
  amount_usd: number
  order_completed_at: string
  eligible_at: string
  status: CommissionStatus
  void_reason?: string
  statement_id?: number | null
  statement_period?: string
  role?: CommissionRole
  kind?: CommissionKind
  source_distributor_name?: string
}

export interface StatementAdjustment {
  amount_usd: number
  reason: string
  /** Admin-only; omitted from distributor-facing responses. */
  by?: number
  at: string
}

export interface DistributorStatement {
  id: number
  period: string
  settle_date?: string
  commission_count: number
  commission_usd?: number
  adjustment_usd?: number
  total_usd: number
  adjustments: StatementAdjustment[]
  status: 'unpaid' | 'paid'
  paid_at?: string | null
  items?: DistributorCommission[]
}

export async function getOverview(): Promise<DistributorOverview> {
  const { data } = await apiClient.get<DistributorOverview>('/distributor/overview')
  return data
}

export async function listCommissions(params: {
  status?: string
  page?: number
  page_size?: number
} = {}): Promise<PaginatedResponse<DistributorCommission>> {
  const { data } = await apiClient.get<PaginatedResponse<DistributorCommission>>('/distributor/commissions', { params })
  return data
}

export async function listStatements(params: {
  status?: string
  period?: string
  page?: number
  page_size?: number
} = {}): Promise<PaginatedResponse<DistributorStatement>> {
  const { data } = await apiClient.get<PaginatedResponse<DistributorStatement>>('/distributor/statements', { params })
  return data
}

export async function getStatement(id: number): Promise<DistributorStatement> {
  const { data } = await apiClient.get<DistributorStatement>(`/distributor/statements/${id}`)
  return data
}

export async function listChildren(params: {
  page?: number
  page_size?: number
} = {}): Promise<PaginatedResponse<ChildDistributor>> {
  const { data } = await apiClient.get<PaginatedResponse<ChildDistributor>>('/distributor/children', { params })
  return data
}

export async function createChild(req: CreateChildRequest): Promise<ChildDistributor> {
  const { data } = await apiClient.post<ChildDistributor>('/distributor/children', req)
  return data
}

export async function updateChild(userId: number, req: UpdateChildRequest): Promise<ChildDistributor> {
  const { data } = await apiClient.put<ChildDistributor>(`/distributor/children/${userId}`, req)
  return data
}

export const distributorAPI = {
  getOverview,
  listCommissions,
  listStatements,
  getStatement,
  listChildren,
  createChild,
  updateChild
}
export default distributorAPI
