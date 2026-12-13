<template>
  <AppLayout>
    <div v-if="loading" class="flex items-center justify-center py-12"><LoadingSpinner /></div>
    <div v-else class="max-w-3xl space-y-6">
      <div v-if="settingsError" class="card p-5 text-sm text-red-600 dark:text-red-400" data-testid="settings-error">
        {{ t('admin.referral.settings.loadSettingsFailed') }}: {{ settingsError }}
      </div>
      <div class="card space-y-5 p-5">
        <div>
          <label class="flex items-center gap-3">
            <input v-model="form.enabled" type="checkbox" data-testid="enabled" />
            <span class="text-sm font-medium text-gray-900 dark:text-white">{{ t('admin.referral.settings.enabled') }}</span>
          </label>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.referral.settings.enabledHint') }}</p>
          <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.referral.settings.enabledSince') }}：
            <span class="font-medium text-gray-700 dark:text-gray-300" data-testid="enabled-since">{{ enabledSince ? formatDateTime(enabledSince) : t('admin.referral.settings.notRecorded') }}</span>
          </p>
        </div>
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div>
            <label class="input-label">{{ t('admin.referral.settings.faceUsd') }}</label>
            <input v-model="form.coupon_face_usd" type="number" min="0.01" max="100" step="0.01" class="input" data-testid="face" />
          </div>
          <div>
            <label class="input-label">{{ t('admin.referral.settings.validDays') }}</label>
            <input v-model="form.coupon_valid_days" type="number" min="1" max="365" step="1" class="input" data-testid="valid-days" />
          </div>
          <div>
            <label class="input-label">{{ t('admin.referral.settings.eligibleDays') }}</label>
            <input v-model="form.eligible_days" type="number" min="1" max="365" step="1" class="input" data-testid="eligible-days" />
          </div>
          <div>
            <label class="input-label">{{ t('admin.referral.settings.maxPerOrder') }}</label>
            <input v-model="form.max_coupons_per_order" type="number" min="1" max="10" step="1" class="input" data-testid="max-per-order" />
          </div>
          <div>
            <label class="input-label">{{ t('admin.referral.settings.hkdPerUsd') }}</label>
            <input v-model="form.hkd_per_usd" type="number" min="0.0001" max="100" step="0.0001" class="input" data-testid="hkd-rate" />
          </div>
        </div>
      </div>
      <div class="flex justify-end">
        <button class="btn btn-primary" data-testid="save-btn" :disabled="saving || !settingsLoaded" @click="save">{{ t('common.save') }}</button>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { referralAdminAPI, type ReferralSettings, type ReferralSettingsUpdate } from '@/api/admin/referral'
import { extractApiErrorCode, extractApiErrorMessage } from '@/utils/apiError'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { formatDateTime } from '@/views/admin/distribution/utils'
import { referralErrorText } from './utils'

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(true)
const saving = ref(false)
const settingsLoaded = ref(false)
const settingsError = ref('')
const enabledSince = ref<string | null>(null)
const original = ref<ReferralSettings | null>(null)
const form = reactive({
  enabled: false,
  coupon_face_usd: '' as number | string,
  coupon_valid_days: '' as number | string,
  eligible_days: '' as number | string,
  max_coupons_per_order: '' as number | string,
  hkd_per_usd: '' as number | string,
})

function apply(s: ReferralSettings) {
  original.value = { ...s }
  enabledSince.value = s.enabled_since ?? null
  form.enabled = s.enabled
  form.coupon_face_usd = s.coupon_face_usd
  form.coupon_valid_days = s.coupon_valid_days
  form.eligible_days = s.eligible_days
  form.max_coupons_per_order = s.max_coupons_per_order
  form.hkd_per_usd = s.hkd_per_usd
}

/** 数值输入：空串/非数字 → NaN（视为校验失败，而不是 0）。 */
function toNumber(raw: number | string): number {
  if (typeof raw === 'number') return raw
  if (String(raw).trim() === '') return NaN
  return Number(raw)
}

const inRange = (v: number, min: number, max: number, exclusiveMin = false) =>
  Number.isFinite(v) && (exclusiveMin ? v > min : v >= min) && v <= max
const intInRange = (v: number, min: number, max: number) => Number.isInteger(v) && v >= min && v <= max

async function load() {
  loading.value = true
  settingsError.value = ''
  try {
    apply(await referralAdminAPI.getSettings())
    settingsLoaded.value = true
  } catch (err) {
    settingsLoaded.value = false
    settingsError.value = extractApiErrorMessage(err, t('admin.referral.loadFailed'))
    appStore.showError(settingsError.value)
  } finally {
    loading.value = false
  }
}

async function save() {
  if (!settingsLoaded.value || !original.value) return
  const face = toNumber(form.coupon_face_usd)
  const validDays = toNumber(form.coupon_valid_days)
  const eligibleDays = toNumber(form.eligible_days)
  const max = toNumber(form.max_coupons_per_order)
  const rate = toNumber(form.hkd_per_usd)
  // 与后端范围一致：面额 (0,100]、天数 1–365、每单 1–10、汇率 (0,100]
  if (!inRange(face, 0, 100, true)) return appStore.showError(t('admin.referral.settings.invalid.face'))
  if (!intInRange(validDays, 1, 365)) return appStore.showError(t('admin.referral.settings.invalid.validDays'))
  if (!intInRange(eligibleDays, 1, 365)) return appStore.showError(t('admin.referral.settings.invalid.eligibleDays'))
  if (!intInRange(max, 1, 10)) return appStore.showError(t('admin.referral.settings.invalid.max'))
  if (!inRange(rate, 0, 100, true)) return appStore.showError(t('admin.referral.settings.invalid.rate'))

  // 部分更新：只发送与已加载值不同的字段。
  const o = original.value
  const body: ReferralSettingsUpdate = {}
  if (face !== o.coupon_face_usd) body.coupon_face_usd = face
  if (validDays !== o.coupon_valid_days) body.coupon_valid_days = validDays
  if (eligibleDays !== o.eligible_days) body.eligible_days = eligibleDays
  if (max !== o.max_coupons_per_order) body.max_coupons_per_order = max
  if (rate !== o.hkd_per_usd) body.hkd_per_usd = rate
  if (form.enabled !== o.enabled) body.enabled = form.enabled
  if (Object.keys(body).length === 0) {
    appStore.showSuccess(t('admin.referral.settings.noChanges'))
    return
  }
  saving.value = true
  try {
    apply(await referralAdminAPI.saveSettings(body))
    appStore.showSuccess(t('admin.referral.saved'))
  } catch (err) {
    appStore.showError(referralErrorText(t, extractApiErrorCode(err), extractApiErrorMessage(err, ''), t('admin.referral.saveFailed')))
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>
