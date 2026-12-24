<template>
  <span v-if="role === 'parent'" class="block text-xs text-primary-600 dark:text-primary-400" data-testid="role-parent">
    {{ t('distribution.parentShare', { name: sourceName || '-' }) }}
  </span>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { CommissionRole } from '@/api/distributor'

defineProps<{ role?: CommissionRole; sourceName?: string }>()

const { t } = useI18n()
</script>
