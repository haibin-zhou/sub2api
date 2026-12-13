<template>
  <BaseDialog :show="show" :title="t('admin.distribution.distributors.bindTitle')" @close="emit('close')">
    <div class="space-y-3">
      <p class="text-sm text-gray-600 dark:text-gray-300">
        {{ t('admin.distribution.distributors.bindHint', { email: distributor?.email ?? '' }) }}
      </p>
      <UserPicker :placeholder="t('admin.distribution.distributors.inviteeSearchPlaceholder')" @select="onPick" />
    </div>
    <template #footer>
      <div class="flex justify-end gap-2">
        <button class="btn btn-secondary" @click="emit('close')">{{ t('common.cancel') }}</button>
        <button class="btn btn-primary" data-testid="bind-submit" :disabled="submitting || !invitee" @click="submit">
          {{ t('common.confirm') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import UserPicker, { type PickedUser } from './UserPicker.vue'
import { distributorsAdminAPI, type DistributorView } from '@/api/admin/distributors'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'

const props = defineProps<{ show: boolean; distributor: DistributorView | null }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'saved'): void }>()

const { t } = useI18n()
const appStore = useAppStore()
const invitee = ref<PickedUser | null>(null)
const submitting = ref(false)

watch(() => props.show, (v) => { if (v) invitee.value = null })

function onPick(u: PickedUser) {
  invitee.value = u
}

async function submit() {
  if (!props.distributor || !invitee.value) return
  submitting.value = true
  try {
    await distributorsAdminAPI.bindInvitee(props.distributor.user_id, invitee.value.id)
    appStore.showSuccess(t('admin.distribution.distributors.bindSuccess'))
    emit('saved')
  } catch (err) {
    appStore.showError(
      extractApiErrorMessage(err, t('admin.distribution.saveFailed'), {
        DISTRIBUTOR_INVITEE_HAS_ORDERS: t('admin.distribution.distributors.bindHasOrders')
      })
    )
  } finally {
    submitting.value = false
  }
}
</script>
