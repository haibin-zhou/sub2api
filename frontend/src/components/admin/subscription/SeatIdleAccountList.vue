<template>
  <div class="card overflow-hidden" data-testid="seat-accounts">
    <div class="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
      <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.expiring.seatPool.list.title') }}</h3>
      <div class="flex flex-wrap items-center gap-3">
        <div class="flex flex-wrap gap-1" role="group">
          <button
            v-for="tab in tabs"
            :key="tab.key"
            type="button"
            class="btn btn-sm"
            :class="state === tab.state ? 'btn-primary' : 'btn-secondary'"
            :aria-pressed="state === tab.state"
            :data-testid="`seat-tab-${tab.key}`"
            @click="selectState(tab.state)"
          >
            {{ t(`admin.expiring.seatPool.list.${tab.key}`) }} {{ tab.count }}
          </button>
        </div>
        <select
          v-if="state !== 'ungrouped'"
          v-model="tier"
          class="input w-36"
          :aria-label="t('admin.expiring.seatPool.columns.tier')"
          data-testid="seat-tier-filter"
          @change="search()"
        >
          <option value="">{{ t('admin.expiring.seatPool.list.allTiers') }}</option>
          <option v-for="item in TIERS" :key="item" :value="item">{{ tierLabel(item) }}</option>
        </select>
        <div class="w-56">
          <SearchInput v-model="keyword" :placeholder="t('admin.expiring.seatPool.list.search')" @search="search()" />
        </div>
      </div>
    </div>
    <p v-if="hint" class="px-4 pb-3 text-xs text-gray-500 dark:text-gray-400">{{ hint }}</p>

    <div v-if="loadError" class="flex flex-wrap items-center justify-between gap-3 px-4 pb-4 text-sm text-red-600 dark:text-red-400" data-testid="seat-list-error">
      <span>{{ loadError }}</span>
      <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="reload">{{ t('admin.expiring.seatPool.retry') }}</button>
    </div>
    <div v-else-if="loading && !items.length" class="flex items-center justify-center py-12"><LoadingSpinner /></div>
    <p v-else-if="!items.length" class="px-4 pb-6 pt-3 text-center text-sm text-gray-500 dark:text-gray-400" data-testid="seat-list-empty">
      {{ t('admin.expiring.seatPool.list.empty') }}
    </p>
    <div v-else class="overflow-x-auto" :class="loading ? 'opacity-60' : ''">
      <table class="w-full text-sm">
        <thead class="bg-gray-50 text-left text-xs text-gray-500 dark:bg-dark-700 dark:text-gray-400">
          <tr>
            <th class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.account') }}</th>
            <th class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.tier') }}</th>
            <th class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.availability') }}</th>
            <th class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.usage7d') }}</th>
            <th class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.enteredAt') }}</th>
            <th v-if="hasUngrouped" class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.action') }}</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
          <tr v-for="row in items" :key="`${row.tier}-${row.id}`" class="text-gray-700 dark:text-gray-300" data-testid="seat-account-row">
            <td class="px-4 py-3">
              <div class="font-medium text-gray-900 dark:text-white">{{ row.name }}</div>
              <div class="text-xs text-gray-500 dark:text-gray-400">#{{ row.id }}<template v-if="row.notes"> · {{ row.notes }}</template></div>
            </td>
            <td class="px-4 py-3">{{ row.tier ? tierLabel(row.tier) : '-' }}</td>
            <td class="px-4 py-3">
              <span class="badge whitespace-nowrap" :class="badgeClass(row)">{{ stateText(row) }}</span>
            </td>
            <td class="px-4 py-3">{{ usageText(row.usage_7d_percent) }}</td>
            <td class="px-4 py-3 whitespace-nowrap">{{ row.entered_at ? formatDateTime(row.entered_at) : '-' }}</td>
            <td v-if="hasUngrouped" class="px-4 py-3">
              <div v-if="row.state === 'ungrouped'" class="flex items-center gap-2">
                <select v-model="selectedTiers[row.id]" class="input w-36" :aria-label="t('admin.expiring.seatPool.ungrouped.selectTier')" data-testid="seat-move-tier">
                  <option :value="undefined" disabled>{{ t('admin.expiring.seatPool.ungrouped.selectTier') }}</option>
                  <option v-for="item in TIERS" :key="item" :value="item">{{ tierLabel(item) }}</option>
                </select>
                <button
                  type="button"
                  class="btn btn-secondary btn-sm whitespace-nowrap"
                  :disabled="moving || !selectedTiers[row.id]"
                  data-testid="seat-move"
                  @click="askMove(row)"
                >
                  {{ t('admin.expiring.seatPool.ungrouped.move') }}
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <Pagination
      v-if="pagination.total > 0"
      :page="pagination.page"
      :total="pagination.total"
      :page-size="pagination.page_size"
      @update:page="changePage"
      @update:pageSize="changePageSize"
    />

    <ConfirmDialog
      :show="!!pendingMove"
      :title="t('admin.expiring.seatPool.ungrouped.confirmTitle')"
      :message="moveMessage"
      @confirm="confirmMove"
      @cancel="pendingMove = null"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import {
  subscriptionsAPI,
  type SeatIdleAccount,
  type SeatIdleState,
  type SeatPoolSummary,
  type SeatTier
} from '@/api/admin/subscriptions'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { extractApiErrorMessage } from '@/utils/apiError'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Pagination from '@/components/common/Pagination.vue'
import SearchInput from '@/components/common/SearchInput.vue'
import { formatDateTime } from './expiringFormat'

