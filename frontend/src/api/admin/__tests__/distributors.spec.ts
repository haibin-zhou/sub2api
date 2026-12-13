import { beforeEach, describe, expect, it, vi } from 'vitest'

const { get, post, put } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))

vi.mock('@/api/client', () => ({ apiClient: { get, post, put } }))

import { distributorsAdminAPI } from '@/api/admin/distributors'

describe('distributorsAdminAPI', () => {
  beforeEach(() => {
    get.mockReset()
    post.mockReset()
    put.mockReset()
  })

  it('confirmBatch posts ids', async () => {
    post.mockResolvedValue({ data: { results: [], succeeded: 0, failed: 0 } })
    await distributorsAdminAPI.confirmBatch([1, 2])
    expect(post).toHaveBeenCalledWith('/admin/distribution/statements/confirm-batch', { ids: [1, 2] })
  })

  it('runSettlement posts settle_date', async () => {
    post.mockResolvedValue({ data: { period: '2026-12', statements: 1, billed: 1, voided: 0, partial_failure: false } })
    const res = await distributorsAdminAPI.runSettlement('2026-12-31')
    expect(post).toHaveBeenCalledWith('/admin/distribution/settlement/run', { settle_date: '2026-12-31' })
    expect(res.billed).toBe(1)
  })

  it('lists distributors and commissions with params', async () => {
    get.mockResolvedValue({ data: { items: [], total: 0 } })
    await distributorsAdminAPI.listDistributors({ search: 'a', page: 2, page_size: 10 })
    expect(get).toHaveBeenCalledWith('/admin/distribution/distributors', { params: { search: 'a', page: 2, page_size: 10 } })
    await distributorsAdminAPI.listCommissions({ distributor_id: 3, status: 'pending' })
    expect(get).toHaveBeenCalledWith('/admin/distribution/commissions', { params: { distributor_id: 3, status: 'pending' } })
  })

  it('certify / update / bindInvitee / voidCommission use the right routes', async () => {
    post.mockResolvedValue({ data: {} })
    put.mockResolvedValue({ data: {} })
    await distributorsAdminAPI.certify({ user_id: 1, display_name: 'x', notes: '' })
    expect(post).toHaveBeenCalledWith('/admin/distribution/distributors', { user_id: 1, display_name: 'x', notes: '' })
    await distributorsAdminAPI.update(1, { display_name: 'y', notes: '', low_amount_usd: null })
    expect(put).toHaveBeenCalledWith('/admin/distribution/distributors/1', { display_name: 'y', notes: '', low_amount_usd: null })
    await distributorsAdminAPI.bindInvitee(1, 9)
    expect(post).toHaveBeenCalledWith('/admin/distribution/distributors/1/bind-invitee', { invitee_user_id: 9 })
    await distributorsAdminAPI.voidCommission(5, 'bad')
    expect(post).toHaveBeenCalledWith('/admin/distribution/commissions/5/void', { reason: 'bad' })
  })

  it('statements: detail, adjustment, confirm, settings, export url', async () => {
    get.mockResolvedValue({ data: {} })
    post.mockResolvedValue({ data: {} })
    put.mockResolvedValue({ data: {} })
    await distributorsAdminAPI.getStatement(4)
    expect(get).toHaveBeenCalledWith('/admin/distribution/statements/4')
    await distributorsAdminAPI.addAdjustment(4, -1, 'r')
    expect(post).toHaveBeenCalledWith('/admin/distribution/statements/4/adjustments', { amount_usd: -1, reason: 'r' })
    await distributorsAdminAPI.confirmStatement(4)
    expect(post).toHaveBeenCalledWith('/admin/distribution/statements/4/confirm')
    await distributorsAdminAPI.getSettings()
    expect(get).toHaveBeenCalledWith('/admin/distribution/settings')
    await distributorsAdminAPI.saveSettings({ enabled: true })
    expect(put).toHaveBeenCalledWith('/admin/distribution/settings', { enabled: true })
    expect(distributorsAdminAPI.exportStatementsUrl({ period: '2026-12', status: 'unpaid' })).toMatch(
      /\/admin\/distribution\/statements\/export\?period=2026-12&status=unpaid$/
    )
  })
})
