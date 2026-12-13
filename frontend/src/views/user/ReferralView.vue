<template>
  <AppLayout>
    <div class="space-y-6">
      <div v-if="loading" class="flex justify-center py-12">
        <LoadingSpinner />
      </div>

      <template v-else-if="overview">
        <div v-if="!overview.eligible" class="card p-8 text-center text-gray-600 dark:text-gray-300" data-testid="ineligible">
          {{ t(`referral.ineligible.${ineligibleReason}`) }}
        </div>

        <template v-else>
          <div class="rounded-lg bg-primary-50 p-4 text-sm leading-relaxed text-primary-800 dark:bg-primary-900/20 dark:text-primary-200" data-testid="rules">
            {{ t('referral.rules', { eligibleDays: overview.eligible_days, face: overview.coupon_face_usd, validDays: overview.coupon_valid_days, max: overview.max_coupons_per_order }) }}
          </div>

          <div class="card space-y-4 p-5">
            <div>
              <div class="mb-2 text-sm font-medium text-gray-500 dark:text-gray-400">{{ t('referral.inviteCode') }}</div>
              <div class="flex items-center gap-2">
                <code class="rounded bg-gray-100 px-3 py-2 font-mono text-lg font-semibold tracking-widest dark:bg-dark-700" data-testid="invite-code">{{ overview.aff_code }}</code>
                <button type="button" class="btn btn-secondary" data-testid="copy-code" @click="copyCode">{{ t('referral.copy') }}</button>
              </div>
            </div>
            <div>
              <div class="mb-2 text-sm font-medium text-gray-500 dark:text-gray-400">{{ t('referral.inviteLink') }}</div>
              <div class="flex items-center gap-2">
                <code class="flex-1 truncate rounded bg-gray-100 px-3 py-2 text-sm dark:bg-dark-700" data-testid="invite-link">{{ inviteLink }}</code>
                <button type="button" class="btn btn-secondary" data-testid="copy-link" @click="copyLink">{{ t('referral.copy') }}</button>
              </div>
            </div>
          </div>

          <div class="grid grid-cols-2 gap-4 md:grid-cols-4">
            <div class="card p-5" data-testid="stat-invited">
              <div class="text-sm text-gray-500 dark:text-gray-400">{{ t('referral.stats.invited') }}</div>
              <div class="mt-1 text-2xl font-semibold">{{ overview.invited_count }}</div>
            </div>
            <div class="card p-5" data-testid="stat-pending">
              <div class="text-sm text-gray-500 dark:text-gray-400">{{ t('referral.stats.pending') }}</div>
              <div class="mt-1 text-2xl font-semibold">{{ overview.rewards_pending }}</div>
            </div>
            <div class="card p-5" data-testid="stat-issued">
              <div class="text-sm text-gray-500 dark:text-gray-400">{{ t('referral.stats.issued') }}</div>
              <div class="mt-1 text-2xl font-semibold">{{ overview.rewards_issued }}</div>
            </div>
            <div class="card p-5" data-testid="stat-available">
              <div class="text-sm text-gray-500 dark:text-gray-400">{{ t('referral.stats.available') }}</div>
              <div class="mt-1 text-2xl font-semibold text-primary-600 dark:text-primary-400">{{ overview.coupons_available }}</div>
            </div>
          </div>

          <div class="card overflow-hidden">
            <div class="border-b border-gray-100 px-5 py-3 font-medium dark:border-dark-700">{{ t('referral.invitees.title') }}</div>
            <div v-if="inviteesError" class="p-6 text-center text-sm text-red-600 dark:text-red-400">
              {{ t('referral.loadFailed') }}
              <button type="button" class="btn btn-secondary ml-2 px-2 py-1 text-xs" @click="loadInvitees">{{ t('referral.retry') }}</button>
            </div>
            <div v-else-if="invitees.length === 0" class="p-6 text-center text-sm text-gray-500">{{ t('referral.invitees.empty') }}</div>
            <div v-else class="overflow-x-auto">
              <table class="w-full text-sm">
                <thead class="text-left text-gray-500 dark:text-gray-400">
                  <tr>
                    <th class="px-4 py-2">{{ t('referral.invitees.columns.email') }}</th>
                    <th class="px-4 py-2">{{ t('referral.invitees.columns.registeredAt') }}</th>
                    <th class="px-4 py-2">{{ t('referral.invitees.columns.status') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="(inv, i) in invitees" :key="i" class="border-t border-gray-100 dark:border-dark-700" data-testid="invitee-row">
                    <td class="px-4 py-2">{{ inv.email }}</td>
                    <td class="px-4 py-2">{{ formatDate(inv.registered_at) }}</td>
                    <td class="px-4 py-2">
                      <span :class="['badge', inviteeBadge(inv.reward_status)]">{{ inviteeStatusText(inv) }}</span>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <Pagination
              v-if="inviteePage.total > inviteePage.page_size"
              :page="inviteePage.page"
              :total="inviteePage.total"
              :page-size="inviteePage.page_size"
              @update:page="(p: number) => { inviteePage.page = p; loadInvitees() }"
              @update:pageSize="(s: number) => { inviteePage.page_size = s; inviteePage.page = 1; loadInvitees() }"
            />
          </div>
        </template>

        <div v-if="overview.eligible || hasCoupons" class="card overflow-hidden">
          <div class="border-b border-gray-100 px-5 py-3 font-medium dark:border-dark-700">{{ t('referral.coupons.title') }}</div>
          <div v-if="couponsError" class="p-6 text-center text-sm text-red-600 dark:text-red-400">
            {{ t('referral.loadFailed') }}
            <button type="button" class="btn btn-secondary ml-2 px-2 py-1 text-xs" @click="loadCoupons">{{ t('referral.retry') }}</button>
          </div>
          <div v-else-if="coupons.length === 0" class="p-6 text-center text-sm text-gray-500">{{ t('referral.coupons.empty') }}</div>
          <div v-else class="overflow-x-auto">
            <table class="w-full text-sm">
              <thead class="text-left text-gray-500 dark:text-gray-400">
                <tr>
                  <th class="px-4 py-2">{{ t('referral.coupons.columns.face') }}</th>
                  <th class="px-4 py-2">{{ t('referral.coupons.columns.status') }}</th>
                  <th class="px-4 py-2">{{ t('referral.coupons.columns.createdAt') }}</th>
                  <th class="px-4 py-2">{{ t('referral.coupons.columns.expiresAt') }}</th>
                  <th class="px-4 py-2">{{ t('referral.coupons.columns.usedAt') }}</th>
                  <th class="px-4 py-2">{{ t('referral.coupons.columns.discount') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="c in coupons" :key="c.id" class="border-t border-gray-100 dark:border-dark-700" data-testid="coupon-row">
                  <td class="px-4 py-2 font-medium">{{ t('referral.coupons.faceValue', { face: c.face_usd }) }}</td>
                  <td class="px-4 py-2">
                    <span :class="['badge', couponBadge(c.status)]" :title="c.status === 'reserved' ? t('referral.coupons.reservedHint') : undefined">
                      {{ t(`referral.coupons.status.${c.status}`) }}
                    </span>
                  </td>
                  <td class="px-4 py-2">{{ formatDate(c.created_at) }}</td>
                  <td class="px-4 py-2">{{ formatDate(c.expires_at) }}</td>
                  <td class="px-4 py-2">{{ formatDate(c.used_at) }}</td>
                  <td class="px-4 py-2">{{ c.discount_amount != null && c.discount_currency ? formatPaymentAmount(c.discount_amount, c.discount_currency) : '-' }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <Pagination
            v-if="couponPage.total > couponPage.page_size"
            :page="couponPage.page"
            :total="couponPage.total"
            :page-size="couponPage.page_size"
            @update:page="(p: number) => { couponPage.page = p; loadCoupons() }"
            @update:pageSize="(s: number) => { couponPage.page_size = s; couponPage.page = 1; loadCoupons() }"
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
  referralAPI,
  type CouponStatus,
  type InviteeRewardStatus,
  type ReferralCoupon,
  type ReferralInvitee,
  type ReferralOverview,
} from '@/api/referral'
import { formatPaymentAmount } from '@/components/payment/currency'
import { formatDate } from '@/views/admin/distribution/utils'
import { extractApiErrorMessage } from '@/utils/apiError'
import AppLayout from '@/components/layout/AppLayout.vue'
import Pagination from '@/components/common/Pagination.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'

const { t } = useI18n()
const appStore = useAppStore()
const { copyToClipboard } = useClipboard()

const loading = ref(true)
const overview = ref<ReferralOverview | null>(null)
const invitees = ref<ReferralInvitee[]>([])
const inviteesError = ref(false)
const inviteePage = reactive({ page: 1, page_size: 20, total: 0 })
const coupons = ref<ReferralCoupon[]>([])
const couponsError = ref(false)
const couponPage = reactive({ page: 1, page_size: 20, total: 0 })

const ineligibleReason = computed(() => {
  const r = overview.value?.ineligible_reason
  if (r === 'distributor' || r === 'disabled' || r === 'not_subscribed') return r
  return overview.value?.enabled === false ? 'disabled' : 'not_subscribed'
})

const hasCoupons = computed(() => {
  const o = overview.value
  return !!o && (o.coupons_available > 0 || o.rewards_issued > 0)
})

const inviteLink = computed(() => {
  const o = overview.value
  if (!o?.aff_code) return ''
  const path = o.invite_link_path || `/register?aff=${encodeURIComponent(o.aff_code)}`
  const origin = typeof window === 'undefined' ? '' : window.location.origin
  return `${origin}${path}`
})

function inviteeStatusText(inv: ReferralInvitee): string {
  if (inv.reward_status === 'pending' && inv.eligible_at) {
    return t('referral.invitees.pendingUntil', { date: formatDate(inv.eligible_at) })
  }
  return t(`referral.invitees.status.${inv.reward_status}`)
}

function inviteeBadge(s: InviteeRewardStatus): string {
  return { none: 'badge-gray', pending: 'badge-warning', issued: 'badge-success', void: 'badge-danger' }[s] ?? 'badge-gray'
}

function couponBadge(s: CouponStatus): string {
  return { available: 'badge-success', reserved: 'badge-warning', used: 'badge-primary', expired: 'badge-gray', void: 'badge-danger' }[s] ?? 'badge-gray'
}

async function copyLink() {
  await copyToClipboard(inviteLink.value, t('referral.linkCopied'))
}

async function copyCode() {
  await copyToClipboard(overview.value?.aff_code || '', t('referral.codeCopied'))
}

async function loadInvitees() {
  try {
    const res = await referralAPI.listInvitees({ page: inviteePage.page, page_size: inviteePage.page_size })
    invitees.value = res.items || []
    inviteePage.total = res.total
    inviteesError.value = false
  } catch (err) {
    inviteesError.value = true
    appStore.showError(extractApiErrorMessage(err, t('referral.loadFailed')))
  }
}

async function loadCoupons() {
  try {
    const res = await referralAPI.listCoupons({ page: couponPage.page, page_size: couponPage.page_size })
    coupons.value = res.items || []
    couponPage.total = res.total
    couponsError.value = false
  } catch (err) {
    couponsError.value = true
    appStore.showError(extractApiErrorMessage(err, t('referral.loadFailed')))
  }
}

onMounted(async () => {
  try {
    overview.value = await referralAPI.getOverview()
    const tasks: Promise<void>[] = []
    if (overview.value.eligible) tasks.push(loadInvitees())
    if (overview.value.eligible || hasCoupons.value) tasks.push(loadCoupons())
    await Promise.all(tasks)
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('referral.loadFailed')))
  } finally {
    loading.value = false
  }
})
</script>