const props = defineProps<{ summary: SeatPoolSummary }>()
/** 有账号移入空闲池，号池概况需要刷新 */
const emit = defineEmits<{ (e: 'changed'): void }>()

const TIERS: SeatTier[] = ['standard', 'premium']

const { t } = useI18n()
const appStore = useAppStore()

const state = ref<SeatIdleState | ''>('available')
const tier = ref<SeatTier | ''>('')
const keyword = ref('')
const items = ref<SeatIdleAccount[]>([])
const pagination = reactive({ page: 1, page_size: getPersistedPageSize(), total: 0 })
const loading = ref(false)
const loadError = ref('')
const moving = ref(false)
const selectedTiers = reactive<Record<number, SeatTier | undefined>>({})
const pendingMove = ref<{ id: number; name: string; tier: SeatTier } | null>(null)
let requestSeq = 0

const tabs = computed(() => {
  const { available, unavailable, ungrouped } = props.summary
  return [
    { key: 'available', state: 'available' as const, count: available },
    { key: 'unavailable', state: 'unavailable' as const, count: unavailable },
    { key: 'ungrouped', state: 'ungrouped' as const, count: ungrouped },
    { key: 'all', state: '' as const, count: available + unavailable + ungrouped }
  ]
})
const hasUngrouped = computed(() => items.value.some((row) => row.state === 'ungrouped'))
const hint = computed(() =>
  state.value === 'available' || state.value === 'ungrouped' ? t(`admin.expiring.seatPool.list.${state.value}Hint`) : ''
)
const moveMessage = computed(() =>
  pendingMove.value
    ? t('admin.expiring.seatPool.ungrouped.confirmMessage', {
        name: pendingMove.value.name,
        tier: tierLabel(pendingMove.value.tier)
      })
    : ''
)

function tierLabel(value: SeatTier): string {
  return value === 'premium' ? 'Premium' : 'Standard'
}

function badgeClass(row: SeatIdleAccount): string {
  if (row.state === 'available') return 'badge-success'
  return row.reason ? 'badge-warning' : 'badge-gray'
}

function stateText(row: SeatIdleAccount): string {
  if (row.state === 'available') return t('admin.expiring.seatPool.available')
  if (row.state === 'ungrouped' && !row.reason) return t('admin.expiring.seatPool.list.ready')
  return t(`admin.expiring.seatPool.reasons.${row.reason || 'unknown'}`)
}

function usageText(percent: number | null): string {
  return percent == null ? '-' : `${Math.round(percent * 10) / 10}%`
}

async function reload() {
  const seq = ++requestSeq
  loading.value = true
  try {
    const query = {
      page: pagination.page,
      page_size: pagination.page_size,
      state: state.value || undefined,
      tier: tier.value || undefined,
      search: keyword.value.trim() || undefined
    }
    let res = await subscriptionsAPI.listIdleAccounts(query)
    // 账号移走后当前页可能已不存在，退回最后一页
    const lastPage = Math.max(1, Math.ceil(res.total / query.page_size))
    if (seq === requestSeq && query.page > lastPage) {
      pagination.page = lastPage
      res = await subscriptionsAPI.listIdleAccounts({ ...query, page: lastPage })
    }
    // 快速切换筛选时只采用最后一次请求的结果
    if (seq !== requestSeq) return
    items.value = res.items
    pagination.total = res.total
    loadError.value = ''
  } catch (err) {
    if (seq === requestSeq) loadError.value = extractApiErrorMessage(err, t('admin.expiring.seatPool.list.loadFailed'))
  } finally {
    if (seq === requestSeq) loading.value = false
  }
}

function search() {
  pagination.page = 1
  return reload()
}

function selectState(next: SeatIdleState | '') {
  if (next === state.value) return
  state.value = next
  // 未入池的账号没有档位
  if (next === 'ungrouped') tier.value = ''
  items.value = []
  search()
}

function changePage(page: number) {
  pagination.page = page
  reload()
}

function changePageSize(size: number) {
  pagination.page_size = size
  search()
}

function askMove(row: SeatIdleAccount) {
  const target = selectedTiers[row.id]
  if (target) pendingMove.value = { id: row.id, name: row.name, tier: target }
}

async function confirmMove() {
  const move = pendingMove.value
  if (!move) return
  pendingMove.value = null
  moving.value = true
  try {
    const { assigned, review } = await subscriptionsAPI.moveToSeatPool(move.id, move.tier)
    const customers = assigned.map((item) => `${item.user_email} × ${item.accounts}`).join(', ')
    appStore.showSuccess(
      customers ? t('admin.expiring.seatPool.ungrouped.movedAssigned', { customers }) : t('admin.expiring.seatPool.ungrouped.moved')
    )
    if (review.length) {
      const list = review.map((item) => `${item.user_email} (${t(`admin.expiring.seatPool.ungrouped.review.${item.review}`)})`)
      appStore.showWarning(t('admin.expiring.seatPool.ungrouped.needsReview', { customers: list.join(', ') }), 15000)
    }
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.expiring.seatPool.ungrouped.moveFailed')))
  } finally {
    // 失败时账号状态也可能已变化，一并刷新
    emit('changed')
    await reload()
    moving.value = false
  }
}

onMounted(reload)

defineExpose({ reload })
</script>
