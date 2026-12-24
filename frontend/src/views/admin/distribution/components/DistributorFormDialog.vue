<template>
  <BaseDialog :show="show" :title="mode === 'certify' ? t('admin.distribution.distributors.certifyTitle') : t('admin.distribution.distributors.editTitle')" @close="emit('close')">
    <div class="space-y-4">
      <div v-if="mode === 'certify'">
        <label class="input-label">{{ t('admin.distribution.distributors.userEmail') }}</label>
        <UserPicker :placeholder="t('admin.distribution.distributors.userSearchPlaceholder')" @select="onPick" />
      </div>
      <div v-else class="text-sm text-gray-700 dark:text-gray-300">{{ distributor?.email }}</div>

      <div>
        <label class="input-label">{{ t('admin.distribution.distributors.displayName') }}</label>
        <input v-model="form.display_name" type="text" class="input" data-testid="form-display-name" />
      </div>
      <div>
        <label class="input-label">{{ t('admin.distribution.distributors.kind') }}</label>
        <select v-model="form.kind" class="input" data-testid="form-kind">
          <option v-for="k in kinds" :key="k" :value="k">{{ t(`admin.distribution.kind.${k}`) }}</option>
        </select>
      </div>
      <p v-if="isLevel2" class="text-xs text-gray-500 dark:text-gray-400" data-testid="level2-hint">
        {{ t('admin.distribution.distributors.level2AmountHint', { name: distributor?.parent_display_name || distributor?.parent_email }) }}
      </p>
      <div class="grid grid-cols-2 gap-3">
        <div>
          <label class="input-label">{{ t('admin.distribution.distributors.lowAmount') }}</label>
          <input v-model="form.low" type="number" step="0.01" min="0" class="input" data-testid="form-low" :placeholder="amountPlaceholder" />
        </div>
        <div>
          <label class="input-label">{{ t('admin.distribution.distributors.highAmount') }}</label>
          <input v-model="form.high" type="number" step="0.01" min="0" class="input" data-testid="form-high" :placeholder="amountPlaceholder" />
        </div>
      </div>
      <RenewalRuleField
        v-model="form.renewal"
        :label="t('distribution.renewal.label')"
        :allow-default="!isLevel2"
      />
      <p v-if="isLevel2" class="text-xs text-gray-500 dark:text-gray-400" data-testid="level2-renewal-hint">
        {{ t('admin.distribution.distributors.level2RenewalHint') }}
      </p>
      <div>
        <label class="input-label">{{ t('admin.distribution.distributors.notes') }}</label>
        <textarea v-model="form.notes" rows="2" class="input" />
      </div>
    </div>
    <template #footer>
      <div class="flex justify-end gap-2">
        <button class="btn btn-secondary" @click="emit('close')">{{ t('common.cancel') }}</button>
        <button class="btn btn-primary" data-testid="form-submit" :disabled="submitting" @click="submit">{{ t('common.save') }}</button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import UserPicker, { type PickedUser } from './UserPicker.vue'
import { distributorsAdminAPI, type DistributorKind, type DistributorView } from '@/api/admin/distributors'
import { useAppStore } from '@/stores/app'
import { extractApiErrorCode, extractApiErrorMessage } from '@/utils/apiError'
import { distributorErrorText, parseOptionalAmount } from '../utils'
import RenewalRuleField from '@/components/distribution/RenewalRuleField.vue'
import { parseRenewal, toRenewalForm } from '@/components/distribution/renewal'

const props = defineProps<{ show: boolean; mode: 'certify' | 'edit'; distributor?: DistributorView | null }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'saved'): void }>()

const { t } = useI18n()
const appStore = useAppStore()
const kinds: DistributorKind[] = ['blogger', 'teacher', 'other']
const submitting = ref(false)
const pickedUser = ref<PickedUser | null>(null)
const isLevel2 = computed(() => props.mode === 'edit' && props.distributor?.level === 2)
const amountPlaceholder = computed(() =>
  isLevel2.value ? '' : t('admin.distribution.distributors.amountPlaceholder')
)
const form = reactive({
  display_name: '',
  notes: '',
  kind: 'blogger' as DistributorKind,
  low: '' as string | number | null,
  high: '' as string | number | null,
  renewal: toRenewalForm(null)
})

watch(
  () => [props.show, props.distributor] as const,
  ([show]) => {
    if (!show) return
    pickedUser.value = null
    const d = props.mode === 'edit' ? props.distributor : null
    form.display_name = d?.display_name ?? ''
    form.notes = d?.notes ?? ''
    form.kind = d?.kind ?? 'blogger'
    form.low = d?.low_amount_usd ?? ''
    form.high = d?.high_amount_usd ?? ''
    // 一级未单独设置 = 跟随默认；二级未设置 = 不返。
    form.renewal = toRenewalForm(d?.renewal, d?.level === 2 ? 'none' : 'default')
  },
  { immediate: true }
)

function onPick(u: PickedUser) {
  pickedUser.value = u
}

async function submit() {
  if (props.mode === 'certify' && !pickedUser.value) {
    appStore.showError(t('admin.distribution.distributors.pickUserFirst'))
    return
  }
  const low = parseOptionalAmount(form.low)
  const high = parseOptionalAmount(form.high)
  if (low === undefined || high === undefined) {
    appStore.showError(t('admin.distribution.distributors.amountInvalid'))
    return
  }
  if (isLevel2.value && (low === null || high === null)) {
    appStore.showError(t('admin.distribution.distributors.level2AmountRequired'))
    return
  }
  const renewal = parseRenewal(form.renewal)
  if (renewal.error) {
    appStore.showError(t('distribution.renewal.invalid'))
    return
  }
  submitting.value = true
  try {
    const body = {
      kind: form.kind,
      display_name: form.display_name.trim(),
      notes: form.notes,
      low_amount_usd: low,
      high_amount_usd: high,
      // 全量更新：null = 跟随默认（二级 = 不返）。
      renewal: isLevel2.value && renewal.rule?.mode === 'none' ? null : renewal.rule
    }
    if (props.mode === 'certify') {
      await distributorsAdminAPI.certify({ user_id: pickedUser.value!.id, ...body })
    } else {
      await distributorsAdminAPI.update(props.distributor!.user_id, body)
    }
    appStore.showSuccess(t('admin.distribution.saved'))
    emit('saved')
  } catch (err) {
    appStore.showError(
      distributorErrorText(t, extractApiErrorCode(err), extractApiErrorMessage(err, ''), t('admin.distribution.saveFailed'))
    )
  } finally {
    submitting.value = false
  }
}
</script>
