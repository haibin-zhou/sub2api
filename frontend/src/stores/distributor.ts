/**
 * Distributor store: whether the current user is a certified distributor.
 * Drives the sidebar entry; failures are treated as "not a distributor" and
 * leave `loaded` false so a later load() retries.
 */
import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { distributorAPI } from '@/api/distributor'

export const useDistributorStore = defineStore('distributor', () => {
  const isDistributor = ref(false)
  const loaded = ref(false)
  const level = ref<number | null>(null)
  const active = ref(false)
  /** 生效中的一级分销商（销售经理）：可审核注册 */
  const isSalesManager = computed(() => isDistributor.value && active.value && level.value === 1)
  let inflight: Promise<void> | null = null
  let generation = 0

  async function load(): Promise<void> {
    if (loaded.value) return
    if (inflight) return inflight
    const gen = generation
    inflight = (async () => {
      let result = false
      let ok = false
      let resultLevel: number | null = null
      let resultActive = false
      try {
        const overview = await distributorAPI.getOverview()
        result = !!overview?.is_distributor
        resultLevel = overview?.level ?? null
        resultActive = overview?.status === 'active'
        ok = true
      } catch {
        result = false
      }
      if (gen !== generation) return // reset() happened meanwhile
      isDistributor.value = result
      level.value = resultLevel
      active.value = resultActive
      // 失败时保持 loaded=false，后续 load() 可重试。
      loaded.value = ok
    })().finally(() => {
      inflight = null
    })
    return inflight
  }

  function reset(): void {
    generation++
    inflight = null
    isDistributor.value = false
    level.value = null
    active.value = false
    loaded.value = false
  }

  return { isDistributor, isSalesManager, loaded, load, reset }
})
