/**
 * Distributor (channel commission) user-side API
 */
import { apiClient } from './client'
import type { PaginatedResponse } from '@/types'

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

export const distributorAPI = { getOverview, listCommissions, listStatements, getStatement }
export default distributorAPI
