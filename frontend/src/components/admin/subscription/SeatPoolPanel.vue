<template>
  <section class="space-y-4" data-testid="seat-pool">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex flex-wrap items-center gap-x-6 gap-y-2 text-sm">
        <template v-if="data">
          <div class="flex flex-wrap items-center gap-2">
            <span class="text-gray-500 dark:text-gray-400">{{ t('admin.expiring.seatPool.provision.label') }}</span>
            <div v-if="data.can_change_mode" class="flex gap-1" role="group" data-testid="seat-provision-control">
              <button
                v-for="enabled in [false, true]"
                :key="String(enabled)"
                type="button"
                class="btn btn-sm"
                :class="data.provision_enabled === enabled ? 'btn-primary' : 'btn-secondary'"
                :aria-pressed="data.provision_enabled === enabled"
                :disabled="busy"
                :data-testid="`seat-provision-${enabled ? 'on' : 'off'}`"
                @click="selectProvision(enabled)"
              >
                {{ provisionLabel(enabled) }}
              </button>
            </div>
            <span v-else class="font-medium text-gray-900 dark:text-white" data-testid="seat-provision-readonly">
              {{ provisionLabel(data.provision_enabled) }}
            </span>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <span class="text-gray-500 dark:text-gray-400">{{ t('admin.expiring.seatPool.mode.label') }}</span>
            <div v-if="data.can_change_mode" class="flex gap-1" role="group" data-testid="seat-mode-control">
              <button
                v-for="mode in MODES"
                :key="mode"
                type="button"
                class="btn btn-sm"
                :class="data.mode === mode ? 'btn-primary' : 'btn-secondary'"
                :aria-pressed="data.mode === mode"
                :disabled="busy"
                :data-testid="`seat-mode-${mode}`"
                @click="selectMode(mode)"
              >
                {{ t(`admin.expiring.seatPool.mode.${mode}`) }}
              </button>
            </div>
            <span v-else class="font-medium text-gray-900 dark:text-white" data-testid="seat-mode-readonly">
              {{ t(`admin.expiring.seatPool.mode.${data.mode}`) }}
            </span>
          </div>
        </template>
      </div>
      <button type="button" class="btn btn-secondary" :disabled="loading" :title="t('common.refresh')" data-testid="seat-refresh" @click="refresh">
        <Icon name="refresh" size="md" :class="loading ? 'animate-spin' : ''" />
      </button>
    </div>

    <div
      v-if="loadError"
      class="card flex flex-wrap items-center justify-between gap-3 p-4 text-sm text-red-600 dark:text-red-400"
      data-testid="seat-load-error"
    >
      <span>{{ loadError }}</span>
      <button type="button" class="btn btn-secondary btn-sm" :disabled="loading" @click="reload">
        {{ t('admin.expiring.seatPool.retry') }}
      </button>
    </div>

    <div v-if="loading && !data" class="card flex items-center justify-center py-12">
      <LoadingSpinner />
    </div>

    <template v-if="data">
      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4" data-testid="seat-summary">
        <div v-for="card in summaryCards" :key="card.key" class="card p-4" :data-testid="`seat-summary-${card.key}`">
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ t(`admin.expiring.seatPool.summary.${card.key}`) }}</p>
          <p class="mt-1 text-2xl font-bold" :class="card.alert ? 'text-red-600 dark:text-red-400' : 'text-gray-900 dark:text-white'">{{ card.value }}</p>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ card.detail }}</p>
        </div>
      </div>
      <p
        v-if="!data.summary.available"
        class="rounded-lg bg-amber-50 px-4 py-3 text-sm text-amber-700 dark:bg-amber-900/20 dark:text-amber-400"
        data-testid="seat-no-stock"
      >
        {{ t('admin.expiring.seatPool.summary.noStock') }}
      </p>

      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <div v-for="item in data.tiers" :key="item.tier" class="card p-4" :data-testid="`seat-tier-${item.tier}`">
          <p class="text-sm font-medium text-gray-900 dark:text-white">{{ tierLabel(item.tier) }}</p>
          <div class="mt-2 flex gap-8">
            <div>
              <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.expiring.seatPool.tiers.total') }}</p>
              <p class="text-2xl font-bold text-gray-900 dark:text-white" data-testid="seat-tier-total">{{ item.total }}</p>
            </div>
            <div>
              <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.expiring.seatPool.tiers.available') }}</p>
              <p class="text-2xl font-bold text-gray-900 dark:text-white" data-testid="seat-tier-available">{{ item.available }}</p>
            </div>
          </div>
          <p v-if="item.problem" class="mt-2 text-xs text-amber-600 dark:text-amber-400" data-testid="seat-tier-problem">
            {{ t(`admin.expiring.seatPool.tiers.problem.${item.problem}`, { name: item.group_name }) }}
          </p>
        </div>
      </div>

      <!-- 待补 -->
      <div
        class="card overflow-hidden"
        :class="data.pending.length ? 'border border-red-300 dark:border-red-800' : ''"
        data-testid="seat-pending"
      >
        <h3
          class="px-4 py-3 text-sm font-semibold"
          :class="data.pending.length ? 'bg-red-50 text-red-700 dark:bg-red-900/20 dark:text-red-400' : 'text-gray-900 dark:text-white'"
        >
          {{ t('admin.expiring.seatPool.pending.title') }}
          <span v-if="data.pending.length">({{ data.pending.length }})</span>
        </h3>
        <p v-if="!data.pending.length" :class="EMPTY_CLASS">{{ t('admin.expiring.seatPool.pending.empty') }}</p>
        <div v-else class="overflow-x-auto">
          <table class="w-full text-sm">
            <thead :class="THEAD_CLASS">
              <tr>
                <th class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.customer') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.type') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.tier') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.missing') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.waiting') }}</th>
              </tr>
            </thead>
            <tbody :class="TBODY_CLASS">
              <tr v-for="row in data.pending" :key="`${row.group_id}-${row.kind}`" class="text-gray-700 dark:text-gray-300">
                <td :class="CELL_CLASS">
                  <div class="font-medium text-gray-900 dark:text-white">{{ row.user_email }}</div>
                  <div class="text-xs text-gray-500 dark:text-gray-400">{{ row.group_name }}</div>
                </td>
                <td :class="CELL_CLASS" class="whitespace-nowrap" data-testid="seat-pending-kind">
                  {{ t(`admin.expiring.seatPool.kinds.${row.kind === 'provision' ? 'provision' : 'renewal'}`) }}
                </td>
                <td :class="CELL_CLASS">{{ tierLabel(row.tier) }}</td>
                <td :class="CELL_CLASS" class="font-semibold text-red-600 dark:text-red-400">{{ row.missing }}</td>
                <td :class="CELL_CLASS" class="whitespace-nowrap">{{ waitingText(row.waiting_since) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <SeatIdleAccountList ref="list" :summary="data.summary" @changed="reload" />

      <!-- 最近记录 -->
      <div class="card overflow-hidden" data-testid="seat-records">
        <h3 :class="TITLE_CLASS">{{ t('admin.expiring.seatPool.records.title') }}</h3>
        <p v-if="!data.records.length" :class="EMPTY_CLASS">{{ t('admin.expiring.seatPool.records.empty') }}</p>
        <div v-else class="overflow-x-auto">
          <table class="w-full text-sm">
            <thead :class="THEAD_CLASS">
              <tr>
                <th class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.time') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.type') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.status') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.group') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.tier') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.reclaimed') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.allocated') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.expiring.seatPool.columns.expiresAt') }}</th>
              </tr>
            </thead>
            <tbody :class="TBODY_CLASS">
              <tr v-for="row in data.records" :key="row.id" class="text-gray-700 dark:text-gray-300" data-testid="seat-record">
                <td :class="CELL_CLASS" class="whitespace-nowrap">{{ formatDateTime(row.created_at) }}</td>
                <td :class="CELL_CLASS" class="whitespace-nowrap" data-testid="seat-record-kind">
                  {{ t(`admin.expiring.seatPool.kinds.${row.kind}`) }}
                </td>
                <td :class="CELL_CLASS" class="whitespace-nowrap">
                  <span class="badge whitespace-nowrap" :class="STATUS_CLASS[row.status]">{{ recordStatusLabel(row) }}</span>
                </td>
                <td :class="CELL_CLASS">{{ row.group_name }}</td>
                <td :class="CELL_CLASS">{{ tierLabel(row.tier) }}</td>
                <td :class="CELL_CLASS">{{ row.account_name || (row.account_id ? `#${row.account_id}` : '-') }}</td>
                <td :class="CELL_CLASS">
                  {{ row.allocated_account_name || (row.allocated_account_id ? `#${row.allocated_account_id}` : '-') }}
                </td>
                <td :class="CELL_CLASS" class="whitespace-nowrap">{{ row.subscription_expires_at ? formatDateTime(row.subscription_expires_at) : '-' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>

    <ConfirmDialog
      :show="confirmOn"
      :title="t('admin.expiring.seatPool.mode.confirmTitle')"
      :message="t('admin.expiring.seatPool.mode.confirmMessage')"
      :confirm-text="t('admin.expiring.seatPool.mode.confirm')"
      danger
      @confirm="confirmModeOn"
      @cancel="confirmOn = false"
    />
    <ConfirmDialog
      :show="confirmProvision"
      :title="t('admin.expiring.seatPool.provision.confirmTitle')"
      :message="t('admin.expiring.seatPool.provision.confirmMessage')"
      :confirm-text="t('admin.expiring.seatPool.provision.confirm')"
      @confirm="confirmProvisionOn"
      @cancel="confirmProvision = false"
    />
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import {
  subscriptionsAPI,
  type SeatPoolMode,
  type SeatPoolOverview,
  type SeatPoolRecord,
  type SeatRecordStatus,
  type SeatTier
} from '@/api/admin/subscriptions'
import { extractApiErrorMessage } from '@/utils/apiError'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import SeatIdleAccountList from './SeatIdleAccountList.vue'
import { formatDateTime, formatDuration } from './expiringFormat'

const MODES: SeatPoolMode[] = ['off', 'dry_run', 'on']
const STATUS_CLASS: Record<SeatRecordStatus, string> = {
  dry_run: 'badge-gray',
  open: 'badge-warning',
  allocated: 'badge-success',
  manual: 'badge-primary'
}
const TITLE_CLASS = 'px-4 py-3 text-sm font-semibold text-gray-900 dark:text-white'
const EMPTY_CLASS = 'px-4 pb-6 pt-3 text-center text-sm text-gray-500 dark:text-gray-400'
const THEAD_CLASS = 'bg-gray-50 text-left text-xs text-gray-500 dark:bg-dark-700 dark:text-gray-400'
const TBODY_CLASS = 'divide-y divide-gray-100 dark:divide-dark-700'
const CELL_CLASS = 'px-4 py-3'

const { t } = useI18n()
const appStore = useAppStore()

const data = ref<SeatPoolOverview | null>(null)
const loading = ref(false)
const loadError = ref('')
const busy = ref(false)
const confirmOn = ref(false)
const confirmProvision = ref(false)
const list = ref<InstanceType<typeof SeatIdleAccountList> | null>(null)

const summaryCards = computed(() => {
  if (!data.value) return []
  const { summary, pending } = data.value
  const missing = pending.reduce((sum, row) => sum + row.missing, 0)
  const detail = (key: string, params: Record<string, number>) => t(`admin.expiring.seatPool.summary.${key}`, params)
  return [
    { key: 'total', value: summary.total, detail: t('admin.expiring.seatPool.summary.totalDetail') },
    { key: 'inUse', value: summary.in_use, detail: detail('inUseDetail', { count: summary.expired }) },
    {
      key: 'idle',
      value: summary.available + summary.unavailable + summary.ungrouped,
      detail: detail('idleDetail', { available: summary.available, unavailable: summary.unavailable, ungrouped: summary.ungrouped })
    },
    { key: 'waiting', value: pending.length, detail: detail('waitingDetail', { count: missing }), alert: missing > 0 }
  ]
})

function tierLabel(tier: SeatTier): string {
  return tier === 'premium' ? 'Premium' : 'Standard'
}

function provisionLabel(enabled: boolean): string {
  return t(`admin.expiring.seatPool.provision.${enabled ? 'on' : 'off'}`)
}

// 新开通记录没有回收过账号，open 表示还在等分配
function recordStatusLabel(row: SeatPoolRecord): string {
  if (row.kind === 'provision' && row.status === 'open') return t('admin.expiring.seatPool.provisionOpen')
  return t(`admin.expiring.seatPool.status.${row.status}`)
}

function waitingText(since: string): string {
  const ms = Date.now() - new Date(since).getTime()
  return Number.isNaN(ms) ? '-' : formatDuration(t, ms / 1000)
}

// 失败只在本区块内提示，不影响页面其他部分
async function reload() {
  loading.value = true
  try {
    data.value = await subscriptionsAPI.getSeatPool()
    loadError.value = ''
  } catch (err) {
    loadError.value = extractApiErrorMessage(err, t('admin.expiring.seatPool.loadFailed'))
  } finally {
    loading.value = false
  }
}

function selectMode(mode: SeatPoolMode) {
  if (mode === data.value?.mode) return
  if (mode === 'on') {
    confirmOn.value = true
    return
  }
  changeMode(mode)
}

function confirmModeOn() {
  confirmOn.value = false
  changeMode('on')
}

async function changeMode(mode: SeatPoolMode) {
  busy.value = true
  try {
    const res = await subscriptionsAPI.setSeatPoolMode(mode)
    if (data.value) data.value.mode = res.mode
    appStore.showSuccess(t('admin.expiring.seatPool.mode.updated'))
    await reload()
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.expiring.seatPool.mode.updateFailed')))
  } finally {
    busy.value = false
  }
}

function selectProvision(enabled: boolean) {
  if (enabled === data.value?.provision_enabled) return
  if (enabled) {
    confirmProvision.value = true
    return
  }
  changeProvision(false)
}

function confirmProvisionOn() {
  confirmProvision.value = false
  changeProvision(true)
}

async function changeProvision(enabled: boolean) {
  busy.value = true
  try {
    const res = await subscriptionsAPI.setSeatPoolProvision(enabled)
    if (data.value) data.value.provision_enabled = res.enabled
    appStore.showSuccess(t('admin.expiring.seatPool.provision.updated'))
    await reload()
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.expiring.seatPool.provision.updateFailed')))
  } finally {
    busy.value = false
  }
}

function refresh() {
  reload()
  list.value?.reload()
}

onMounted(reload)
</script>
