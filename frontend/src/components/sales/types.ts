import type { CustomerItem, CustomerListParams, ReviewItem, ReviewListParams } from '@/api/sales'
import type { OwnerChange, OwnerChangeResult } from '@/api/admin/sales'
import type { PaginatedResponse } from '@/types'

/** 归属下拉的统一选项。isMine=false 表示转出后操作人将看不到该客户。 */
export interface OwnerChoice {
  id: number
  name: string
  level: number
  isMine: boolean
}

export interface ReviewAdapter {
  list: (params: ReviewListParams) => Promise<PaginatedResponse<ReviewItem>>
  approve: (userId: number, ownerId?: number) => Promise<unknown>
  reject: (userId: number, reason: string) => Promise<unknown>
  loadOwners: () => Promise<OwnerChoice[]>
}

export interface CustomerAdapter {
  list: (params: CustomerListParams) => Promise<PaginatedResponse<CustomerItem>>
  changeOwner: (userIds: number[], ownerId: number | null, reason: string) => Promise<OwnerChangeResult>
  loadOwners: () => Promise<OwnerChoice[]>
  history?: (userId: number) => Promise<OwnerChange[]>
}
