<template>
  <BaseDialog :show="!!customer" :title="t('sales.customers.historyTitle')" @close="emit('close')">
    <div data-testid="history-dialog">
      <p class="mb-3 break-all text-sm text-gray-700 dark:text-gray-300">{{ customer?.email }}</p>
      <div v-if="loading" class="flex justify-center py-6"><LoadingSpinner /></div>
      <p v-else-if="failed" class="text-sm text-red-600 dark:text-red-400">{{ t('sales.loadFailed') }}</p>
      <p v-else-if="!items.length" class="text-sm text-gray-500">{{ t('sales.customers.noHistory') }}</p>
      <ul v-else class="divide-y divide-gray-100 text-sm dark:divide-dark-700">
        <li v-for="h in items" :key="h.id" class="space-y-1 py-2">
          <div class="break-all font-medium">
            {{ h.from_owner_id ? h.from_name : t('sales.owner.unassigned') }}
            →
            {{ h.to_owner_id ? h.to_name : t('sales.owner.unassigned') }}
          </div>
          <div class="break-all text-xs text-gray-500 dark:text-gray-400">
            {{ formatDateTime(h.effective_at) }} · {{ t(`sales.source.${h.source}`) }}<template v-if="h.actor_name"> · {{ h.actor_name }}</template>
          </div>
          <div v-if="h.reason" class="break-all text-xs text-gray-500 dark:text-gray-400">{{ h.reason }}</div>
        </li>
      </ul>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import { formatDateTime } from '@/utils/format'
import type { CustomerItem } from '@/api/sales'
import type { OwnerChange } from '@/api/admin/sales'

const props = defineProps<{ customer: CustomerItem | null; load?: (userId: number) => Promise<OwnerChange[]> }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()

const items = ref<OwnerChange[]>([])
const loading = ref(false)
const failed = ref(false)

watch(
  () => props.customer,
  async (customer) => {
    items.value = []
    failed.value = false
    if (!customer || !props.load) return
    loading.value = true
    try {
      const res = await props.load(customer.user_id)
      if (props.customer === customer) items.value = res
    } catch {
      if (props.customer === customer) failed.value = true
    } finally {
      if (props.customer === customer) loading.value = false
    }
  }
)
</script>
