<template>
  <AuthLayout>
    <div class="space-y-5" data-testid="pending-review">
      <div class="text-center">
        <h2 class="text-2xl font-bold text-gray-900 dark:text-white">{{ t(rejected ? 'sales.pending.rejectedTitle' : 'sales.pending.title') }}</h2>
        <p class="mt-2 text-sm text-gray-500 dark:text-dark-400">{{ t(rejected ? 'sales.pending.rejectedSubtitle' : 'sales.pending.subtitle') }}</p>
        <p v-if="authStore.user?.email" class="mt-1 break-all text-xs text-gray-400">{{ authStore.user.email }}</p>
      </div>

      <div v-if="loading" class="flex justify-center py-6"><LoadingSpinner /></div>
      <div v-else-if="loadError && !review" class="rounded-xl bg-red-50 p-4 text-center text-sm text-red-700 dark:bg-red-900/20 dark:text-red-300" data-testid="pending-error">
        {{ t('sales.loadFailed') }}
        <button type="button" class="btn btn-secondary ml-2 px-2 py-1 text-xs" @click="poll">{{ t('sales.retry') }}</button>
      </div>
      <template v-else>
        <div v-if="review?.submitted_at" class="flex justify-between gap-3 text-sm">
          <span class="text-gray-500 dark:text-dark-400">{{ t('sales.pending.submittedAt') }}</span>
          <span class="text-right">{{ formatDateTime(review.submitted_at) }}</span>
        </div>

        <div v-if="rejected" class="rounded-xl border border-red-200 bg-red-50 p-4 text-sm text-red-700 dark:border-red-800/50 dark:bg-red-900/20 dark:text-red-300" data-testid="reject-reason">
          <div class="font-medium">{{ t('sales.reviews.rejectReason') }}</div>
          <div class="mt-1 whitespace-pre-wrap break-all">{{ review?.reject_reason || '-' }}</div>
        </div>

        <div v-if="contact" class="rounded-xl border border-gray-200 p-4 text-center dark:border-dark-600" data-testid="contact-card">
          <div class="text-sm text-gray-500 dark:text-dark-400">{{ t('sales.pending.contact') }}</div>
          <div class="mt-1 break-all font-medium">{{ contact.name }}</div>
          <img
            v-if="isSafeQrDataUrl(contact.wechat_qr)"
            :src="contact.wechat_qr"
            :alt="t('sales.qr.alt')"
            class="mx-auto mt-3 h-48 w-48 rounded-lg bg-white object-contain p-1"
            data-testid="contact-qr"
          />
          <div v-if="contact.wechat" class="mt-3 flex flex-wrap items-center justify-center gap-2 text-sm">
            <span class="break-all">{{ t('sales.wechat') }}: {{ contact.wechat }}</span>
            <button type="button" class="btn btn-secondary px-2 py-1 text-xs" data-testid="copy-wechat" @click="copyToClipboard(contact.wechat)">
              {{ t('sales.pending.copy') }}
            </button>
          </div>
          <p class="mt-3 text-xs text-gray-500 dark:text-dark-400">
            {{ t(contact.wechat || isSafeQrDataUrl(contact.wechat_qr) ? 'sales.pending.addedHint' : 'sales.pending.noContact') }}
          </p>
        </div>

        <form v-if="rejected" class="space-y-4" novalidate data-testid="resubmit-form" @submit.prevent="resubmit">
          <div>
            <label class="input-label" for="resubmit-wechat">{{ t('sales.register.wechat') }}</label>
            <input id="resubmit-wechat" v-model="form.wechat" type="text" maxlength="100" class="input" />
          </div>
          <div>
            <label class="input-label" for="resubmit-code">
              {{ t('auth.invitationCodeLabel') }}
              <span class="ml-1 text-xs font-normal text-gray-400">({{ t('common.optional') }})</span>
            </label>
            <input id="resubmit-code" v-model="form.inviteCode" type="text" class="input" />
          </div>
          <p v-if="formError" class="text-sm text-red-600 dark:text-red-400" data-testid="resubmit-error">{{ formError }}</p>
          <button type="submit" class="btn btn-primary w-full" :disabled="submitting">{{ t('sales.pending.resubmit') }}</button>
        </form>
      </template>

      <div class="grid grid-cols-2 gap-3">
        <a href="/home#pricing" class="btn btn-secondary justify-center" data-testid="view-plans">{{ t('sales.pending.viewPlans') }}</a>
        <a href="/guide.html" target="_blank" rel="noopener noreferrer" class="btn btn-secondary justify-center">{{ t('nav.usageGuide') }}</a>
      </div>
    </div>

    <template #footer>
      <button type="button" class="font-medium text-gray-500 hover:text-primary-600 dark:text-dark-400" data-testid="pending-logout" @click="logout">
        {{ t('nav.logout') }}
      </button>
    </template>
  </AuthLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import AuthLayout from '@/components/layout/AuthLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { useClipboard } from '@/composables/useClipboard'
