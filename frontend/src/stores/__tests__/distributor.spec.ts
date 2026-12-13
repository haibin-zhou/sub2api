import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

const { getOverview } = vi.hoisted(() => ({ getOverview: vi.fn() }))

vi.mock('@/api/distributor', () => ({
  distributorAPI: { getOverview },
  default: { getOverview },
}))

import { useDistributorStore } from '../distributor'

describe('distributor store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    getOverview.mockReset()
  })

  it('load() reflects is_distributor from overview', async () => {
    getOverview.mockResolvedValue({ is_distributor: true })
    const store = useDistributorStore()
    expect(store.loaded).toBe(false)
    await store.load()
    expect(store.isDistributor).toBe(true)
    expect(store.loaded).toBe(true)
  })

  it('non-distributor overview -> false', async () => {
    getOverview.mockResolvedValue({ is_distributor: false })
    const store = useDistributorStore()
    await store.load()
    expect(store.isDistributor).toBe(false)
    expect(store.loaded).toBe(true)
  })

  it('F6: api error -> treated as non-distributor but stays unloaded so load() can retry', async () => {
    getOverview.mockRejectedValueOnce(new Error('boom')).mockResolvedValueOnce({ is_distributor: true })
    const store = useDistributorStore()
    await store.load()
    expect(store.isDistributor).toBe(false)
    expect(store.loaded).toBe(false)
    await store.load()
    expect(getOverview).toHaveBeenCalledTimes(2)
    expect(store.isDistributor).toBe(true)
    expect(store.loaded).toBe(true)
  })

  it('reset() clears state', async () => {
    getOverview.mockResolvedValue({ is_distributor: true })
    const store = useDistributorStore()
    await store.load()
    store.reset()
    expect(store.isDistributor).toBe(false)
    expect(store.loaded).toBe(false)
  })

  it('load() is a no-op once loaded', async () => {
    getOverview.mockResolvedValue({ is_distributor: true })
    const store = useDistributorStore()
    await store.load()
    await store.load()
    expect(getOverview).toHaveBeenCalledTimes(1)
  })
})
