/**
 * 侧栏「待审核数」角标。失败时保留上次数值，不打扰用户。
 */
import { defineStore } from 'pinia'
import { ref } from 'vue'
import { salesAPI } from '@/api/sales'
import { salesAdminAPI } from '@/api/admin/sales'

export const useSalesBadgeStore = defineStore('salesBadge', () => {
  const distributorPending = ref(0)
  const adminPending = ref(0)
  let generation = 0

  async function loadDistributor(): Promise<void> {
    const gen = generation
    try {
      const count = await salesAPI.getPendingCount()
      if (gen === generation) distributorPending.value = count
    } catch {
      // 忽略
    }
  }

  async function loadAdmin(): Promise<void> {
    const gen = generation
    try {
      const count = await salesAdminAPI.getPendingCount()
      if (gen === generation) adminPending.value = count
    } catch {
      // 忽略
    }
  }

  function reset(): void {
    generation++
    distributorPending.value = 0
    adminPending.value = 0
  }

  return { distributorPending, adminPending, loadDistributor, loadAdmin, reset }
})
