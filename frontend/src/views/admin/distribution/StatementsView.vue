<template>
  <AppLayout>
    <div class="space-y-6">
      <div class="flex flex-wrap items-center gap-3">
        <input v-model="filters.period" type="text" class="input w-32" placeholder="YYYY-MM" data-testid="filter-period" @keyup.enter="reload(true)" />
        <select v-model="filters.status" class="input w-36" data-testid="filter-status" @change="reload(true)">
          <option value="">{{ t('admin.distribution.statements.allStatuses') }}</option>
          <option value="unpaid">{{ t('admin.distribution.statementStatus.unpaid') }}</option>
          <option value="paid">{{ t('admin.distribution.statementStatus.paid') }}</option>
        </select>
        <button class="btn btn-secondary" :disabled="loading" :title="t('common.refresh')" @click="reload()">
          <Icon name="refresh" size="md" :class="loading ? 'animate-spin' : ''" />
        </button>
        <div class="ml-auto flex flex-wrap items-center gap-2">
          <button class="btn btn-secondary" data-testid="batch-confirm-btn" :disabled="!selectedIds.length" @click="openBatchConfirm">
            {{ t('admin.distribution.statements.batchConfirm') }}<span v-if="selectedIds.length"> ({{ selectedIds.length }})</span>
          </button>
          <button class="btn btn-secondary" data-testid="export-btn" :disabled="exporting" @click="exportCsv">
            {{ t('admin.distribution.statements.exportCsv') }}
          </button>
          <input v-model="settleDate" type="date" class="input w-40" data-testid="settle-date" :title="t('admin.distribution.statements.settleDateHint')" />
          <button class="btn btn-primary" data-testid="run-settlement-btn" :disabled="running" @click="openSettlement">
            {{ t('admin.distribution.statements.runSettlement') }}
          </button>
        </div>
      </div>

      <div class="card overflow-hidden">
        <div v-if="loading && !items.length" class="flex items-center justify-center py-12"><LoadingSpinner /></div>
        <div v-else-if="!items.length" class="py-12 text-center text-sm text-gray-500 dark:text-gray-400">
          {{ t('admin.distribution.statements.empty') }}
        </div>
        <div v-else class="overflow-x-auto">
          <table class="w-full text-sm">
            <thead class="bg-gray-50 text-left text-xs text-gray-500 dark:bg-dark-700 dark:text-gray-400">
              <tr>
                <th class="w-10 px-4 py-3">
                  <input type="checkbox" data-testid="select-all" :checked="allSelected" :disabled="!selectableIds.length" @change="toggleAll" />
                </th>
                <th class="px-4 py-3 font-medium">{{ t('admin.distribution.statements.columns.period') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.distribution.statements.columns.distributor') }}</th>
                <th class="px-4 py-3 text-right font-medium">{{ t('admin.distribution.statements.columns.count') }}</th>
                <th class="px-4 py-3 text-right font-medium">{{ t('admin.distribution.statements.columns.commission') }}</th>
                <th class="px-4 py-3 text-right font-medium">{{ t('admin.distribution.statements.columns.adjustment') }}</th>
                <th class="px-4 py-3 text-right font-medium">{{ t('admin.distribution.statements.columns.total') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.distribution.statements.columns.status') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.distribution.statements.columns.paidAt') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.distribution.statements.columns.actions') }}</th>
              </tr>
            </thead>
            <tbody>
              <template v-for="s in items" :key="s.id">
                <tr class="border-t border-gray-100 text-gray-700 dark:border-dark-700 dark:text-gray-300" data-testid="statement-row">
                  <td class="px-4 py-3">
                    <input v-if="s.status === 'unpaid'" v-model="selected[s.id]" type="checkbox" data-testid="select-row" />
                  </td>
                  <td class="px-4 py-3">{{ s.period }}</td>
                  <td class="px-4 py-3">{{ s.distributor_email }}</td>
                  <td class="px-4 py-3 text-right">{{ s.commission_count }}</td>
                  <td class="px-4 py-3 text-right">{{ usd(s.commission_usd) }}</td>
                  <td class="px-4 py-3 text-right">{{ usd(s.adjustment_usd) }}</td>
                  <td class="px-4 py-3 text-right font-medium">{{ usd(s.total_usd) }}</td>
                  <td class="px-4 py-3">{{ t(`admin.distribution.statementStatus.${s.status}`) }}</td>
                  <td class="px-4 py-3 whitespace-nowrap">{{ s.paid_at ? formatDateTime(s.paid_at) : '-' }}</td>
                  <td class="px-4 py-3 whitespace-nowrap">
                    <button class="btn btn-secondary mr-1 px-2 py-1 text-xs" data-testid="expand-btn" @click="toggleExpand(s)">
                      {{ expanded[s.id] ? t('admin.distribution.statements.collapse') : t('admin.distribution.statements.expand') }}
                    </button>
                    <template v-if="s.status === 'unpaid'">
                      <button class="btn btn-secondary mr-1 px-2 py-1 text-xs" data-testid="adjust-btn" @click="openAdjust(s)">
                        {{ t('admin.distribution.statements.addAdjustment') }}
                      </button>
                      <button class="btn btn-primary px-2 py-1 text-xs" data-testid="confirm-btn" :disabled="!!confirming[s.id]" @click="openConfirm(s)">
                        {{ t('admin.distribution.statements.confirm') }}
                      </button>
                    </template>
                  </td>
                </tr>
                <tr v-if="expanded[s.id]" class="bg-gray-50 dark:bg-dark-800" data-testid="statement-detail">
                  <td colspan="10" class="px-6 py-3">
                    <div v-if="detailLoading[s.id]" class="text-xs text-gray-500">{{ t('common.loading') }}</div>
                    <template v-else-if="details[s.id]">
                      <table class="w-full text-xs">
                        <thead class="text-left text-gray-500">
                          <tr>
                            <th class="py-1">{{ t('admin.distribution.commissions.columns.invitee') }}</th>
                            <th class="py-1">{{ t('admin.distribution.commissions.columns.plan') }}</th>
                            <th class="py-1">{{ t('admin.distribution.commissions.columns.tier') }}</th>
                            <th class="py-1 text-right">{{ t('admin.distribution.commissions.columns.amount') }}</th>
                            <th class="py-1">{{ t('admin.distribution.commissions.columns.eligibleAt') }}</th>
                            <th class="py-1">{{ t('admin.distribution.commissions.columns.status') }}</th>
                          </tr>
                        </thead>
                        <tbody>
                          <tr v-for="c in details[s.id].items || []" :key="c.id">
                            <td class="py-1">
                              {{ c.invitee_email }}
                              <CommissionKindTag :kind="c.kind" />
                              <CommissionRoleTag :role="c.role" :source-name="c.source_distributor_name" />
                            </td>
                            <td class="py-1">{{ c.plan_name }}</td>
                            <td class="py-1">{{ t(`admin.distribution.tier.${c.tier}`) }}</td>
                            <td class="py-1 text-right">{{ usd(c.amount_usd) }}</td>
                            <td class="py-1">{{ formatDate(c.eligible_at) }}</td>
                            <td class="py-1">{{ t(`admin.distribution.commissionStatus.${c.status}`) }}</td>
                          </tr>
                        </tbody>
                      </table>
                      <div class="mt-2 font-medium text-gray-600 dark:text-gray-300">{{ t('admin.distribution.statements.adjustments') }}</div>
                      <div v-if="!details[s.id].adjustments.length" class="text-xs text-gray-500">{{ t('admin.distribution.statements.noAdjustments') }}</div>
                      <ul v-else class="text-xs">
                        <li v-for="(a, i) in details[s.id].adjustments" :key="i">
                          {{ formatDateTime(a.at) }} · {{ usd(a.amount_usd) }} · {{ a.reason }}
                        </li>
                      </ul>
                    </template>
                  </td>
                </tr>
              </template>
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
      </div>
    </div>

    <BaseDialog :show="adjustShow" :title="t('admin.distribution.statements.adjustTitle')" @close="adjustShow = false">
      <div class="space-y-3">
        <div>
          <label class="input-label">{{ t('admin.distribution.statements.adjustAmount') }}</label>
          <input v-model="adjustAmount" type="number" step="0.01" class="input" data-testid="adjust-amount" />
          <p class="mt-1 text-xs text-gray-500">{{ t('admin.distribution.statements.adjustAmountHint') }}</p>
        </div>
        <div>
          <label class="input-label">{{ t('admin.distribution.statements.adjustReason') }}</label>
          <textarea v-model="adjustReason" rows="2" class="input" data-testid="adjust-reason" />
        </div>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button class="btn btn-secondary" @click="adjustShow = false">{{ t('common.cancel') }}</button>
          <button class="btn btn-primary" data-testid="adjust-submit" :disabled="adjusting" @click="submitAdjust">{{ t('common.confirm') }}</button>
        </div>
      </template>
    </BaseDialog>

    <ConfirmDialog
      :show="confirmShow"
      :title="t('admin.distribution.statements.confirmTitle')"
      :message="confirmMessage"
      danger
      @confirm="doConfirm"
      @cancel="confirmShow = false"
    />

    <ConfirmDialog
      :show="settleShow"
      :title="t('admin.distribution.statements.runSettlement')"
      :message="settleMessage"
      @confirm="runSettlement"
      @cancel="settleShow = false"
    />

    <BaseDialog :show="batchResultShow" :title="t('admin.distribution.statements.batchResultTitle')" @close="batchResultShow = false">
      <div class="space-y-3 text-sm" data-testid="batch-result">
        <p>{{ batchResultSummary }}</p>
        <ul v-if="batchFailures.length" class="space-y-1">
          <li v-for="f in batchFailures" :key="f.id" class="text-red-600 dark:text-red-400" data-testid="batch-failure">
            #{{ f.id }} {{ f.label }}：{{ f.text }}
          </li>
        </ul>
      </div>
      <template #footer>
        <div class="flex justify-end">
          <button class="btn btn-primary" data-testid="batch-result-close" @click="batchResultShow = false">{{ t('common.close') }}</button>
        </div>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { distributorsAdminAPI, type StatementStatus, type StatementView } from '@/api/admin/distributors'
import { extractApiErrorCode, extractApiErrorMessage } from '@/utils/apiError'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import CommissionRoleTag from '@/components/distribution/CommissionRoleTag.vue'
import CommissionKindTag from '@/components/distribution/CommissionKindTag.vue'
import { distributorErrorText, formatDate, formatDateTime, usd } from './utils'

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(false)
const items = ref<StatementView[]>([])
const pagination = reactive({ page: 1, page_size: 20, total: 0 })
const filters = reactive({ period: '', status: '' as StatementStatus | '' })
const selected = reactive<Record<number, boolean>>({})
const expanded = reactive<Record<number, boolean>>({})
const details = reactive<Record<number, StatementView>>({})
const detailLoading = reactive<Record<number, boolean>>({})

const selectableIds = computed(() => items.value.filter((s) => s.status === 'unpaid').map((s) => s.id))
const selectedIds = computed(() => selectableIds.value.filter((id) => selected[id]))
const allSelected = computed(() => selectableIds.value.length > 0 && selectedIds.value.length === selectableIds.value.length)

function toggleAll() {
  const next = !allSelected.value
  for (const id of selectableIds.value) selected[id] = next
}

async function reload(resetPage = false) {
  if (resetPage) pagination.page = 1
  loading.value = true
  try {
    const res = await distributorsAdminAPI.listStatements({
      period: filters.period.trim() || undefined,
      status: filters.status || undefined,
      page: pagination.page,
      page_size: pagination.page_size,
    })
    items.value = res.items
    pagination.total = res.total
    for (const k of Object.keys(selected)) delete selected[Number(k)]
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.distribution.loadFailed')))
  } finally {
    loading.value = false
  }
}

function onPage(p: number) {
  pagination.page = p
  reload()
}
function onPageSize(s: number) {
  pagination.page_size = s
  pagination.page = 1
  reload()
}

async function loadDetail(id: number) {
  detailLoading[id] = true
  try {
    details[id] = await distributorsAdminAPI.getStatement(id)
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.distribution.loadFailed')))
    expanded[id] = false
  } finally {
    detailLoading[id] = false
  }
}

async function toggleExpand(s: StatementView) {
  expanded[s.id] = !expanded[s.id]
  if (expanded[s.id] && !details[s.id]) await loadDetail(s.id)
}

// ---- 调整 ----
const adjustShow = ref(false)
const adjustTarget = ref<StatementView | null>(null)
const adjustAmount = ref<string | number>('')
const adjustReason = ref('')
const adjusting = ref(false)

function openAdjust(s: StatementView) {
  adjustTarget.value = s
  adjustAmount.value = ''
  adjustReason.value = ''
  adjustShow.value = true
}

async function submitAdjust() {
  const amount = Number(adjustAmount.value)
  if (String(adjustAmount.value).trim() === '' || !Number.isFinite(amount) || amount === 0) {
    appStore.showError(t('admin.distribution.statements.adjustAmountInvalid'))
    return
  }
  const reason = adjustReason.value.trim()
  if (!reason) {
    appStore.showError(t('admin.distribution.statements.adjustReasonRequired'))
    return
  }
  if (!adjustTarget.value) return
  adjusting.value = true
  try {
    const id = adjustTarget.value.id
    const updated = await distributorsAdminAPI.addAdjustment(id, amount, reason)
    appStore.showSuccess(t('admin.distribution.saved'))
    adjustShow.value = false
    if (details[id]) details[id] = updated
    await reload()
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.distribution.saveFailed')))
  } finally {
    adjusting.value = false
  }
}

// ---- 确认入账（单个 / 批量） ----
const confirmShow = ref(false)
const confirmMode = ref<'single' | 'batch'>('single')
const confirmTarget = ref<StatementView | null>(null)
const batchIds = ref<number[]>([])

const confirmMessage = computed(() => {
  if (confirmMode.value === 'single' && confirmTarget.value) {
    return t('admin.distribution.statements.confirmMessage', {
      email: confirmTarget.value.distributor_email,
      amount: usd(confirmTarget.value.total_usd),
    })
  }
  const total = items.value.filter((s) => batchIds.value.includes(s.id)).reduce((sum, s) => sum + s.total_usd, 0)
  return t('admin.distribution.statements.batchConfirmMessage', { count: batchIds.value.length, amount: usd(total) })
})

function openConfirm(s: StatementView) {
  confirmMode.value = 'single'
  confirmTarget.value = s
  confirmShow.value = true
}

function openBatchConfirm() {
  if (!selectedIds.value.length) return
  confirmMode.value = 'batch'
  batchIds.value = [...selectedIds.value]
  confirmShow.value = true
}

const confirming = reactive<Record<number, boolean>>({})
const batchResultShow = ref(false)
const batchResultSummary = ref('')
const batchFailures = ref<{ id: number; label: string; text: string }[]>([])

function errorText(err: unknown, fallback: string): string {
  return distributorErrorText(t, extractApiErrorCode(err), extractApiErrorMessage(err, ''), fallback)
}

async function doConfirm() {
  confirmShow.value = false
  try {
    if (confirmMode.value === 'single' && confirmTarget.value) {
      const id = confirmTarget.value.id
      if (confirming[id]) return
      confirming[id] = true
      try {
        const updated = await distributorsAdminAPI.confirmStatement(id)
        if (details[id]) details[id] = updated
        appStore.showSuccess(t('admin.distribution.statements.confirmedAmount', { amount: usd(updated.total_usd) }))
      } finally {
        confirming[id] = false
      }
    } else {
      const ids = batchIds.value
      const res = await distributorsAdminAPI.confirmBatch(ids)
      const params = { succeeded: res.succeeded, failed: res.failed }
      const byId = new Map(items.value.map((s) => [s.id, s]))
      batchResultSummary.value = t('admin.distribution.statements.batchSummary', params)
      batchFailures.value = res.results
        .filter((r) => !r.success)
        .map((r) => {
          const s = byId.get(r.id)
          return {
            id: r.id,
            label: s ? `${s.distributor_email} ${s.period}` : '',
            text: distributorErrorText(t, r.reason, r.message, t('admin.distribution.saveFailed')),
          }
        })
      if (res.failed > 0) {
        batchResultShow.value = true
      } else {
        appStore.showSuccess(batchResultSummary.value)
      }
    }
  } catch (err) {
    appStore.showError(errorText(err, t('admin.distribution.saveFailed')))
  }
  await reload()
}

// ---- 导出 / 手动结算 ----
const exporting = ref(false)
async function exportCsv() {
  exporting.value = true
  try {
    const blob = await distributorsAdminAPI.exportStatements({
      period: filters.period.trim() || undefined,
      status: filters.status || undefined,
    })
    const url = window.URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = `distributor_statements${filters.period.trim() ? `_${filters.period.trim()}` : ''}.csv`
    document.body.appendChild(link)
    link.click()
    document.body.removeChild(link)
    window.URL.revokeObjectURL(url)
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.distribution.statements.exportFailed')))
  } finally {
    exporting.value = false
  }
}

// 空 = 今天（北京时间），由后端决定；不发送 settle_date。
const settleDate = ref('')
const running = ref(false)
const settleShow = ref(false)
const settleMessage = computed(() =>
  t('admin.distribution.statements.runSettlementConfirm', {
    date: settleDate.value || t('admin.distribution.statements.todayBeijing'),
  })
)

function openSettlement() {
  if (running.value) return
  settleShow.value = true
}

async function runSettlement() {
  settleShow.value = false
  running.value = true
  try {
    const res = await distributorsAdminAPI.runSettlement(settleDate.value || undefined)
    const summary = t('admin.distribution.statements.settlementSummary', {
      period: res.period,
      statements: res.statements,
      billed: res.billed,
      voided: res.voided,
    })
    if (res.partial_failure) {
      appStore.showWarning(`${summary} ${t('admin.distribution.statements.settlementPartial')} ${res.error ?? ''}`.trim())
    } else {
      appStore.showSuccess(summary)
    }
    await reload()
  } catch (err) {
    appStore.showError(errorText(err, t('admin.distribution.statements.settlementFailed')))
  } finally {
    running.value = false
  }
}

onMounted(() => reload())
</script>
