<template>
  <AppLayout>
    <div v-if="loading" class="flex items-center justify-center py-12"><LoadingSpinner /></div>
    <div v-else class="space-y-6">
      <div class="card space-y-4 p-5">
        <label class="flex items-center gap-3">
          <input v-model="form.enabled" type="checkbox" data-testid="enabled" />
          <span class="text-sm font-medium text-gray-900 dark:text-white">{{ t('admin.distribution.settings.enabled') }}</span>
        </label>
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
          <div>
            <label class="input-label">{{ t('admin.distribution.settings.defaultLow') }}</label>
            <input v-model="form.default_low_usd" type="number" min="0" max="1000" step="0.01" class="input" data-testid="default-low" />
          </div>
          <div>
            <label class="input-label">{{ t('admin.distribution.settings.defaultHigh') }}</label>
            <input v-model="form.default_high_usd" type="number" min="0" max="1000" step="0.01" class="input" data-testid="default-high" />
          </div>
          <div>
            <label class="input-label">{{ t('admin.distribution.settings.eligibleDays') }}</label>
            <input v-model="form.eligible_days" type="number" min="0" max="365" step="1" class="input" data-testid="eligible-days" />
          </div>
        </div>
      </div>

      <div class="card overflow-hidden">
        <div class="px-5 pt-4 text-sm font-medium text-gray-900 dark:text-white">{{ t('admin.distribution.settings.planTiers') }}</div>
        <p class="px-5 pb-2 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.distribution.settings.planTiersHint') }}</p>
        <table class="w-full text-sm">
          <thead class="bg-gray-50 text-left text-xs text-gray-500 dark:bg-dark-700 dark:text-gray-400">
            <tr>
              <th class="px-5 py-2 font-medium">{{ t('admin.distribution.settings.plan') }}</th>
              <th class="px-5 py-2 font-medium">{{ t('admin.distribution.tier.low') }}</th>
              <th class="px-5 py-2 font-medium">{{ t('admin.distribution.tier.high') }}</th>
              <th class="px-5 py-2 font-medium">{{ t('admin.distribution.tier.none') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
            <tr v-for="p in plans" :key="p.id" class="text-gray-700 dark:text-gray-300" data-testid="plan-tier-row">
              <td class="px-5 py-2">
                {{ p.name }}
                <span v-if="!p.for_sale" class="ml-1 text-xs text-gray-400">({{ t('admin.distribution.settings.notForSale') }})</span>
              </td>
              <td v-for="tier in tierOptions" :key="tier" class="px-5 py-2">
                <input v-model="tiers[p.id]" type="radio" :name="`tier-${p.id}`" :value="tier" :data-testid="`tier-${p.id}-${tier}`" />
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div class="card grid grid-cols-1 gap-4 p-5 md:grid-cols-2">
        <div>
          <label class="input-label">{{ t('admin.distribution.settings.holidays') }}</label>
          <textarea v-model="holidaysText" rows="8" class="input font-mono" placeholder="YYYY-MM-DD" data-testid="holidays" />
          <p class="mt-1 text-xs text-gray-500">{{ t('admin.distribution.settings.datesHint') }}</p>
        </div>
        <div>
          <label class="input-label">{{ t('admin.distribution.settings.extraWorkdays') }}</label>
          <textarea v-model="extraWorkdaysText" rows="8" class="input font-mono" placeholder="YYYY-MM-DD" data-testid="extra-workdays" />
          <p class="mt-1 text-xs text-gray-500">{{ t('admin.distribution.settings.datesHint') }}</p>
        </div>
      </div>

      <div class="flex justify-end">
        <button class="btn btn-primary" data-testid="save-btn" :disabled="saving" @click="save">{{ t('common.save') }}</button>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { distributorsAdminAPI, type CommissionTier, type DistributionSettings } from '@/api/admin/distributors'
import { adminPaymentAPI } from '@/api/admin/payment'
import type { SubscriptionPlan } from '@/types/payment'
import { extractApiErrorMessage } from '@/utils/apiError'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'

type TierChoice = CommissionTier | 'none'
const tierOptions: TierChoice[] = ['low', 'high', 'none']

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(true)
const saving = ref(false)
const plans = ref<SubscriptionPlan[]>([])
const tiers = reactive<Record<number, TierChoice>>({})
const holidaysText = ref('')
const extraWorkdaysText = ref('')
const form = reactive({
  enabled: false,
  default_low_usd: 0 as number | string,
  default_high_usd: 0 as number | string,
  eligible_days: 0 as number | string,
})

const DATE_RE = /^\d{4}-\d{2}-\d{2}$/

function isValidDate(s: string): boolean {
  if (!DATE_RE.test(s)) return false
  const [y, m, d] = s.split('-').map(Number)
  const dt = new Date(Date.UTC(y, m - 1, d))
  return dt.getUTCFullYear() === y && dt.getUTCMonth() === m - 1 && dt.getUTCDate() === d
}

function parseDates(text: string): string[] {
  return text.split('\n').map((l) => l.trim()).filter(Boolean)
}

function apply(s: DistributionSettings) {
  form.enabled = s.enabled
  form.default_low_usd = s.default_low_usd
  form.default_high_usd = s.default_high_usd
  form.eligible_days = s.eligible_days
  holidaysText.value = (s.holidays ?? []).join('\n')
  extraWorkdaysText.value = (s.extra_workdays ?? []).join('\n')
  for (const p of plans.value) tiers[p.id] = s.plan_tiers?.[String(p.id)] ?? 'none'
}

async function load() {
  loading.value = true
  try {
    const [s, p] = await Promise.all([distributorsAdminAPI.getSettings(), adminPaymentAPI.getPlans()])
    plans.value = p.data || []
    apply(s)
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.distribution.loadFailed')))
  } finally {
    loading.value = false
  }
}

async function save() {
  const holidays = parseDates(holidaysText.value)
  const extra = parseDates(extraWorkdaysText.value)
  const bad = [...holidays, ...extra].filter((d) => !isValidDate(d))
  if (bad.length) {
    appStore.showError(t('admin.distribution.settings.invalidDates', { dates: bad.join(', ') }))
    return
  }
  const low = Number(form.default_low_usd)
  const high = Number(form.default_high_usd)
  const days = Number(form.eligible_days)
  if (!Number.isFinite(low) || low < 0 || low > 1000 || !Number.isFinite(high) || high < 0 || high > 1000) {
    appStore.showError(t('admin.distribution.settings.invalidAmount'))
    return
  }
  if (!Number.isInteger(days) || days < 0 || days > 365) {
    appStore.showError(t('admin.distribution.settings.invalidDays'))
    return
  }
  const planTiers: Record<string, CommissionTier> = {}
  for (const p of plans.value) {
    const v = tiers[p.id]
    if (v === 'low' || v === 'high') planTiers[String(p.id)] = v
  }
  saving.value = true
  try {
    const saved = await distributorsAdminAPI.saveSettings({
      enabled: form.enabled,
      default_low_usd: low,
      default_high_usd: high,
      eligible_days: days,
      plan_tiers: planTiers,
      holidays: Array.from(new Set(holidays)).sort(),
      extra_workdays: Array.from(new Set(extra)).sort(),
    })
    apply(saved)
    appStore.showSuccess(t('admin.distribution.saved'))
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.distribution.saveFailed')))
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>
