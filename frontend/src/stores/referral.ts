/**
 * Referral store: whether the current user may invite friends for subscription
 * coupons (程序开启且有资格). Drives the sidebar「邀请有礼」entry; failures are
 * treated as hidden and leave `loaded` false so a later load() retries.
 */
import { defineStore } from 'pinia'
import { ref } from 'vue'
import { referralAPI } from '@/api/referral'

export const useReferralStore = defineStore('referral', () => {
  const visible = ref(false)
  const loaded = ref(false)
  let inflight: Promise<void> | null = null
  let generation = 0

  async function load(): Promise<void> {
    if (loaded.value) return
    if (inflight) return inflight
    const gen = generation
    inflight = (async () => {
      let result = false
      let ok = false
      try {
        const overview = await referralAPI.getOverview()
        result = !!overview?.enabled && !!overview?.eligible
        ok = true
      } catch {
        result = false
      }
      if (gen !== generation) return // reset() happened meanwhile
      visible.value = result
      loaded.value = ok
    })().finally(() => {
      if (gen === generation) inflight = null
    })
    return inflight
  }

  function reset(): void {
    generation++
    inflight = null
    visible.value = false
    loaded.value = false
  }

  return { visible, loaded, load, reset }
})
