<template>
  <!-- 套餐列表上方：价值主张 + 核心卖点 -->
  <section v-if="section === 'intro'" class="goreach-pitch-intro card overflow-hidden p-0" data-testid="goreach-pitch-intro">
    <div class="bg-gradient-to-br from-primary-50 via-white to-cyan-50 px-5 py-5 dark:from-primary-900/20 dark:via-dark-800 dark:to-cyan-900/10 sm:px-6">
      <span class="inline-flex items-center gap-1.5 rounded-full bg-primary-100 px-2.5 py-0.5 text-[11px] font-semibold text-primary-700 dark:bg-primary-500/15 dark:text-primary-300">
        <Icon name="checkCircle" size="xs" />100% 官方订阅 · 托管账号环境
      </span>
      <h2 class="mt-2 text-lg font-bold leading-snug text-gray-900 dark:text-white sm:text-xl">
        官方企业版席位，一人一号，由 Goreach 托管
      </h2>
      <p class="mt-1 text-sm leading-relaxed text-gray-600 dark:text-gray-300">
        {{ usageNote }}。不是按量计费的 API 中转，用量可在官方后台核验。
      </p>
    </div>
    <ul class="grid grid-cols-1 gap-px bg-gray-100 dark:bg-dark-700 sm:grid-cols-2 lg:grid-cols-3">
      <li v-for="item in advantages" :key="item.title" class="flex gap-3 bg-white px-5 py-3.5 dark:bg-dark-800">
        <span class="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-primary-50 text-primary-600 dark:bg-primary-500/10 dark:text-primary-400">
          <Icon :name="item.icon" size="sm" />
        </span>
        <div class="min-w-0">
          <p class="text-sm font-semibold text-gray-900 dark:text-white">{{ item.title }}</p>
          <p class="mt-0.5 text-xs leading-relaxed text-gray-500 dark:text-gray-400">{{ item.desc }}</p>
        </div>
      </li>
    </ul>
  </section>

  <!-- 套餐列表下方：对比 + 开通流程 + 购买须知 -->
  <div v-else-if="section === 'details'" class="space-y-4" data-testid="goreach-pitch-details">
    <section class="card p-5 sm:p-6">
      <h3 class="text-base font-bold text-gray-900 dark:text-white">为什么选 Goreach，而不是自己开号或合租</h3>
      <div class="mt-3 overflow-x-auto">
        <table class="w-full border-collapse text-left text-xs">
          <thead>
            <tr class="text-gray-400 dark:text-gray-500">
              <th scope="col" class="py-2 pr-3 font-medium">风险点</th>
              <th scope="col" class="hidden py-2 pr-3 font-medium sm:table-cell">自行注册</th>
              <th scope="col" class="py-2 pr-3 font-medium">普通中转 / 合租</th>
              <th scope="col" class="rounded-t-lg bg-primary-50 px-3 py-2 font-semibold text-primary-700 dark:bg-primary-500/10 dark:text-primary-300">Goreach</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in compareRows" :key="row.risk" class="border-t border-gray-100 dark:border-dark-700">
              <th scope="row" class="py-2.5 pr-3 font-medium text-gray-700 dark:text-gray-300">{{ row.risk }}</th>
              <td class="hidden py-2.5 pr-3 text-gray-500 dark:text-gray-400 sm:table-cell">{{ row.self }}</td>
              <td class="py-2.5 pr-3 text-gray-500 dark:text-gray-400">{{ row.relay }}</td>
              <td class="bg-primary-50 px-3 py-2.5 font-medium text-gray-900 dark:bg-primary-500/10 dark:text-white">
                <span class="inline-flex items-start gap-1"><Icon name="check" size="xs" class="mt-0.5 shrink-0 text-primary-600 dark:text-primary-400" />{{ row.ours }}</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section class="card p-5 sm:p-6">
      <h3 class="text-base font-bold text-gray-900 dark:text-white">下单后怎么开通</h3>
      <ol class="mt-3 grid gap-3 sm:grid-cols-3">
        <li v-for="(step, i) in steps" :key="step.title" class="rounded-xl border border-gray-100 p-3 dark:border-dark-700">
          <span class="flex h-6 w-6 items-center justify-center rounded-full bg-primary-600 text-xs font-bold text-white">{{ i + 1 }}</span>
          <p class="mt-2 text-sm font-semibold text-gray-900 dark:text-white">{{ step.title }}</p>
          <p class="mt-0.5 text-xs leading-relaxed text-gray-500 dark:text-gray-400">{{ step.desc }}</p>
        </li>
      </ol>
      <p class="mt-3 flex gap-2 rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs leading-relaxed text-amber-900 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-100">
        <Icon name="clock" size="xs" class="mt-0.5 shrink-0" /><span><b>开通提示：</b>{{ openingNotice }}</span>
      </p>
    </section>

    <section class="card p-5 sm:p-6">
      <h3 class="text-base font-bold text-gray-900 dark:text-white">购买前常见问题</h3>
      <div class="mt-2 divide-y divide-gray-100 dark:divide-dark-700">
        <details v-for="item in faqs" :key="item.q" class="group py-2.5">
          <summary class="flex cursor-pointer list-none items-center justify-between gap-3 text-sm font-medium text-gray-800 dark:text-gray-200">
            {{ item.q }}
            <Icon name="chevronDown" size="sm" class="shrink-0 text-gray-400 transition-transform group-open:rotate-180" />
          </summary>
          <p class="mt-1.5 text-xs leading-relaxed text-gray-500 dark:text-gray-400">{{ item.a }}</p>
        </details>
      </div>
      <p class="mt-3 text-[11px] leading-relaxed text-gray-400 dark:text-gray-500">{{ refundNote }} {{ policyNote }}</p>
    </section>
  </div>

  <!-- 确认支付页：付款前再确认一次权益与须知 -->
  <section v-else class="card p-5" data-testid="goreach-pitch-confirm">
    <p class="text-sm font-semibold text-gray-900 dark:text-white">{{ renewing ? '续费后继续享有' : '订阅后你将获得' }}</p>
    <ul class="mt-2 grid gap-x-4 gap-y-1.5 sm:grid-cols-2">
      <li v-for="item in advantages" :key="item.title" class="flex items-start gap-1.5 text-xs text-gray-600 dark:text-gray-300">
        <Icon name="checkCircle" size="xs" class="mt-0.5 shrink-0 text-primary-600 dark:text-primary-400" />{{ item.title }}
      </li>
    </ul>
    <p class="mt-3 border-t border-gray-100 pt-3 text-[11px] leading-relaxed text-gray-500 dark:border-dark-700 dark:text-gray-400">
      <template v-if="renewing">续费立即生效，沿用原席位与原账号，无需重新开通。</template><template v-else>{{ openingNotice }}</template> {{ refundNote }}
    </p>
  </section>
