<template>
  <div class="card overflow-hidden" data-testid="children-section">
    <div class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-100 px-5 py-3 dark:border-dark-700">
      <span class="font-medium">{{ t('distribution.children.title') }}</span>
      <button type="button" class="btn btn-primary px-3 py-1.5 text-sm" data-testid="child-add" :disabled="readOnly" @click="openCreate">
        {{ t('distribution.children.add') }}
      </button>
    </div>
    <p v-if="readOnly" class="px-5 pt-3 text-xs text-amber-700 dark:text-amber-300" data-testid="children-readonly">
      {{ t('distribution.children.readOnly') }}
    </p>

    <div v-if="loading && !items.length" class="flex justify-center py-6"><LoadingSpinner /></div>
    <div v-else-if="loadError" class="p-6 text-center text-sm text-red-600 dark:text-red-400" data-testid="children-error">
      {{ t('distribution.children.loadFailed') }}
      <button type="button" class="btn btn-secondary ml-2 px-2 py-1 text-xs" @click="load">{{ t('distribution.center.retry') }}</button>
    </div>
    <div v-else-if="!items.length" class="p-6 text-center text-sm text-gray-500">{{ t('distribution.children.empty') }}</div>
    <ul v-else class="divide-y divide-gray-100 dark:divide-dark-700">
      <li v-for="c in items" :key="c.user_id" class="space-y-3 px-5 py-4 text-sm" :data-testid="`child-row-${c.user_id}`">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div class="min-w-0 flex-1">
            <div class="break-all font-medium">{{ c.display_name || c.email }}</div>
            <div v-if="c.display_name" class="break-all text-xs text-gray-500 dark:text-gray-400">{{ c.email }}</div>
          </div>
          <div class="flex items-center gap-2">
            <span class="text-xs text-gray-500 dark:text-gray-400">{{ t(`distribution.children.status.${c.status}`) }}</span>
            <Toggle
              :model-value="c.status === 'active'"
              class="disabled:cursor-not-allowed disabled:opacity-50"
              :disabled="readOnly || c.suspended_by_admin || busy.has(c.user_id)"
              :aria-label="t('distribution.children.toggleLabel', { name: c.display_name || c.email })"
              data-testid="child-toggle"
              @update:model-value="onToggle(c, $event)"
            />
            <button type="button" class="btn btn-secondary px-2 py-1 text-xs" data-testid="child-edit" :disabled="readOnly" @click="openEdit(c)">
              {{ t('common.edit') }}
            </button>
          </div>
        </div>
        <p v-if="c.suspended_by_admin" class="text-xs text-amber-700 dark:text-amber-300" data-testid="child-admin-locked">
          {{ t('distribution.children.lockedByAdmin') }}
        </p>
        <dl class="grid grid-cols-2 gap-x-4 gap-y-2 sm:grid-cols-4">
          <div>
            <dt class="text-xs text-gray-500 dark:text-gray-400">{{ t('distribution.children.amounts') }}</dt>
            <dd data-testid="child-amounts">{{ money(c.effective_low_usd) }} / {{ money(c.effective_high_usd) }}</dd>
            <dd class="text-xs text-gray-500 dark:text-gray-400" data-testid="child-renewal">{{ formatRenewal(t, c.renewal) }}</dd>
          </div>
          <div>
            <dt class="text-xs text-gray-500 dark:text-gray-400">{{ t('distribution.center.inviteeCount') }}</dt>
            <dd>{{ c.invitee_count }}</dd>
          </div>
          <div>
            <dt class="text-xs text-gray-500 dark:text-gray-400">{{ t('distribution.center.convertedCount') }}</dt>
            <dd>{{ c.converted_count }}</dd>
          </div>
          <div>
            <dt class="text-xs text-gray-500 dark:text-gray-400">{{ t('distribution.children.myIncome') }}</dt>
            <dd>{{ money(c.parent_income_usd) }}</dd>
          </div>
        </dl>
      </li>
    </ul>
    <Pagination
      v-if="pagination.total > pagination.page_size"
      :page="pagination.page"
      :total="pagination.total"
      :page-size="pagination.page_size"
      @update:page="onPage"
      @update:pageSize="onPageSize"
    />

    <ChildFormDialog
      :show="formShow"
      :child="editing"
      :own-low="ownLow"
      :own-high="ownHigh"
      :own-renewal="ownRenewal"
      @close="formShow = false"
      @saved="onSaved"
    />
    <ConfirmDialog
      :show="!!confirmTarget"
      :title="t('distribution.children.disableTitle')"
      :message="t('distribution.children.disableMessage', { name: confirmTarget?.display_name || confirmTarget?.email || '' })"
      danger
      @confirm="confirmDisable"
      @cancel="confirmTarget = null"
    />
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { distributorAPI, type ChildDistributor, type RenewalRule } from '@/api/distributor'
import { useAppStore } from '@/stores/app'
import { extractI18nErrorMessage } from '@/utils/apiError'
import { formatPaymentAmount } from '@/components/payment/currency'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Pagination from '@/components/common/Pagination.vue'
import Toggle from '@/components/common/Toggle.vue'
import ChildFormDialog from './ChildFormDialog.vue'
import { formatRenewal } from './renewal'

