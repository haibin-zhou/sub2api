<template>
  <BaseDialog :show="show" :title="t('sales.owner.title')" width="narrow" @close="emit('close')">
    <form id="change-owner-form" class="space-y-4" data-testid="change-owner-dialog" @submit.prevent="submit">
      <p class="break-all text-sm text-gray-700 dark:text-gray-300">{{ target }}</p>
      <div>
        <label class="input-label">{{ t('sales.owner.newOwner') }}</label>
        <Select v-model="selected" :options="options" searchable :placeholder="t('sales.owner.select')" data-testid="owner-select" />
      </div>
      <div>
        <label class="input-label" for="change-owner-reason">{{ t('sales.owner.reason') }}</label>
        <input id="change-owner-reason" v-model="reason" type="text" maxlength="200" class="input" data-testid="owner-reason" />
      </div>
      <p v-if="leaving" class="rounded-lg bg-amber-50 p-3 text-sm text-amber-800 dark:bg-amber-900/20 dark:text-amber-200" data-testid="owner-leaving">
        {{ t('sales.owner.leavingHint') }}
      </p>
      <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('sales.owner.effectHint') }}</p>
    </form>
    <template #footer>
      <div class="flex justify-end gap-3">
        <button type="button" class="btn btn-secondary" @click="emit('close')">{{ t('common.cancel') }}</button>
        <button type="submit" form="change-owner-form" class="btn btn-primary" data-testid="owner-confirm" :disabled="busy || selected === ''">
          {{ t('sales.owner.confirm') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import type { OwnerChoice } from './types'

const props = defineProps<{
  show: boolean
  target: string
  owners: OwnerChoice[]
  allowClear?: boolean
  busy?: boolean
}>()
const emit = defineEmits<{ close: []; confirm: [ownerId: number | null, reason: string] }>()

const { t } = useI18n()
const selected = ref<number | string>('')
const reason = ref('')

const options = computed(() => {
  const list: { value: number | string; label: string }[] = props.owners.map((o) => ({
    value: o.id,
    label: o.level === 2 ? t('sales.owner.level2Option', { name: o.name }) : o.name
  }))
  if (props.allowClear) list.unshift({ value: 'none', label: t('sales.owner.unassigned') })
  return list
})

const leaving = computed(() => props.owners.some((o) => o.id === selected.value && !o.isMine))

watch(
  () => props.show,
  (show) => {
    if (show) {
      selected.value = ''
      reason.value = ''
    }
  }
)

function submit() {
  if (props.busy || selected.value === '') return
  emit('confirm', selected.value === 'none' ? null : Number(selected.value), reason.value.trim())
}
</script>
