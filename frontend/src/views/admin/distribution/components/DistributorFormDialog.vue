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
      <div v-if="mode === 'edit'">
        <label class="input-label">{{ t('admin.distribution.distributors.status') }}</label>
        <select v-model="form.status" class="input">
          <option value="active">{{ t('admin.distribution.status.active') }}</option>
          <option value="suspended">{{ t('admin.distribution.status.suspended') }}</option>
        </select>
      </div>
      <div class="grid grid-cols-2 gap-3">
        <div>
          <label class="input-label">{{ t('admin.distribution.distributors.lowAmount') }}</label>
          <input v-model="form.low" type="number" step="0.01" min="0" class="input" data-testid="form-low" :placeholder="t('admin.distribution.distributors.amountPlaceholder')" />
        </div>
        <div>
          <label class="input-label">{{ t('admin.distribution.distributors.highAmount') }}</label>
          <input v-model="form.high" type="number" step="0.01" min="0" class="input" data-testid="form-high" :placeholder="t('admin.distribution.distributors.amountPlaceholder')" />
        </div>
      </div>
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
import { reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import UserPicker, { type PickedUser } from './UserPicker.vue'
import { distributorsAdminAPI, type DistributorKind, type DistributorStatus, type DistributorView } from '@/api/admin/distributors'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import { parseOptionalAmount } from '../utils'

const props = defineProps<{ show: boolean; mode: 'certify' | 'edit'; distributor?: DistributorView | null }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'saved'): void }>()

const { t } = useI18n()
const appStore = useAppStore()
const kinds: DistributorKind[] = ['blogger', 'teacher', 'other']
const submitting = ref(false)
const pickedUser = ref<PickedUser | null>(null)
const form = reactive({
  display_name: '',
  notes: '',
  kind: 'blogger' as DistributorKind,
  status: 'active' as DistributorStatus,
  low: '' as string | number | null,
  high: '' as string | number | null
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
    form.status = d?.status ?? 'active'
    form.low = d?.low_amount_usd ?? ''
    form.high = d?.high_amount_usd ?? ''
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
  submitting.value = true
  try {
    const body = {
      kind: form.kind,
      display_name: form.display_name.trim(),
      notes: form.notes,
      low_amount_usd: low,
      high_amount_usd: high
    }
    if (props.mode === 'certify') {
      await distributorsAdminAPI.certify({ user_id: pickedUser.value!.id, ...body })
    } else {
      await distributorsAdminAPI.update(props.distributor!.user_id, { ...body, status: form.status })
    }
    appStore.showSuccess(t('admin.distribution.saved'))
    emit('saved')
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('admin.distribution.saveFailed')))
  } finally {
    submitting.value = false
  }
}
</script>