const props = defineProps<{ readOnly: boolean; ownLow: number; ownHigh: number; ownRenewal?: RenewalRule }>()

const { t } = useI18n()
const appStore = useAppStore()

const items = ref<ChildDistributor[]>([])
const loading = ref(false)
const loadError = ref(false)
const pagination = reactive({ page: 1, page_size: 20, total: 0 })
const busy = reactive(new Set<number>())
const formShow = ref(false)
const editing = ref<ChildDistributor | null>(null)
const confirmTarget = ref<ChildDistributor | null>(null)

const money = (v: number) => formatPaymentAmount(v ?? 0, 'USD')

async function load() {
  loading.value = true
  try {
    const res = await distributorAPI.listChildren({ page: pagination.page, page_size: pagination.page_size })
    items.value = res.items || []
    pagination.total = res.total
    loadError.value = false
  } catch (err) {
    loadError.value = true
    appStore.showError(extractI18nErrorMessage(err, t, 'distribution.errors', t('distribution.children.loadFailed')))
  } finally {
    loading.value = false
  }
}

function onPage(page: number) {
  pagination.page = page
  void load()
}

function onPageSize(size: number) {
  pagination.page_size = size
  pagination.page = 1
  void load()
}

function openCreate() {
  editing.value = null
  formShow.value = true
}

function openEdit(c: ChildDistributor) {
  editing.value = c
  formShow.value = true
}

function onSaved() {
  formShow.value = false
  void load()
}

function onToggle(c: ChildDistributor, enabled: boolean) {
  if (busy.has(c.user_id)) return
  if (enabled) void setStatus(c, 'active')
  else confirmTarget.value = c
}

function confirmDisable() {
  const c = confirmTarget.value
  confirmTarget.value = null
  if (c) void setStatus(c, 'suspended')
}

// 开关状态只在后端确认后才改变；失败时重新拉取列表。
async function setStatus(c: ChildDistributor, status: ChildDistributor['status']) {
  if (props.readOnly || busy.has(c.user_id)) return
  busy.add(c.user_id)
  try {
    const updated = await distributorAPI.updateChild(c.user_id, { status })
    items.value = items.value.map((item) => (item.user_id === updated.user_id ? updated : item))
    appStore.showSuccess(t('distribution.children.saved'))
  } catch (err) {
    appStore.showError(extractI18nErrorMessage(err, t, 'distribution.errors', t('distribution.children.saveFailed')))
    await load()
  } finally {
    busy.delete(c.user_id)
  }
}

onMounted(load)
</script>
