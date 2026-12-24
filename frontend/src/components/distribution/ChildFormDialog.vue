<template>
  <BaseDialog :show="show" :title="child ? t('distribution.children.editTitle') : t('distribution.children.add')" @close="emit('close')">
    <form id="child-distributor-form" class="space-y-4" novalidate @submit.prevent="submit">
      <p v-if="!child" class="rounded-lg bg-primary-50 p-3 text-sm text-primary-800 dark:bg-primary-900/20 dark:text-primary-200">
        {{ t('distribution.children.formHint') }}
      </p>
      <p v-else class="text-sm text-gray-600 dark:text-gray-300">{{ t('distribution.children.deductHint') }}</p>

      <div>
        <label class="input-label">{{ t('distribution.children.email') }}</label>
        <div v-if="child" class="break-all text-sm text-gray-700 dark:text-gray-300">{{ child.email }}</div>
        <input v-else v-model="form.email" type="email" class="input" data-testid="child-email" />
        <p v-if="errors.email" class="mt-1 text-xs text-red-600 dark:text-red-400" data-testid="child-email-error">{{ errors.email }}</p>
      </div>
      <div>
        <label class="input-label">{{ t('distribution.children.displayName') }}</label>
        <input v-model="form.display_name" type="text" maxlength="100" class="input" data-testid="child-name" />
      </div>
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div v-for="tier in tiers" :key="tier">
          <label class="input-label">{{ t(`distribution.children.amount.${tier}`, { max: money(own[tier]) }) }}</label>
          <input v-model="form[tier]" type="number" step="0.01" min="0" :max="own[tier]" inputmode="decimal" class="input" :data-testid="`child-${tier}`" />
          <p v-if="errors[tier]" class="mt-1 text-xs text-red-600 dark:text-red-400" :data-testid="`child-${tier}-error`">{{ errors[tier] }}</p>
        </div>
      </div>
      <div class="space-y-1 text-sm text-gray-700 dark:text-gray-300">
        <div v-for="tier in tiers" :key="tier" :data-testid="`split-${tier}`">
          {{ t(`distribution.center.tierName.${tier}`) }}：{{ splitText(tier) }}
        </div>
      </div>
      <RenewalRuleField
        v-model="form.renewal"
        :label="t('distribution.renewal.label')"
        :cap="ownRenewal"
        :disabled-reason="renewalDisabled ? t('distribution.renewal.notGranted') : ''"
        :error="errors.renewal"
      />
    </form>
    <template #footer>
      <div class="flex justify-end gap-2">
        <button type="button" class="btn btn-secondary" @click="emit('close')">{{ t('common.cancel') }}</button>
        <button type="submit" form="child-distributor-form" class="btn btn-primary" data-testid="child-submit" :disabled="submitting">
          {{ t('common.save') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { distributorAPI, type ChildDistributor, type RenewalRule, type UpdateChildRequest } from '@/api/distributor'
import { useAppStore } from '@/stores/app'
import { extractI18nErrorMessage } from '@/utils/apiError'
import { formatPaymentAmount } from '@/components/payment/currency'
import BaseDialog from '@/components/common/BaseDialog.vue'
import RenewalRuleField from './RenewalRuleField.vue'
import { formatRenewal, parseRenewal, sameRenewal, toRenewalForm } from './renewal'

type Tier = 'low' | 'high'

const props = defineProps<{
  show: boolean
  child: ChildDistributor | null
  ownLow: number
  ownHigh: number
  ownRenewal?: RenewalRule
}>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'saved'): void }>()

const { t } = useI18n()
const appStore = useAppStore()

const tiers: Tier[] = ['low', 'high']
const submitting = ref(false)
const form = reactive({ email: '', display_name: '', low: '' as string | number, high: '' as string | number, renewal: toRenewalForm(null) })
const errors = reactive({ email: '', low: '', high: '', renewal: '' })
const renewalDisabled = computed(() => !props.ownRenewal || props.ownRenewal.mode === 'none')
const own = computed<Record<Tier, number>>(() => ({ low: props.ownLow, high: props.ownHigh }))