</template>

<script setup lang="ts">
import Icon from '@/components/icons/Icon.vue'
import {
  GOREACH_ADVANTAGES,
  GOREACH_COMPARE_ROWS,
  GOREACH_FAQS,
  GOREACH_ONBOARDING_STEPS,
  GOREACH_OPENING_NOTICE,
  GOREACH_POLICY_NOTE,
  GOREACH_REFUND_NOTE,
  GOREACH_USAGE_NOTE,
} from '@/components/home/goreachContent'

// renewing：确认页是否为续费已有专属席位（续费不需要等待开通）
withDefaults(defineProps<{ section?: 'intro' | 'details' | 'confirm'; renewing?: boolean }>(), { section: 'intro', renewing: false })

const advantages = GOREACH_ADVANTAGES
const compareRows = GOREACH_COMPARE_ROWS
const steps = GOREACH_ONBOARDING_STEPS
const usageNote = GOREACH_USAGE_NOTE
const openingNotice = GOREACH_OPENING_NOTICE
const refundNote = GOREACH_REFUND_NOTE
const policyNote = GOREACH_POLICY_NOTE
// 购买页只放与下单决策直接相关的问题（最后一条引用了首页“延伸阅读”，此处不展示）
const faqs = GOREACH_FAQS.filter((f) => !f.a.includes('延伸阅读'))
</script>
