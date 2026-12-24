<template>
  <span
    v-if="kind"
    class="mr-1 inline-block whitespace-nowrap rounded px-1.5 text-xs"
    :class="kind === 'renewal'
      ? 'bg-primary-50 text-primary-700 dark:bg-primary-900/20 dark:text-primary-300'
      : 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'"
    data-testid="commission-kind"
  >
    {{ t(`distribution.kind.${kind}`) }}
  </span>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { CommissionKind } from '@/api/distributor'

defineProps<{ kind?: CommissionKind }>()

const { t } = useI18n()
</script>
