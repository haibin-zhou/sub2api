<template>
  <div class="space-y-2" data-testid="renewal-field">
    <div>
      <label class="input-label">{{ label }}</label>
      <select
        :value="modelValue.mode"
        class="input disabled:cursor-not-allowed disabled:opacity-50"
        :disabled="!!disabledReason"
        data-testid="renewal-mode"
        @change="set('mode', $event)"
      >
        <option v-for="m in modes" :key="m" :value="m">{{ t(`distribution.renewal.mode.${m}`) }}</option>
      </select>
    </div>

    <p v-if="disabledReason" class="text-xs text-amber-700 dark:text-amber-300" data-testid="renewal-disabled">
      {{ disabledReason }}
    </p>

    <div v-if="modelValue.mode === 'fixed'" class="grid grid-cols-1 gap-3 sm:grid-cols-2">
      <div v-for="tier in tiers" :key="tier">
        <label class="input-label">{{ amountLabel(tier) }}</label>
        <input
          :value="modelValue[tier]"
          type="number"
          step="0.01"
          min="0"
          :max="maxFor(tier)"
          inputmode="decimal"
          class="input disabled:cursor-not-allowed disabled:opacity-50"
          :disabled="!!disabledReason"
          :data-testid="`renewal-${tier}`"
          @input="set(tier, $event)"
        />
      </div>
    </div>
    <div v-else-if="modelValue.mode === 'percent'">
      <label class="input-label">{{ percentLabel }}</label>
      <input
        :value="modelValue.percent"
        type="number"
        step="0.01"
        min="0"
        :max="sameCap?.percent ?? RENEWAL_MAX_PERCENT"
        inputmode="decimal"
        class="input disabled:cursor-not-allowed disabled:opacity-50"
        :disabled="!!disabledReason"
        data-testid="renewal-percent"
        @input="set('percent', $event)"
      />
    </div>

    <p v-if="hint" class="text-xs text-gray-500 dark:text-gray-400" data-testid="renewal-hint">{{ hint }}</p>
    <p v-if="mismatch" class="text-xs text-amber-700 dark:text-amber-300" data-testid="renewal-mismatch">
      {{ t('distribution.renewal.mismatch') }}
    </p>
    <p v-if="error" class="text-xs text-red-600 dark:text-red-400" data-testid="renewal-error">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { RenewalRule } from '@/api/distributor'
import { formatPaymentAmount } from '@/components/payment/currency'
import { RENEWAL_MAX_PERCENT, RENEWAL_MAX_USD, type RenewalForm } from './renewal'

type Tier = 'low' | 'high'

const props = defineProps<{
  modelValue: RenewalForm
  label: string
  /** 是否提供「跟随默认」选项 */
  allowDefault?: boolean
  /** 上级规则：方式相同时显示上限，不同时提示按所得封顶 */
  cap?: RenewalRule | null
  /** 非空时整组禁用并显示原因 */
  disabledReason?: string
  /** 比例说明中展示的汇率 */
  hkdPerUsd?: number
  error?: string
}>()
const emit = defineEmits<{ (e: 'update:modelValue', value: RenewalForm): void }>()

const { t } = useI18n()
const tiers: Tier[] = ['low', 'high']

const modes = computed<RenewalForm['mode'][]>(() => [
  ...(props.allowDefault ? (['default'] as const) : []),
  'none',
  'fixed',
  'percent'
])
const sameCap = computed(() => (props.cap?.mode === props.modelValue.mode ? props.cap : null))
const mismatch = computed(() => {
  const mode = props.modelValue.mode
  const capMode = props.cap?.mode
  if (props.disabledReason || !capMode || capMode === 'none') return false
  return (mode === 'fixed' || mode === 'percent') && mode !== capMode
})

const capAmount = (tier: Tier) => (tier === 'low' ? sameCap.value?.low_usd : sameCap.value?.high_usd)
const maxFor = (tier: Tier) => capAmount(tier) ?? RENEWAL_MAX_USD

function amountLabel(tier: Tier): string {
  const max = capAmount(tier)
  if (max == null) return t(`distribution.renewal.amount.${tier}`)
  return t(`distribution.renewal.amountMax.${tier}`, { max: formatPaymentAmount(max, 'USD') })
}

const percentLabel = computed(() => {
  const max = sameCap.value?.percent
  return max == null ? t('distribution.renewal.percent') : t('distribution.renewal.percentMax', { max })
})

const hint = computed(() => {
  const mode = props.modelValue.mode
  if (mode === 'fixed') return t('distribution.renewal.fixedHint')
  if (mode !== 'percent') return ''
  return props.hkdPerUsd
    ? t('distribution.renewal.percentHintRate', { rate: props.hkdPerUsd })
    : t('distribution.renewal.percentHint')
})

function set(key: keyof RenewalForm, event: Event) {
  const value = (event.target as HTMLInputElement | HTMLSelectElement).value
  emit('update:modelValue', { ...props.modelValue, [key]: value })
}
</script>
