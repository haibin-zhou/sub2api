<template>
  <AppLayout>
    <div class="space-y-6">
      <div v-if="loading" class="flex justify-center py-12">
        <LoadingSpinner />
      </div>

      <div v-else-if="!overview?.is_distributor" class="card p-8 text-center text-gray-600 dark:text-gray-300" data-testid="not-distributor">
        {{ t('distribution.center.notDistributor') }}
      </div>

      <template v-else>
        <div class="rounded-lg bg-primary-50 p-4 text-sm text-primary-800 dark:bg-primary-900/20 dark:text-primary-200" data-testid="banner">
          {{ t('distribution.center.banner', { days: overview.eligible_days, low: overview.low_usd, high: overview.high_usd }) }}
          <p v-if="overview.renewal" class="mt-1" data-testid="banner-renewal">{{ renewalBanner }}</p>
        </div>
        <div v-if="overview.status === 'suspended'" class="rounded-lg bg-amber-50 p-3 text-sm text-amber-800 dark:bg-amber-900/20 dark:text-amber-200">
          {{ t('distribution.center.suspendedNotice') }}
        </div>

        <div class="card p-5">
          <div class="mb-2 text-sm font-medium text-gray-500 dark:text-gray-400">{{ t('distribution.center.inviteLink') }}</div>
          <div class="flex items-center gap-2">
            <code class="flex-1 truncate rounded bg-gray-100 px-3 py-2 text-sm dark:bg-dark-700" data-testid="invite-link">{{ inviteLink }}</code>
            <button type="button" class="btn btn-secondary" @click="copyLink">{{ t('distribution.center.copy') }}</button>
          </div>
          <div class="mt-4 flex flex-wrap gap-x-8 gap-y-2 text-sm">
            <div>
              <span class="text-gray-500 dark:text-gray-400">{{ t('distribution.center.inviteeCount') }}</span>
              <span class="ml-2 text-lg font-semibold">{{ overview.invitee_count }}</span>
            </div>
            <div>
              <span class="text-gray-500 dark:text-gray-400">{{ t('distribution.center.convertedCount') }}</span>
              <span class="ml-2 text-lg font-semibold">{{ overview.converted_count }}</span>
            </div>
            <div v-if="overview.renewal_count !== undefined" data-testid="renewal-count">
              <span class="text-gray-500 dark:text-gray-400">{{ t('distribution.center.renewalCount') }}</span>
              <span class="ml-2 text-lg font-semibold">{{ overview.renewal_count }}</span>
            </div>
          </div>
        </div>

        <div class="grid grid-cols-1 gap-4 md:grid-cols-3">
          <div class="card p-5" data-testid="card-pending">
            <div class="text-sm text-gray-500 dark:text-gray-400">{{ t('distribution.center.pending') }}</div>
            <div class="mt-1 text-2xl font-semibold">{{ money(overview.pending_usd) }}</div>
          </div>
          <div class="card p-5" data-testid="card-unpaid">
            <div class="text-sm text-gray-500 dark:text-gray-400">{{ t('distribution.center.unpaid') }}</div>
            <div class="mt-1 text-2xl font-semibold">{{ money(overview.unpaid_usd) }}</div>
          </div>
          <div class="card p-5" data-testid="card-paid">
            <div class="text-sm text-gray-500 dark:text-gray-400">{{ t('distribution.center.paid') }}</div>
            <div class="mt-1 text-2xl font-semibold">{{ money(overview.paid_usd) }}</div>
          </div>
        </div>

        <ReviewList
          v-if="isSalesManager"
          :adapter="distributorReviewAdapter"
          :title="t('sales.reviews.title')"
          @changed="onReviewChanged"
        />
        <CustomerList
          v-if="showCustomers"
          :key="customersVersion"
          :adapter="distributorCustomerAdapter"
          :read-only="!isSalesManager"
          :title="t('sales.customers.title')"
        />
        <MyContactCard v-if="isSalesManager" />

        <ChildDistributorsSection
          v-if="showChildren"
          :read-only="overview.status === 'suspended' || !overview.can_manage_children"
          :own-low="overview.low_usd"
          :own-high="overview.high_usd"
          :own-renewal="overview.renewal"
        />

        <div class="card overflow-x-auto">
          <div class="border-b border-gray-100 px-5 py-3 font-medium dark:border-dark-700">{{ t('distribution.center.statements') }}</div>
          <div v-if="statements.length === 0" class="p-6 text-center text-sm text-gray-500">{{ t('distribution.center.noStatements') }}</div>
          <table v-else class="w-full text-sm">
            <thead class="text-left text-gray-500 dark:text-gray-400">
              <tr>
                <th class="px-4 py-2">{{ t('distribution.center.period') }}</th>
                <th class="px-4 py-2">{{ t('distribution.center.count') }}</th>
                <th class="px-4 py-2">{{ t('distribution.center.amount') }}</th>
                <th class="px-4 py-2">{{ t('distribution.center.status') }}</th>
                <th class="px-4 py-2">{{ t('distribution.center.paidAt') }}</th>
              </tr>
            </thead>
            <tbody>
              <template v-for="s in statements" :key="s.id">
                <tr
                  class="cursor-pointer border-t border-gray-100 hover:bg-gray-50 dark:border-dark-700 dark:hover:bg-dark-800"
                  :data-testid="`statement-row-${s.id}`"
                  @click="toggleStatement(s.id)"
                >
                  <td class="px-4 py-2">{{ s.period }}</td>
                  <td class="px-4 py-2">{{ s.commission_count }}</td>
                  <td class="px-4 py-2">{{ money(s.total_usd) }}</td>
                  <td class="px-4 py-2">{{ t(`distribution.center.statementStatus.${s.status}`) }}</td>
                  <td class="px-4 py-2">{{ s.paid_at ? formatDateTime(s.paid_at) : '-' }}</td>
                </tr>
                <tr v-if="expandedId === s.id" class="bg-gray-50 dark:bg-dark-800">
                  <td colspan="5" class="px-4 py-3" :data-testid="`statement-detail-${s.id}`">
                    <div v-if="detailLoading" class="py-2"><LoadingSpinner /></div>
                    <template v-else-if="detail">
                      <table class="w-full text-xs">
                        <thead class="text-left text-gray-500 dark:text-gray-400">
                          <tr>
                            <th class="py-1 pr-3">{{ t('distribution.center.invitee') }}</th>
                            <th class="py-1 pr-3">{{ t('distribution.center.plan') }}</th>
                            <th class="py-1 pr-3">{{ t('distribution.center.tier') }}</th>
                            <th class="py-1 pr-3">{{ t('distribution.center.activatedAt') }}</th>
                            <th class="py-1">{{ t('distribution.center.amount') }}</th>
                          </tr>
                        </thead>
                        <tbody>
                          <tr v-for="c in detail.items || []" :key="c.id">
                            <td class="py-1 pr-3">
                              {{ c.invitee_email }}
                              <CommissionKindTag :kind="c.kind" />
                              <CommissionRoleTag :role="c.role" :source-name="c.source_distributor_name" />
                            </td>
                            <td class="py-1 pr-3">{{ c.plan_name }}</td>
                            <td class="py-1 pr-3">{{ t(`distribution.center.tierName.${c.tier}`) }}</td>
                            <td class="py-1 pr-3">{{ formatDateOnly(c.order_completed_at) }}</td>
                            <td class="py-1">{{ money(c.amount_usd) }}</td>
                          </tr>
                        </tbody>
                      </table>
                      <div v-if="detail.adjustments?.length" class="mt-3 text-xs">
                        <div class="mb-1 font-medium">{{ t('distribution.center.adjustments') }}</div>
                        <div v-for="(a, i) in detail.adjustments" :key="i" class="flex gap-3">
                          <span>{{ money(a.amount_usd) }}</span>
                          <span class="text-gray-500">{{ t('distribution.center.adjustmentReason') }}: {{ a.reason }}</span>
                        </div>
                      </div>
                    </template>
                  </td>
                </tr>
              </template>
            </tbody>
          </table>
        </div>

        <div class="card overflow-x-auto">
          <div class="border-b border-gray-100 px-5 py-3 font-medium dark:border-dark-700">{{ t('distribution.center.commissions') }}</div>
          <div v-if="commissionsError" class="p-6 text-center text-sm text-red-600 dark:text-red-400" data-testid="commissions-error">
            {{ t('distribution.center.commissionsLoadFailed') }}
            <button type="button" class="btn btn-secondary ml-2 px-2 py-1 text-xs" @click="loadCommissions">{{ t('distribution.center.retry') }}</button>
          </div>
          <div v-else-if="commissions.length === 0" class="p-6 text-center text-sm text-gray-500">{{ t('distribution.center.noCommissions') }}</div>
          <table v-else class="w-full text-sm">
            <thead class="text-left text-gray-500 dark:text-gray-400">
              <tr>
                <th class="px-4 py-2">{{ t('distribution.center.invitee') }}</th>
                <th class="px-4 py-2">{{ t('distribution.center.plan') }}</th>
                <th class="px-4 py-2">{{ t('distribution.center.amount') }}</th>
                <th class="px-4 py-2">{{ t('distribution.center.activatedAt') }}</th>
                <th class="px-4 py-2">{{ t('distribution.center.eligibleAt') }}</th>
                <th class="px-4 py-2">{{ t('distribution.center.status') }}</th>
                <th class="px-4 py-2">{{ t('distribution.center.settleHint') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="c in commissions" :key="c.id" class="border-t border-gray-100 dark:border-dark-700">
                <td class="px-4 py-2">
                  {{ c.invitee_email }}
                  <CommissionKindTag :kind="c.kind" />
                  <CommissionRoleTag :role="c.role" :source-name="c.source_distributor_name" />
                </td>
                <td class="px-4 py-2">{{ c.plan_name }}</td>
                <td class="px-4 py-2">{{ money(c.amount_usd) }}</td>
                <td class="px-4 py-2">{{ formatDateOnly(c.order_completed_at) }}</td>
                <td class="px-4 py-2">{{ formatDateOnly(c.eligible_at) }}</td>
                <td class="px-4 py-2">
                  {{ t(`distribution.center.commissionStatus.${c.status}`) }}
                  <span v-if="c.status === 'void' && c.void_reason" class="text-xs text-gray-500" data-testid="void-reason">({{ c.void_reason }})</span>
                </td>
                <td class="px-4 py-2">
                  <template v-if="c.status === 'pending'">{{ t('distribution.center.pendingSettleHint') }}</template>
                  <template v-else-if="c.statement_period">{{ c.statement_period }}</template>
                  <template v-else>-</template>
                </td>
              </tr>
            </tbody>
          </table>
          <Pagination
            v-if="pagination.total > 0"
            :page="pagination.page"
            :total="pagination.total"
            :page-size="pagination.page_size"
            @update:page="handlePageChange"
            @update:pageSize="handlePageSizeChange"
          />
        </div>
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { useClipboard } from '@/composables/useClipboard'
import {
  distributorAPI,
  type DistributorCommission,
  type DistributorOverview,
  type DistributorStatement,
} from '@/api/distributor'
import { formatPaymentAmount } from '@/components/payment/currency'
import { formatDateOnly, formatDateTime } from '@/utils/format'
import { extractApiErrorMessage } from '@/utils/apiError'
import AppLayout from '@/components/layout/AppLayout.vue'
import Pagination from '@/components/common/Pagination.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import ChildDistributorsSection from '@/components/distribution/ChildDistributorsSection.vue'
import CommissionRoleTag from '@/components/distribution/CommissionRoleTag.vue'
import CommissionKindTag from '@/components/distribution/CommissionKindTag.vue'
import { formatRenewal } from '@/components/distribution/renewal'
import ReviewList from '@/components/sales/ReviewList.vue'
import CustomerList from '@/components/sales/CustomerList.vue'
import MyContactCard from '@/components/sales/MyContactCard.vue'
import { distributorCustomerAdapter, distributorReviewAdapter } from '@/components/sales/adapters'
import { useSalesBadgeStore } from '@/stores/salesBadge'

const { t } = useI18n()
const appStore = useAppStore()
const { copyToClipboard } = useClipboard()

const loading = ref(true)
const overview = ref<DistributorOverview | null>(null)
const statements = ref<DistributorStatement[]>([])
const commissions = ref<DistributorCommission[]>([])
const commissionsError = ref(false)
const pagination = reactive({ page: 1, page_size: 20, total: 0 })

const expandedId = ref<number | null>(null)
const detail = ref<DistributorStatement | null>(null)
const detailLoading = ref(false)

const money = (v: number) => formatPaymentAmount(v ?? 0, 'USD')

const inviteLink = computed(() => {
  const code = overview.value?.aff_code
  if (!code) return ''
  const origin = typeof window === 'undefined' ? '' : window.location.origin
  return `${origin}/register?aff=${encodeURIComponent(code)}`
})

const showChildren = computed(() => {
  const o = overview.value
  return !!o && (!!o.can_manage_children || (o.level === 1 && o.status === 'suspended'))
})

// 生效中的一级分销商是销售经理；二级只能查看自己的客户
const isSalesManager = computed(() => overview.value?.status === 'active' && overview.value.level === 1)
const showCustomers = computed(
  () => overview.value?.status === 'active' && (overview.value.level === 1 || overview.value.level === 2)
)
const customersVersion = ref(0)

function onReviewChanged() {
  customersVersion.value++
  void useSalesBadgeStore().loadDistributor()
}

const renewalBanner = computed(() => {
  const o = overview.value
  if (!o?.renewal) return ''
  if (o.renewal.mode === 'none') return t('distribution.center.renewalNone')
  const key = o.renewal.mode === 'percent' ? 'renewalPercent' : 'renewalFixed'
  return t(`distribution.center.${key}`, { rule: formatRenewal(t, o.renewal), days: o.eligible_days })
})

async function copyLink() {
  await copyToClipboard(inviteLink.value, t('distribution.center.linkCopied'))
}

async function loadCommissions() {
  try {
    const res = await distributorAPI.listCommissions({ page: pagination.page, page_size: pagination.page_size })
    commissions.value = res.items || []
    pagination.total = res.total
    commissionsError.value = false
  } catch (err) {
    commissionsError.value = true
    appStore.showError(extractApiErrorMessage(err, t('distribution.center.loadFailed')))
  }
}

async function toggleStatement(id: number) {
  if (expandedId.value === id) {
    expandedId.value = null
    return
  }
  expandedId.value = id
  detail.value = null
  detailLoading.value = true
  try {
    const res = await distributorAPI.getStatement(id)
    if (expandedId.value === id) detail.value = res
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('distribution.center.loadFailed')))
  } finally {
    if (expandedId.value === id) detailLoading.value = false
  }
}

function handlePageChange(page: number) {
  pagination.page = page
  void loadCommissions()
}

function handlePageSizeChange(size: number) {
  pagination.page_size = size
  pagination.page = 1
  void loadCommissions()
}

onMounted(async () => {
  try {
    overview.value = await distributorAPI.getOverview()
    if (overview.value?.is_distributor) {
      const [stmts] = await Promise.all([
        distributorAPI.listStatements({ page: 1, page_size: 50 }),
        loadCommissions(),
      ])
      statements.value = stmts.items || []
    }
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('distribution.center.loadFailed')))
  } finally {
    loading.value = false
  }
})
</script>
