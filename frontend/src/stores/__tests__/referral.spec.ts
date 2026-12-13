import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

const { getOverview } = vi.hoisted(() => ({ getOverview: vi.fn() }))

vi.mock('@/api/referral', () => ({
  referralAPI: { getOverview },
  default: { getOverview },
}))

import { useReferralStore } from '../referral'

describe('referral store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    getOverview.mockReset()
  })

  it('visible only when the program is enabled and the user is eligible', async () => {
    getOverview.mockResolvedValue({ enabled: true, eligible: true })
    const store = useReferralStore()
    expect(store.visible).toBe(false)
    await store.load()
    expect(store.visible).toBe(true)
    expect(store.loaded).toBe(true)
  })

  it.each([
    [{ enabled: false, eligible: true }],
    [{ enabled: true, eligible: false, ineligible_reason: 'distributor' }],
    [{ enabled: true, eligible: false, ineligible_reason: 'not_subscribed' }],
  ])('hidden for %j', async (ov) => {
    getOverview.mockResolvedValue(ov)
    const store = useReferralStore()
    await store.load()
    expect(store.visible).toBe(false)
    expect(store.loaded).toBe(true)
  })

  it('api error -> hidden and stays unloaded so load() can retry', async () => {
    getOverview.mockRejectedValueOnce(new Error('boom')).mockResolvedValueOnce({ enabled: true, eligible: true })
    const store = useReferralStore()
    await store.load()
    expect(store.visible).toBe(false)
    expect(store.loaded).toBe(false)
    await store.load()
    expect(store.visible).toBe(true)
  })

  it('loads once and reset() clears state', async () => {
    getOverview.mockResolvedValue({ enabled: true, eligible: true })
    const store = useReferralStore()
    await store.load()
    await store.load()
    expect(getOverview).toHaveBeenCalledTimes(1)
    store.reset()
    expect(store.visible).toBe(false)
    expect(store.loaded).toBe(false)
  })

  it('a reset during an in-flight load discards the stale result', async () => {
    let resolve!: (v: unknown) => void
    getOverview.mockReturnValueOnce(new Promise((r) => { resolve = r }))
    const store = useReferralStore()
    const p = store.load()
    store.reset()
    resolve({ enabled: true, eligible: true })
    await p
    expect(store.visible).toBe(false)
    expect(store.loaded).toBe(false)
  })
})