import { salesAPI, type RegistrationReview } from '@/api/sales'
import { extractI18nErrorMessage } from '@/utils/apiError'
import { formatDateTime } from '@/utils/format'
import { isSafeQrDataUrl } from '@/utils/wechatQr'
import { APPROVED_DEFAULT_PATH, sanitizeReturnPath } from '@/utils/pendingReview'

const POLL_INTERVAL = 30_000

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const authStore = useAuthStore()
const appStore = useAppStore()
const { copyToClipboard } = useClipboard()

const review = ref<RegistrationReview | null>(null)
const loading = ref(true)
const loadError = ref(false)
const submitting = ref(false)
const formError = ref('')
const form = reactive({ wechat: '', inviteCode: '' })

const rejected = computed(() => review.value?.status === 'rejected')
const contact = computed(() => review.value?.contact)

let timer: ReturnType<typeof setInterval> | null = null
let polling = false
let left = false
// 重新提交后，丢弃之前发出的轮询结果
let version = 0

function stopPolling() {
  if (timer) clearInterval(timer)
  timer = null
}

function leaveIfApproved() {
  const user = authStore.user
  if (left || !user || user.status === 'pending_review') return
  left = true
  stopPolling()
  void router.replace(sanitizeReturnPath(route.query.redirect) || APPROVED_DEFAULT_PATH)
}

function applyReview(next: RegistrationReview) {
  // 只在刚变为被拒时预填，避免轮询覆盖用户正在输入的内容
  if (next.status === 'rejected' && review.value?.status !== 'rejected') {
    form.wechat = next.wechat || ''
    form.inviteCode = ''
    formError.value = ''
  }
  review.value = next
}

async function poll() {
  if (polling || left) return
  polling = true
  const current = version
  const [, result] = await Promise.allSettled([authStore.refreshUser(), salesAPI.getRegistrationReview()])
  polling = false
  loading.value = false
  if (left) return
  if (current === version) {
    if (result.status === 'fulfilled' && result.value) {
      applyReview(result.value)
      loadError.value = false
    } else {
      loadError.value = true
    }
  }
  leaveIfApproved()
}

async function resubmit() {
  if (submitting.value) return
  const wechat = form.wechat.trim()
  formError.value = wechat ? '' : t('sales.errors.WECHAT_REQUIRED')
  if (!wechat) return
  submitting.value = true
  try {
    const inviteCode = form.inviteCode.trim()
    const next = await salesAPI.resubmitRegistrationReview({ wechat, ...(inviteCode ? { invite_code: inviteCode } : {}) })
    version++
    applyReview(next)
    appStore.showSuccess(t('sales.pending.resubmitted'))
  } catch (err) {
    formError.value = extractI18nErrorMessage(err, t, 'sales.errors', t('sales.saveFailed'))
    const code = (err as { reason?: string })?.reason
    if (code === 'REVIEW_NOT_REJECTED') void poll()
  } finally {
    submitting.value = false
  }
}

async function logout() {
  left = true
  stopPolling()
  await authStore.logout()
  await router.push('/login')
}

watch(() => authStore.user?.status, leaveIfApproved)

onMounted(() => {
  timer = setInterval(() => void poll(), POLL_INTERVAL)
  void poll()
})

onUnmounted(() => {
  left = true
  stopPolling()
})
</script>
