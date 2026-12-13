<template>
  <AppLayout>
    <div class="space-y-6">
      <div class="flex items-center justify-end">
        <button class="btn btn-secondary" :disabled="loading" :title="t('common.refresh')" @click="loadAll">
          <Icon name="refresh" size="md" :class="loading ? 'animate-spin' : ''" />
        </button>
      </div>

      <!-- 上方：运营统计 -->
      <div v-if="overview" class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-5" data-testid="ops-cards">
        <div class="card p-4" data-testid="card-accounts">
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.expiring.cards.accounts') }}</p>
          <p class="mt-1 text-2xl font-bold text-gray-900 dark:text-white">{{ overview.accounts.total }}</p>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.expiring.cards.accountsDetail', overview.accounts) }}
          </p>
        </div>
        <div class="card p-4" data-testid="card-idle">
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.expiring.cards.idle') }}</p>
          <p class="mt-1 text-2xl font-bold" :class="overview.accounts.idle_7d > 0 ? 'text-amber-600 dark:text-amber-400' : 'text-gray-900 dark:text-white'">
            {{ overview.accounts.idle_7d }}
          </p>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.expiring.cards.idleDetail', { ratio: formatPercent(overview.accounts.idle_ratio) }) }}
          </p>
        </div>
        <div class="card p-4" data-testid="card-expiring">
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.expiring.cards.expiringSoon') }}</p>
          <p class="mt-1 text-2xl font-bold text-gray-900 dark:text-white">{{ overview.expiring_soon }}</p>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.expiring.cards.expiringSoonDetail') }}</p>
        </div>
        <template v-if="overview.revenue">
          <div class="card p-4" data-testid="card-paying-users">
            <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.expiring.cards.payingUsers') }}</p>
            <p class="mt-1 text-2xl font-bold text-gray-900 dark:text-white">{{ overview.revenue.paying_users }}</p>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.expiring.cards.payingUsersDetail', { count: overview.revenue.paid_orders }) }}
            </p>
          </div>
          <div class="card p-4" data-testid="card-revenue">
            <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.expiring.cards.revenue') }}</p>
            <p
              v-for="[currency, amount] in revenueEntries"
              :key="currency"
              data-testid="revenue-amount"
              class="mt-1 text-2xl font-bold text-gray-900 dark:text-white"
            >
              {{ currencySymbol(currency) }}{{ formatAmount(amount) }}
              <span class="text-sm font-medium text-gray-500 dark:text-gray-400">{{ currency }}</span>
            </p>
            <p v-if="!revenueEntries.length" class="mt-1 text-2xl font-bold text-gray-900 dark:text-white">0</p>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.expiring.cards.revenueDetail') }}</p>
          </div>
        </template>
      </div>

      <!-- 下方：未来 7 天到期列表 -->
      <div class="card overflow-hidden">
        <div v-if="loading && !items.length" class="flex items-center justify-center py-12">
          <LoadingSpinner />
        </div>
        <div v-else-if="!items.length" class="py-12 text-center text-sm text-gray-500 dark:text-gray-400" data-testid="expiring-empty">
          {{ t('admin.expiring.empty') }}
        </div>
        <div v-else class="overflow-x-auto">
          <table class="w-full text-sm" data-testid="expiring-table">
            <thead class="bg-gray-50 text-left text-xs text-gray-500 dark:bg-dark-700 dark:text-gray-400">
              <tr>
                <th class="px-4 py-3 font-medium">{{ t('admin.expiring.table.user') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.expiring.table.group') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.expiring.table.startsAt') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.expiring.table.expiresAt') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.expiring.table.remaining') }}</th>
                <th class="px-4 py-3 text-right font-medium">{{ t('admin.expiring.table.weeklyUsage') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr v-for="row in items" :key="row.id" class="text-gray-700 dark:text-gray-300">
                <td class="px-4 py-3">
                  <div class="font-medium text-gray-900 dark:text-white">{{ row.user_email }}</div>
                  <div v-if="row.username" class="text-xs text-gray-500 dark:text-gray-400">{{ row.username }}</div>
                </td>
                <td class="px-4 py-3">{{ row.group_name }}</td>
                <td class="px-4 py-3 whitespace-nowrap">{{ formatDateTime(row.starts_at) }}</td>
                <td class="px-4 py-3 whitespace-nowrap">{{ formatDateTime(row.expires_at) }}</td>
                <td class="px-4 py-3 whitespace-nowrap">
                  <span
                    data-testid="remaining"
                    :class="row.remaining_seconds < 86400 ? 'font-semibold text-red-600 dark:text-red-400' : ''"
                  >{{ formatRemaining(row.remaining_seconds) }}</span>
                </td>
                <td class="px-4 py-3 text-right">${{ row.weekly_usage_usd.toFixed(2) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <Pagination
          v-if="pagination.total > 0"
          :page="pagination.page"
          :total="pagination.total"
          :page-size="pagination.page_size"
          @update:page="handlePageChange"
          @update:pageSize="handlePageSizeChange"
        />
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { subscriptionsAPI, type ExpiringSubscription, type SubscriptionOpsOverview } from '@/api/admin/subscriptions'
import { currencySymbol } from '@/components/payment/currency'
import { extractApiErrorMessage } from '@/utils/apiError'
import AppLayout from '@/components/layout/AppLayout.vue'
import Pagination from '@/components/common/Pagination.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(false)
const overview = ref<SubscriptionOpsOverview | null>(null)
const items = ref<ExpiringSubscription[]>([])
const pagination = reactive({ page: 1, page_size: 20, total: 0 })

const revenueEntries = computed(() =>
  Object.entries(overview.value?.revenue?.total_amount ?? {}).sort(([a], [b]) => a.localeCompare(b))
)

// 收入卡片：显式符号 + 币种代码（Intl 的 narrowSymbol 会把 HKD 也显示成 $，无法区分币种）
function formatAmount(amount: number): string {
  return new Intl.NumberFormat('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(amount || 0)
}

function formatPercent(ratio: number): string {
  return `${Math.round((ratio || 0) * 1000) / 10}%`
}

function formatRemaining(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds))
  const days = Math.floor(s / 86400)
  const hours = Math.floor((s % 86400) / 3600)
  if (days > 0) return t('admin.expiring.remaining.daysHours', { days, hours })
  if (hours > 0) return t('admin.expiring.remaining.hours', { hours })
  return t('admin.expiring.remaining.minutes', { minutes: Math.floor(s / 60) })
}

function formatDateTime(value: string): string {
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return value
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

async function loadOverview() {
  overview.value = await subscriptionsAPI.getOpsOverview()
}

async function loadList() {
  const res = await subscriptionsAPI.listExpiring(pagination.page, pagination.page_size)
  items.value = res.items
  pagination.total = res.total
}

async function loadAll() {
  loading.value = true
  try {
    await Promise.all([loadOverview(), loadList()])
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.expiring.loadFailed')))
  } finally {
    loading.value = false
  }
}

async function reloadList() {
  loading.value = true
  try {
    await loadList()
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.expiring.loadFailed')))
  } finally {
    loading.value = false
  }
}

function handlePageChange(page: number) {
  pagination.page = page
  reloadList()
}

function handlePageSizeChange(size: number) {
  pagination.page_size = size
  pagination.page = 1
  reloadList()
}

onMounted(loadAll)
</script>
