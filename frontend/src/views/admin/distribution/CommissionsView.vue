<template>
  <AppLayout>
    <div class="space-y-6">
      <div
        v-if="unmappedPlans.length"
        class="rounded-lg border border-blue-200 bg-blue-50 px-4 py-3 text-sm text-blue-800 dark:border-blue-800 dark:bg-blue-900/20 dark:text-blue-200"
        data-testid="unmapped-warning"
      >
        {{ t('admin.distribution.commissions.unmappedInfo', { plans: unmappedPlans.map((p) => p.name).join('、') }) }}
      </div>

      <div class="flex flex-wrap items-center gap-3">
        <select v-model.number="filters.distributor_id" class="input w-56" data-testid="filter-distributor" @change="reload(true)">
          <option :value="0">{{ t('admin.distribution.commissions.allDistributors') }}</option>
          <option v-for="d in distributors" :key="d.user_id" :value="d.user_id">{{ d.email }}</option>
        </select>
        <select v-model="filters.status" class="input w-40" data-testid="filter-status" @change="reload(true)">
          <option value="">{{ t('admin.distribution.commissions.allStatuses') }}</option>
          <option v-for="s in statuses" :key="s" :value="s">{{ t(`admin.distribution.commissionStatus.${s}`) }}</option>
        </select>
        <button class="btn btn-secondary" :disabled="loading" :title="t('common.refresh')" @click="reload()">
          <Icon name="refresh" size="md" :class="loading ? 'animate-spin' : ''" />
        </button>
      </div>

      <div class="card overflow-hidden">
        <div v-if="loading && !items.length" class="flex items-center justify-center py-12"><LoadingSpinner /></div>
        <div v-else-if="!items.length" class="py-12 text-center text-sm text-gray-500 dark:text-gray-400">
          {{ t('admin.distribution.commissions.empty') }}
        </div>
        <div v-else class="overflow-x-auto">
          <table class="w-full text-sm">
            <thead class="bg-gray-50 text-left text-xs text-gray-500 dark:bg-dark-700 dark:text-gray-400">
              <tr>
                <th class="px-4 py-3 font-medium">{{ t('admin.distribution.commissions.columns.distributor') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.distribution.commissions.columns.invitee') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.distribution.commissions.columns.plan') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.distribution.commissions.columns.tier') }}</th>
                <th class="px-4 py-3 text-right font-medium">{{ t('admin.distribution.commissions.columns.amount') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.distribution.commissions.columns.completedAt') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.distribution.commissions.columns.eligibleAt') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.distribution.commissions.columns.status') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.distribution.commissions.columns.period') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.distribution.commissions.columns.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr v-for="c in items" :key="c.id" class="text-gray-700 dark:text-gray-300" data-testid="commission-row">
                <td class="px-4 py-3">{{ c.distributor_email }}</td>
                <td class="px-4 py-3">
                  {{ c.invitee_email }}
                  <CommissionKindTag :kind="c.kind" />
                  <CommissionRoleTag :role="c.role" :source-name="c.source_distributor_name" />
                </td>
                <td class="px-4 py-3">{{ c.plan_name }}</td>
                <td class="px-4 py-3">{{ t(`admin.distribution.tier.${c.tier}`) }}</td>
                <td class="px-4 py-3 text-right">{{ usd(c.amount_usd) }}</td>
                <td class="px-4 py-3 whitespace-nowrap">{{ formatDateTime(c.order_completed_at) }}</td>
                <td class="px-4 py-3 whitespace-nowrap">{{ formatDate(c.eligible_at) }}</td>
                <td class="px-4 py-3">
                  {{ t(`admin.distribution.commissionStatus.${c.status}`) }}
                  <span v-if="c.status === 'void' && c.void_reason" class="text-xs text-gray-500">({{ c.void_reason }})</span>
                </td>
                <td class="px-4 py-3">{{ c.statement_period || '-' }}</td>
                <td class="px-4 py-3">
                  <button v-if="c.status === 'pending' || c.status === 'billed'" class="btn btn-secondary px-2 py-1 text-xs" data-testid="void-btn" @click="openVoid(c)">
                    {{ t('admin.distribution.commissions.void') }}
                  </button>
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
      </div>
    </div>

    <BaseDialog :show="voidShow" :title="t('admin.distribution.commissions.voidTitle')" @close="voidShow = false">
      <div class="space-y-2">
        <label class="input-label">{{ t('admin.distribution.commissions.voidReason') }}</label>
        <textarea v-model="voidReason" rows="3" class="input" data-testid="void-reason" />
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button class="btn btn-secondary" @click="voidShow = false">{{ t('common.cancel') }}</button>
          <button class="btn btn-primary" data-testid="void-submit" :disabled="voiding" @click="submitVoid">{{ t('common.confirm') }}</button>
        </div>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import {
  distributorsAdminAPI,
  type CommissionStatus,
  type CommissionView,
  type DistributionSettings,
  type DistributorView,
} from '@/api/admin/distributors'
import { adminPaymentAPI } from '@/api/admin/payment'
import type { SubscriptionPlan } from '@/types/payment'
import { extractApiErrorCode, extractApiErrorMessage } from '@/utils/apiError'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import CommissionRoleTag from '@/components/distribution/CommissionRoleTag.vue'
import CommissionKindTag from '@/components/distribution/CommissionKindTag.vue'
import { distributorErrorText, formatDate, formatDateTime, usd } from './utils'

const { t } = useI18n()
const appStore = useAppStore()

const statuses: CommissionStatus[] = ['pending', 'billed', 'settled', 'void']
const loading = ref(false)
const items = ref<CommissionView[]>([])
const distributors = ref<DistributorView[]>([])
const settings = ref<DistributionSettings | null>(null)
const plans = ref<SubscriptionPlan[]>([])
const pagination = reactive({ page: 1, page_size: 20, total: 0 })
const filters = reactive({ distributor_id: 0, status: '' as CommissionStatus | '' })

const unmappedPlans = computed(() => {
  if (!settings.value) return []
  const tiers = settings.value.plan_tiers ?? {}
  return plans.value.filter((p) => p.for_sale && !(String(p.id) in tiers))
})

async function reload(resetPage = false) {
  if (resetPage) pagination.page = 1
  loading.value = true
  try {
    const res = await distributorsAdminAPI.listCommissions({
      distributor_id: filters.distributor_id || undefined,
      status: filters.status || undefined,
      page: pagination.page,
      page_size: pagination.page_size,
    })
    items.value = res.items
    pagination.total = res.total
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.distribution.loadFailed')))
  } finally {
    loading.value = false
  }
}

async function loadAux() {
  try {
    const [s, p, d] = await Promise.all([
      distributorsAdminAPI.getSettings(),
      adminPaymentAPI.getPlans(),
      distributorsAdminAPI.listDistributors({ page: 1, page_size: 200 }),
    ])
    settings.value = s
    plans.value = p.data || []
    distributors.value = d.items
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.distribution.loadFailed')))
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

const voidShow = ref(false)
const voidReason = ref('')
const voiding = ref(false)
const voidTarget = ref<CommissionView | null>(null)

function openVoid(c: CommissionView) {
  voidTarget.value = c
  voidReason.value = ''
  voidShow.value = true
}

async function submitVoid() {
  const reason = voidReason.value.trim()
  if (!reason) {
    appStore.showError(t('admin.distribution.commissions.voidReasonRequired'))
    return
  }
  if (!voidTarget.value) return
  voiding.value = true
  try {
    await distributorsAdminAPI.voidCommission(voidTarget.value.id, reason)
    appStore.showSuccess(t('admin.distribution.commissions.voided'))
    voidShow.value = false
    await reload()
  } catch (err) {
    appStore.showError(
      distributorErrorText(t, extractApiErrorCode(err), extractApiErrorMessage(err, ''), t('admin.distribution.saveFailed'))
    )
  } finally {
    voiding.value = false
  }
}

onMounted(() => {
  loadAux()
  reload()
})
</script>
