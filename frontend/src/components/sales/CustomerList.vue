<template>
  <div class="card min-w-0 overflow-hidden" data-testid="customer-list">
    <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 px-5 py-3 dark:border-dark-700">
      <div class="flex flex-wrap items-center gap-3">
        <span v-if="title" class="font-medium">{{ title }}</span>
        <button
          v-if="admin"
          type="button"
          class="btn btn-primary px-3 py-1.5 text-sm"
          data-testid="bulk-change"
          :disabled="!selected.size"
          @click="openBulk"
        >
          {{ t('sales.customers.bulkChange', { count: selected.size }) }}
        </button>
      </div>
      <div class="flex w-full flex-wrap items-center gap-2 sm:w-auto">
        <div v-if="showOwnerFilter" class="w-full sm:w-52">
          <Select v-model="ownerFilter" :options="filterOptions" searchable data-testid="owner-filter" @change="reload(true)" />
        </div>
        <input
          v-model="keyword"
          type="search"
          class="input min-w-0 flex-1 sm:w-56"
          :placeholder="t('sales.customers.search')"
          data-testid="customer-search"
          @keyup.enter="reload(true)"
        />
        <button type="button" class="btn btn-secondary" @click="reload(true)">{{ t('common.search') }}</button>
      </div>
    </div>

    <div v-if="failures.length" class="border-b border-red-100 bg-red-50 px-5 py-3 text-sm text-red-700 dark:border-red-900/40 dark:bg-red-900/20 dark:text-red-300" data-testid="bulk-failures">
      <div class="flex items-start justify-between gap-3">
        <span class="font-medium">{{ t('sales.customers.failedTitle', { count: failures.length }) }}</span>
        <button type="button" class="text-xs underline" @click="failures = []">{{ t('common.close') }}</button>
      </div>
      <ul class="mt-1 max-h-40 overflow-y-auto">
        <li v-for="f in failures" :key="f.user_id" class="break-all">{{ f.label }}: {{ f.message }}</li>
      </ul>
    </div>

    <div v-if="loading && !items.length" class="flex justify-center py-8"><LoadingSpinner /></div>
    <div v-else-if="loadError" class="p-6 text-center text-sm text-red-600 dark:text-red-400" data-testid="customer-error">
      {{ t('sales.loadFailed') }}
      <button type="button" class="btn btn-secondary ml-2 px-2 py-1 text-xs" @click="reload()">{{ t('sales.retry') }}</button>
    </div>
    <div v-else-if="!items.length" class="p-8 text-center text-sm text-gray-500" data-testid="customer-empty">{{ t('sales.customers.empty') }}</div>
    <div v-else class="overflow-x-auto">
      <table class="w-full whitespace-nowrap text-sm">
        <thead class="text-left text-gray-500 dark:text-gray-400">
          <tr>
            <th v-if="admin" class="px-4 py-2">
              <input type="checkbox" :checked="allSelected" :aria-label="t('sales.customers.selectAll')" data-testid="select-all" @change="toggleAll" />
            </th>
            <th class="px-4 py-2">{{ t('sales.columns.customer') }}</th>
            <th class="px-4 py-2">{{ t('sales.wechat') }}</th>
            <th class="px-4 py-2">{{ t('sales.columns.status') }}</th>
            <th class="px-4 py-2">{{ t('sales.columns.owner') }}</th>
            <th class="px-4 py-2">{{ t('sales.columns.subscriptions') }}</th>
            <th class="px-4 py-2">{{ t('sales.columns.paid') }}</th>
            <th class="px-4 py-2">{{ t('sales.columns.lastPaid') }}</th>
            <th class="px-4 py-2">{{ t('sales.columns.registeredAt') }}</th>
            <th v-if="!readOnly" class="px-4 py-2">{{ t('sales.columns.actions') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="c in items" :key="c.user_id" class="border-t border-gray-100 dark:border-dark-700" :data-testid="`customer-row-${c.user_id}`">
            <td v-if="admin" class="px-4 py-2">
              <input
                type="checkbox"
                :checked="selected.has(c.user_id)"
                :disabled="!c.can_change_owner"
                :aria-label="c.email"
                :data-testid="`select-${c.user_id}`"
                @change="toggle(c)"
              />
            </td>
            <td class="px-4 py-2">{{ c.email }}</td>
            <td class="px-4 py-2">{{ c.wechat || '-' }}</td>
            <td class="px-4 py-2">{{ statusText(c.status) }}</td>
            <td class="px-4 py-2">
              <span v-if="!c.owner_id && salesIds.has(c.user_id)" class="text-gray-500">{{ t('sales.customers.isSales') }}</span>
              <span v-else :class="{ 'text-amber-600 dark:text-amber-400': !c.owner_id }">{{ c.owner_id ? c.owner_name : t('sales.owner.unassigned') }}</span>
              <div v-if="c.owner_id && c.manager_id && c.manager_id !== c.owner_id" class="text-xs text-gray-500">{{ c.manager_name }}</div>
            </td>
            <td class="px-4 py-2">
              <div v-for="(s, i) in c.subscriptions || []" :key="i">
                {{ s.plan }} <span class="text-xs text-gray-500">{{ t('sales.customers.until', { date: formatDateOnly(s.expires_at) }) }}</span>
              </div>
              <span v-if="!c.subscriptions?.length">-</span>
            </td>
            <td class="px-4 py-2">
              {{ money(c.paid_total_hkd) }}
              <div class="text-xs text-gray-500">{{ t('sales.customers.orders', { count: c.paid_orders }) }}</div>
            </td>
            <td class="px-4 py-2">{{ c.last_paid_at ? formatDateOnly(c.last_paid_at) : '-' }}</td>
            <td class="px-4 py-2">{{ formatDateOnly(c.registered_at) }}</td>
            <td v-if="!readOnly" class="px-4 py-2">
              <div class="flex flex-col items-start gap-1">
                <button v-if="c.can_change_owner" type="button" class="btn btn-secondary px-2 py-1 text-xs" data-testid="change-owner" @click="openSingle(c)">
                  {{ t('sales.owner.title') }}
                </button>
                <button v-if="adapter.history" type="button" class="btn btn-secondary px-2 py-1 text-xs" data-testid="history" @click="openHistory(c)">
                  {{ t('sales.customers.history') }}
                </button>
                <span v-if="!c.can_change_owner && !adapter.history">-</span>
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
      @update:page="onPage"
      @update:pageSize="onPageSize"
    />

    <ChangeOwnerDialog
      :show="targets.length > 0"
      :target="targetText"
      :owners="dialogOwners"
      :allow-clear="admin"
      :busy="busy"
      @close="targets = []"
      @confirm="submitChange"
    />
    <OwnerHistoryDialog :customer="historyFor" :load="adapter.history" @close="historyFor = null" />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { extractI18nErrorMessage } from '@/utils/apiError'
import { formatDateOnly } from '@/utils/format'
import { formatPaymentAmount } from '@/components/payment/currency'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Pagination from '@/components/common/Pagination.vue'
import Select from '@/components/common/Select.vue'
import ChangeOwnerDialog from './ChangeOwnerDialog.vue'
import OwnerHistoryDialog from './OwnerHistoryDialog.vue'
import type { CustomerItem } from '@/api/sales'
import type { CustomerAdapter, OwnerChoice } from './types'

const BULK_LIMIT = 200

const props = defineProps<{
  adapter: CustomerAdapter
  admin?: boolean
  readOnly?: boolean
  title?: string
}>()

const { t } = useI18n()
// 有对应文案才翻译，否则返回 fallback
const translated = (key: string, fallback: string) => {
  const text = t(key)
  return text === key ? fallback : text
}
const appStore = useAppStore()

const items = ref<CustomerItem[]>([])
const loading = ref(false)
const loadError = ref(false)
const busy = ref(false)
const keyword = ref('')
const ownerFilter = ref<number | string>('')
const owners = ref<OwnerChoice[]>([])
const selected = reactive(new Map<number, string>())
const targets = ref<{ id: number; label: string; ownerId: number | null }[]>([])
const failures = ref<{ user_id: number; label: string; message: string }[]>([])
const historyFor = ref<CustomerItem | null>(null)
const pagination = reactive({ page: 1, page_size: 20, total: 0 })
let sequence = 0

const money = (v: number) => formatPaymentAmount(v ?? 0, 'HKD')
const statusText = (status: string) => translated(`sales.userStatus.${status}`, status)

const showOwnerFilter = computed(() => !props.readOnly)
// 销售本人没有归属属正常情况，不标「待分配」
const salesIds = computed(() => new Set(owners.value.map((o) => o.id)))
const filterOptions = computed(() => [
  { value: '', label: t('sales.customers.allOwners') },
  ...(props.admin ? [{ value: 'unassigned', label: t('sales.owner.unassigned') }] : []),
  // 销售经理只能按自己和自己的二级筛选
  ...owners.value.filter((o) => props.admin || o.isMine).map((o) => ({ value: o.id, label: o.name }))
])

async function loadOwners() {
  try {
    owners.value = await props.adapter.loadOwners()
  } catch (err) {
    appStore.showError(extractI18nErrorMessage(err, t, 'sales.errors', t('sales.owner.loadFailed')))
  }
}

async function reload(resetPage = false) {
  if (resetPage) pagination.page = 1
  // 批量选择只作用于当前看得见的行
  selected.clear()
  const current = ++sequence
  loading.value = true
  try {
    const res = await props.adapter.list({
      keyword: keyword.value.trim() || undefined,
      owner_id: typeof ownerFilter.value === 'number' ? ownerFilter.value : undefined,
      unassigned: ownerFilter.value === 'unassigned' || undefined,
      page: pagination.page,
      page_size: pagination.page_size
    })
    if (current !== sequence) return
    items.value = res.items || []
    pagination.total = res.total
    loadError.value = false
    if (!items.value.length && pagination.page > 1) {
      pagination.page -= 1
      await reload()
    }
  } catch (err) {
    if (current !== sequence) return
    loadError.value = true
    appStore.showError(extractI18nErrorMessage(err, t, 'sales.errors', t('sales.loadFailed')))
  } finally {
    if (current === sequence) loading.value = false
  }
}

function onPage(page: number) {
  pagination.page = page
  void reload()
}

function onPageSize(size: number) {
  pagination.page_size = size
  void reload(true)
}

const selectable = computed(() => items.value.filter((c) => c.can_change_owner).slice(0, BULK_LIMIT))
const allSelected = computed(() => selectable.value.length > 0 && selectable.value.every((c) => selected.has(c.user_id)))

function toggle(c: CustomerItem) {
  if (selected.has(c.user_id)) selected.delete(c.user_id)
  else if (selected.size < BULK_LIMIT) selected.set(c.user_id, c.email)
}

function toggleAll() {
  const select = !allSelected.value
  selected.clear()
  if (select) for (const c of selectable.value) selected.set(c.user_id, c.email)
}

const targetText = computed(() =>
  targets.value.length === 1 ? targets.value[0].label : t('sales.customers.selectedCount', { count: targets.value.length })
)
const dialogOwners = computed(() => {
  const single = targets.value.length === 1 ? targets.value[0] : null
  const ids = new Set(targets.value.map((x) => x.id))
  return owners.value.filter((o) => !ids.has(o.id) && o.id !== single?.ownerId)
})

function openSingle(c: CustomerItem) {
  targets.value = [{ id: c.user_id, label: c.email, ownerId: c.owner_id }]
  void loadOwners()
}

function openBulk() {
  targets.value = Array.from(selected, ([id, label]) => ({ id, label, ownerId: null }))
  void loadOwners()
}

function openHistory(c: CustomerItem) {
  historyFor.value = c
}

async function submitChange(ownerId: number | null, reason: string) {
  if (busy.value || !targets.value.length) return
  busy.value = true
  const labels = new Map(targets.value.map((x) => [x.id, x.label]))
  try {
    const res = await props.adapter.changeOwner([...labels.keys()], ownerId, reason)
    failures.value = (res.failed || []).map((f) => ({
      user_id: f.user_id,
      label: labels.get(f.user_id) || `#${f.user_id}`,
      message: translated(`sales.errors.${f.code}`, f.message)
    }))
    if (failures.value.length) {
      appStore.showError(t('sales.customers.partial', { updated: res.updated, failed: failures.value.length }))
    } else {
      appStore.showSuccess(t('sales.owner.saved'))
    }
    targets.value = []
    await reload()
  } catch (err) {
    appStore.showError(extractI18nErrorMessage(err, t, 'sales.errors', t('sales.saveFailed')))
  } finally {
    busy.value = false
  }
}

onMounted(() => {
  if (!props.readOnly) void loadOwners()
  void reload()
})
</script>
