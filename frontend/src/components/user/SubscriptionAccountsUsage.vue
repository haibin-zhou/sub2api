<template>
  <div class="space-y-3">
    <!-- 使用中的账号：展开显示额度 -->
    <div
      v-for="acc in inUse"
      :key="acc.index"
      data-testid="account-in-use"
      class="space-y-2"
    >
      <div class="flex items-center gap-2 text-xs">
        <span class="font-medium text-gray-800 dark:text-gray-200">
          {{ t('userSubscriptions.officialUsage.accountLabel', { index: acc.index }) }}
        </span>
        <span class="rounded-md bg-emerald-50 px-1.5 py-0.5 text-[11px] font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300">
          {{ t('userSubscriptions.officialUsage.inUse') }}
        </span>
      </div>
      <div v-for="win in officialUsageWindows(acc.usage)" :key="win.key" class="space-y-1">
        <div class="flex items-center justify-between text-xs">
          <span class="font-medium text-gray-700 dark:text-gray-300">{{ t(win.labelKey) }}</span>
          <span class="text-gray-500 dark:text-dark-400">
            {{ officialPercent(win.window.utilization) }}%<template v-if="win.window.resets_at"> · {{ t('userSubscriptions.officialUsage.resetsAt', { time: formatResetsAt(win.window.resets_at) }) }}</template>
          </span>
        </div>
        <div class="relative h-2 overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600">
          <div
            data-testid="official-usage-bar"
            class="absolute inset-y-0 left-0 rounded-full transition-all duration-300"
            :class="usageBarClass(win.window.utilization)"
            :style="{ width: `${clampPercent(win.window.utilization)}%` }"
          ></div>
        </div>
      </div>
    </div>

    <p v-if="inUse.length === 0" class="text-xs text-gray-500 dark:text-dark-400">
      {{ t('userSubscriptions.officialUsage.noAccountInUse') }}
    </p>

    <!-- 已用完 / 未开始 / 暂无数据：各折叠成一行 -->
    <div
      v-for="group in foldedGroups"
      :key="group.status"
      :data-testid="`account-group-${group.status}`"
      class="rounded-lg border border-gray-100 dark:border-dark-700"
    >
      <button
        type="button"
        class="flex w-full items-center justify-between px-3 py-2 text-left text-xs text-gray-600 hover:bg-gray-50 dark:text-gray-300 dark:hover:bg-dark-700/50"
        :aria-expanded="isOpen(group.status) ? 'true' : 'false'"
        @click="toggle(group.status)"
      >
        <span class="flex items-center gap-2">
          <span class="h-1.5 w-1.5 rounded-full" :class="group.dotClass"></span>
          {{ t(group.labelKey, { count: group.items.length }) }}
        </span>
        <span class="text-gray-400 transition-transform" :class="{ 'rotate-90': isOpen(group.status) }">›</span>
      </button>
      <div
        v-if="isOpen(group.status)"
        data-testid="account-group-body"
        class="space-y-1.5 border-t border-gray-100 px-3 py-2 dark:border-dark-700"
      >
        <div
          v-for="acc in group.items"
          :key="acc.index"
          class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5 text-xs"
        >
          <span class="font-medium text-gray-700 dark:text-gray-300">
            {{ t('userSubscriptions.officialUsage.accountLabel', { index: acc.index }) }}
          </span>
          <span class="text-gray-500 dark:text-dark-400">
            <template v-if="officialUsageWindows(acc.usage).length">
              <template v-for="(win, i) in officialUsageWindows(acc.usage)" :key="win.key">
                <template v-if="i > 0"> · </template>{{ t(win.labelKey) }} {{ officialPercent(win.window.utilization) }}%<template v-if="group.status === 'exhausted' && win.window.resets_at && win.window.utilization >= 100"> ({{ t('userSubscriptions.officialUsage.resetsAt', { time: formatResetsAt(win.window.resets_at) }) }})</template>
              </template>
            </template>
            <template v-else-if="group.status === 'not_started'">{{ t('userSubscriptions.officialUsage.notStartedHint') }}</template>
            <template v-else>{{ t('userSubscriptions.officialUsage.unavailable') }}</template>
          </span>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { SubscriptionAccountUsage } from '@/types'
import {
  clampPercent,
  formatResetsAt,
  officialPercent,
  officialUsageWindows,
  usageBarClass
} from '@/utils/officialUsage'

const props = defineProps<{ accounts: SubscriptionAccountUsage[] }>()
const { t } = useI18n()

const inUse = computed(() => props.accounts.filter((a) => a.status === 'in_use'))

const FOLDED = [
  { status: 'exhausted', labelKey: 'userSubscriptions.officialUsage.groupExhausted', dotClass: 'bg-red-500' },
  { status: 'not_started', labelKey: 'userSubscriptions.officialUsage.groupNotStarted', dotClass: 'bg-gray-400' },
  { status: 'unknown', labelKey: 'userSubscriptions.officialUsage.groupUnknown', dotClass: 'bg-amber-400' }
] as const

const foldedGroups = computed(() =>
  FOLDED.map((g) => ({ ...g, items: props.accounts.filter((a) => a.status === g.status) })).filter(
    (g) => g.items.length > 0
  )
)

const open = ref(new Set<string>())
const isOpen = (status: string) => open.value.has(status)
function toggle(status: string) {
  const next = new Set(open.value)
  if (next.has(status)) next.delete(status)
  else next.add(status)
  open.value = next
}
</script>
