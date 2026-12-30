import { salesAPI } from '@/api/sales'
import { salesAdminAPI } from '@/api/admin/sales'
import type { CustomerAdapter, OwnerChoice, ReviewAdapter } from './types'

export async function loadDistributorOwners(): Promise<OwnerChoice[]> {
  const options = await salesAPI.getOwnerOptions()
  return options.map((o) => ({ id: o.id, name: o.name, level: o.level, isMine: o.is_mine || o.is_self }))
}

export async function loadAdminOwners(): Promise<OwnerChoice[]> {
  const owners = await salesAdminAPI.listOwners()
  return owners
    .filter((o) => o.status === 'active')
    .map((o) => ({ id: o.id, name: o.name || o.email, level: o.level, isMine: true }))
}

export const distributorReviewAdapter: ReviewAdapter = {
  list: (params) => salesAPI.listReviews(params),
  approve: (userId, ownerId) => salesAPI.approveReview(userId, ownerId),
  reject: (userId, reason) => salesAPI.rejectReview(userId, reason),
  loadOwners: loadDistributorOwners
}

export const adminReviewAdapter: ReviewAdapter = {
  list: (params) => salesAdminAPI.listReviews(params),
  approve: (userId, ownerId) => salesAdminAPI.approveReview(userId, ownerId),
  reject: (userId, reason) => salesAdminAPI.rejectReview(userId, reason),
  loadOwners: loadAdminOwners
}

export const distributorCustomerAdapter: CustomerAdapter = {
  list: (params) => salesAPI.listCustomers(params),
  async changeOwner(userIds, ownerId, reason) {
    // 销售经理端只支持单个修改，且不能清空归属
    await salesAPI.changeCustomerOwner(userIds[0], ownerId as number, reason)
    return { updated: 1, failed: [] }
  },
  loadOwners: loadDistributorOwners
}

export const adminCustomerAdapter: CustomerAdapter = {
  list: (params) => salesAdminAPI.listCustomers(params),
  changeOwner: (userIds, ownerId, reason) => salesAdminAPI.changeOwners(userIds, ownerId, reason),
  history: (userId) => salesAdminAPI.listOwnerChanges(userId),
  loadOwners: loadAdminOwners
}