const money = (v: number) => formatPaymentAmount(v, 'USD')

watch(
  () => props.show,
  (show) => {
    if (!show) return
    const c = props.child
    form.email = c?.email ?? ''
    form.display_name = c?.display_name ?? ''
    form.low = c?.effective_low_usd ?? ''
    form.high = c?.effective_high_usd ?? ''
    form.renewal = toRenewalForm(c?.renewal)
    Object.assign(errors, { email: '', low: '', high: '', renewal: '' })
  },
  { immediate: true }
)

/** 合法金额返回数值；否则返回错误文案的 key。 */
function parseAmount(tier: Tier): number | 'required' | 'invalid' {
  const raw = String(form[tier] ?? '').trim()
  if (!raw) return 'required'
  if (!/^\d+(\.\d{1,2})?$/.test(raw) || Number(raw) > own.value[tier]) return 'invalid'
  return Number(raw)
}

function splitText(tier: Tier): string {
  const value = parseAmount(tier)
  if (typeof value !== 'number') return '-'
  const mine = (Math.round(own.value[tier] * 100) - Math.round(value * 100)) / 100
  return t('distribution.children.split', { mine: money(mine), theirs: money(value) })
}

function validate(): boolean {
  errors.email = props.child || /^\S+@\S+$/.test(form.email.trim()) ? '' : t('distribution.children.emailRequired')
  for (const tier of tiers) {
    const value = parseAmount(tier)
    if (value === 'required') errors[tier] = t('distribution.children.amountRequired')
    else if (value === 'invalid') errors[tier] = t('distribution.children.amountInvalid', { max: money(own.value[tier]) })
    else errors[tier] = ''
  }
  errors.renewal = renewalError()
  return !errors.email && !errors.low && !errors.high && !errors.renewal
}

/** 需要提交的续订规则；未改动（或未开通）时返回 undefined。 */
function changedRenewal(): RenewalRule | undefined {
  if (renewalDisabled.value) return undefined
  const { rule } = parseRenewal(form.renewal)
  return rule && !sameRenewal(rule, props.child?.renewal) ? rule : undefined
}

// 只校验改动过的续订设置：一级标准下调后仍可改名、改金额。
function renewalError(): string {
  if (renewalDisabled.value) return ''
  const parsed = parseRenewal(form.renewal)
  if (parsed.rule && sameRenewal(parsed.rule, props.child?.renewal)) return ''
  const checked = parseRenewal(form.renewal, props.ownRenewal)
  if (checked.error === 'exceeded') return t('distribution.renewal.exceeded', { rule: formatRenewal(t, props.ownRenewal) })
  return checked.error ? t('distribution.renewal.invalid') : ''
}

async function submit() {
  if (submitting.value || !validate()) return
  submitting.value = true
  try {
    const low = Number(form.low)
    const high = Number(form.high)
    const display_name = form.display_name.trim()
    const renewal = changedRenewal()
    if (props.child) {
      // 只提交改过的金额，避免把封顶后的数值写回配置。
      const req: UpdateChildRequest = { display_name }
      if (low !== props.child.effective_low_usd) req.low_amount_usd = low
      if (high !== props.child.effective_high_usd) req.high_amount_usd = high
      if (renewal) req.renewal = renewal
      await distributorAPI.updateChild(props.child.user_id, req)
    } else {
      await distributorAPI.createChild({ email: form.email.trim(), display_name, low_amount_usd: low, high_amount_usd: high, ...(renewal && { renewal }) })
    }
    appStore.showSuccess(t('distribution.children.saved'))
    emit('saved')
  } catch (err) {
    appStore.showError(extractI18nErrorMessage(err, t, 'distribution.errors', t('distribution.children.saveFailed')))
  } finally {
    submitting.value = false
  }
}
</script>
