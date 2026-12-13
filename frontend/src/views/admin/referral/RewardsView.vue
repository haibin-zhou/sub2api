<template>
  <AppLayout>
    <div class="space-y-6">
      <div class="flex flex-wrap items-center gap-3">
        <input
          v-model="filters.inviter_email"
          type="text"
          class="input w-64"
          :placeholder="t('admin.referral.rewards.emailPlaceholder')"
          data-testid="filter-email"
          @keyup.enter="reload(true)"
        />
        <select v-model="filters.status" class="input w-40" data-testid="filter-status" @change="reload(true)">
          <option value="">{{ t('admin.referral.allStatuses') }}</option>
          <option v-for="s in statuses" :key="s" :value="s">{{ t(`admin.referral.rewardStatus.${s}`) }}</option>
        </select>
        <button class="btn btn-primary" data-testid="search-btn" @click="reload(true)">{{ t('admin.referral.search') }}</button>
        <button class="btn btn-secondary" :disabled="loading" :title="t('common.refresh')" @click="reload()">
          <Icon name="refresh" size="md" :class="loading ? 'animate-spin' : ''" />
        </button>
      </div>

      <div class="card overflow-hidden">
        <div v-if="loading && !items.length" class="flex items-center justify-center py-12"><LoadingSpinner /></div>
        <div v-else-if="!items.length" class="py-12 text-center text-sm text-gray-500 dark:text-gray-400">
          {{ t('admin.referral.rewards.empty') }}
        </div>
        <div v-else class="overflow-x-auto">
          <table class="w-full text-sm">
            <thead class="bg-gray-50 text-left text-xs text-gray-500 dark:bg-dark-700 dark:text-gray-400">
              <tr>
                <th class="px-4 py-3 font-medium">{{ t('admin.referral.rewards.columns.id') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.referral.rewards.columns.inviter') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.referral.rewards.columns.invitee') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.referral.rewards.columns.order') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.referral.rewards.columns.completedAt') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.referral.rewards.columns.eligibleAt') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.referral.rewards.columns.status') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.referral.rewards.columns.coupon') }}</th>
                <th class="px-4 py-3 font-medium">{{ t('admin.referral.rewards.columns.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr v-for="r in items" :key="r.id" class="text-gray-700 dark:text-gray-300" data-testid="reward-row">
                <td class="px-4 py-3 font-mono">#{{ r.id }}</td>
                <td class="px-4 py-3">{{ r.inviter_email }}</td>
                <td class="px-4 py-3">{{ r.invitee_email }}</td>
                <td class="px-4 py-3 font-mono">#{{ r.order_id }}</td>
                <td class="whitespace-nowrap px-4 py-3">{{ formatDateTime(r.order_completed_at) }}</td>
                <td class="whitespace-nowrap px-4 py-3">{{ formatDateTime(r.eligible_at) }}</td>
                <td class="px-4 py-3">
                  {{ t(`admin.referral.rewardStatus.${r.status}`) }}
                  <span v-if="r.status === 'void' && r.void_reason" class="text-xs text-gray-500">({{ r.void_reason }})</span>
                </td>
                <td class="px-4 py-3 font-mono">{{ r.coupon_id ? `#${r.coupon_id}` : '-' }}</td>
                <td class="px-4 py-3">
                  <button v-if="r.status === 'pending'" class="btn btn-secondary px-2 py-1 text-xs" data-testid="void-btn" @click="openVoid(r)">
                    {{ t('admin.referral.rewards.void') }}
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

    <BaseDialog :show="voidShow" :title="t('admin.referral.rewards.voidTitle')" @close="voidShow = false">
      <div class="space-y-2">
        <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('admin.referral.rewards.voidHint') }}</p>
        <label class="input-label">{{ t('admin.referral.rewards.voidReason') }}</label>
        <textarea v-model="voidReason" rows="3" class="input" data-testid="void-reason" />
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button class="btn btn-secondary" @click="voidShow = false">{{ t('common.cancel') }}</button>
          <button class="btn btn-danger" data-testid="void-submit" :disabled="voiding" @click="submitVoid">{{ t('common.confirm') }}</button>
        </div>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { referralAdminAPI, type ReferralRewardStatus, type ReferralRewardView } from '@/api/admin/referral'
import { extractApiErrorCode, extractApiErrorMessage } from '@/utils/apiError'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Pagination from '@/components/common/Pagination.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTime } from '@/views/admin/distribution/utils'
import { referralErrorText } from './utils'

const { t } = useI18n()
const appStore = useAppStore()

const statuses: ReferralRewardStatus[] = ['pending', 'issued', 'void']
const loading = ref(false)
const items = ref<ReferralRewardView[]>([])
const pagination = reactive({ page: 1, page_size: 20, total: 0 })
const filters = reactive({ inviter_email: '', status: '' as ReferralRewardStatus | '' })

async function reload(resetPage = false) {
  if (resetPage) pagination.page = 1
  loading.value = true
  try {
    const res = await referralAdminAPI.listRewards({
      inviter_email: filters.inviter_email.trim() || undefined,
      status: filters.status || undefined,
      page: pagination.page,
      page_size: pagination.page_size,
    })
    items.value = res.items || []
    pagination.total = res.total
  } catch (err) {
    appStore.showError(referralErrorText(t, extractApiErrorCode(err), extractApiErrorMessage(err, ''), t('admin.referral.loadFailed')))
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

const voidShow = ref(false)
const voidReason = ref('')
const voiding = ref(false)
const voidTarget = ref<ReferralRewardView | null>(null)

function openVoid(r: ReferralRewardView) {
  voidTarget.value = r
  voidReason.value = ''
  voidShow.value = true
}

async function submitVoid() {
  const reason = voidReason.value.trim()
  if (!reason) {
    appStore.showError(t('admin.referral.rewards.voidReasonRequired'))
    return
  }
  if (!voidTarget.value) return
  voiding.value = true
  try {
    await referralAdminAPI.voidReward(voidTarget.value.id, reason)
    appStore.showSuccess(t('admin.referral.rewards.voided'))
    voidShow.value = false
    await reload()
  } catch (err) {
    appStore.showError(referralErrorText(t, extractApiErrorCode(err), extractApiErrorMessage(err, ''), t('admin.referral.saveFailed')))
  } finally {
    voiding.value = false
  }
}

onMounted(() => reload())
</script>
