<template>
  <!-- 套餐列表上方：价值主张 + 核心利益点（文案与首页「核心利益点」一致） -->
  <section v-if="section === 'intro'" class="goreach-pitch-intro card overflow-hidden p-0" data-testid="goreach-pitch-intro">
    <div class="bg-gradient-to-br from-[#e2f3ee] via-[#eef8f5] to-white px-5 py-5 dark:from-[#122a26] dark:via-[#16202b] dark:to-dark-800 sm:px-6">
      <span class="inline-flex items-center gap-1.5 rounded-full border border-[#c3e6da] bg-[#d8f0e8] px-2.5 py-0.5 text-[11px] font-semibold text-[#0d7a60] dark:border-[#245246] dark:bg-[#173b33] dark:text-[#6fdcbc]">
        <Icon name="checkCircle" size="xs" />{{ intro.tag }}
      </span>
      <h2 class="mt-2 text-lg font-bold leading-snug text-gray-900 dark:text-white sm:text-xl">{{ intro.title }}</h2>
      <p class="mt-1 text-sm leading-relaxed text-gray-600 dark:text-gray-300">{{ intro.sub }}</p>
    </div>
    <ul class="grid grid-cols-1 gap-px bg-gray-100 dark:bg-dark-700 sm:grid-cols-2 lg:grid-cols-3">
      <li v-for="item in advantages" :key="item.title" class="flex gap-3 bg-white px-5 py-3.5 dark:bg-dark-800">
        <span class="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-[#e9f5f1] text-[#0e8a6d] dark:bg-[#12302a] dark:text-[#4fd1b0]">
          <Icon :name="item.icon" size="sm" />
        </span>
        <div class="min-w-0">
          <p class="text-sm font-semibold text-gray-900 dark:text-white">{{ item.title }}</p>
          <p class="mt-0.5 text-xs leading-relaxed text-gray-500 dark:text-gray-400">{{ item.desc }}</p>
        </div>
      </li>
    </ul>
  </section>

  <!-- 套餐列表下方：售后规则 + 方案对比 + 使用方式 + 常见问题 -->
  <div v-else-if="section === 'details'" class="space-y-4" data-testid="goreach-pitch-details">
    <section class="card p-5 sm:p-6" data-testid="goreach-pitch-service">
      <h3 class="text-base font-bold text-gray-900 dark:text-white">{{ svc.title }}</h3>
      <p class="mt-1 text-xs leading-relaxed text-gray-500 dark:text-gray-400">{{ svc.sub }}</p>

      <div class="mt-4 grid gap-3 sm:grid-cols-2">
        <div v-for="v in svc.versions" :key="v.title" :class="box">
          <p :class="boxTitle"><span class="text-[#b8791f] dark:text-[#e8c07a]" aria-hidden="true">{{ v.mark }}</span>{{ v.title }}</p>
          <p :class="boxText">{{ v.desc }}</p>
        </div>
      </div>
      <div :class="[box, 'mt-3']">
        <p :class="boxTitle">{{ svc.share.title }}</p>
        <p v-for="line in svc.share.lines" :key="line" :class="boxText">{{ line }}</p>
      </div>
      <div class="mt-3 grid gap-3 sm:grid-cols-2">
        <div v-for="m in [svc.refund, svc.reseat]" :key="m.title" :class="box">
          <p :class="boxTitle">{{ m.title }}</p>
          <p :class="boxText">{{ m.formula }}</p>
          <p class="mt-2 rounded-lg bg-[#f1f6f4] px-3 py-2 text-xs text-[#0e8a6d] dark:bg-dark-700 dark:text-[#4fd1b0]">{{ m.note }}</p>
        </div>
      </div>
      <div class="mt-3 rounded-xl border border-[#ccd9d2] bg-[#e9f5f1] px-4 py-3 text-center text-sm leading-relaxed text-gray-800 dark:border-dark-600 dark:bg-[#12302a] dark:text-gray-100">
        <p v-for="line in svc.choice" :key="line">{{ line }}</p>
      </div>
      <div :class="[box, 'mt-3 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between']">
        <div>
          <p :class="boxTitle">{{ svc.example.title }}</p>
          <p v-for="line in svc.example.lines" :key="line" :class="boxText">{{ line }}</p>
        </div>
        <div class="space-y-1 text-xs text-gray-500 dark:text-gray-400 sm:text-right">
          <p>{{ svc.example.refundLabel }} <b class="ml-1 text-lg font-semibold text-[#b8791f] dark:text-[#e8c07a]">{{ svc.example.refund }}</b></p>
          <p>{{ svc.example.reseatLabel }} <b class="ml-1 text-lg font-semibold text-[#b8791f] dark:text-[#e8c07a]">{{ svc.example.reseat }}</b></p>
        </div>
      </div>
      <div class="mt-3 rounded-xl border border-gray-100 border-l-[3px] border-l-[#c1493a] px-4 py-3 dark:border-dark-700 dark:border-l-[#ef9a9a]">
        <p :class="boxTitle">{{ svc.exclusions.title }}</p>
        <ul class="mt-1 space-y-1">
          <li v-for="item in svc.exclusions.items" :key="item" class="flex gap-2 text-xs leading-relaxed text-gray-500 dark:text-gray-400">
            <span class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full bg-[#0e8a6d] dark:bg-[#4fd1b0]" aria-hidden="true"></span>{{ item }}
          </li>
        </ul>
      </div>
      <div class="mt-3 grid gap-3 sm:grid-cols-2">
        <p v-for="f in svc.footnotes" :key="f" class="rounded-lg border border-gray-100 px-3 py-2 text-xs text-gray-500 dark:border-dark-700 dark:text-gray-400">{{ f }}</p>
      </div>
    </section>

    <section class="card p-5 sm:p-6">
      <h3 class="text-base font-bold text-gray-900 dark:text-white">{{ compare.title }}</h3>
      <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ compare.sub }}</p>
      <div class="mt-3 rounded-xl border border-gray-100 border-l-[3px] border-l-[#c1493a] px-4 py-3 dark:border-dark-700 dark:border-l-[#ef9a9a]" role="note">
        <p :class="boxTitle">{{ policy.title }}</p>
        <p :class="boxText">{{ policy.text }}</p>
      </div>
      <div class="mt-3 overflow-x-auto">
        <table class="w-full border-collapse text-left text-xs">
          <thead>
            <tr class="text-gray-400 dark:text-gray-500">
              <th scope="col" class="py-2 pr-3 font-medium">风险点</th>
              <th scope="col" class="hidden py-2 pr-3 font-medium sm:table-cell">自行注册</th>
              <th scope="col" class="py-2 pr-3 font-medium">普通中转 / 合租</th>
              <th scope="col" class="rounded-t-lg bg-[#eef7f3] px-3 py-2 font-semibold text-[#0e8a6d] dark:bg-[#12302a] dark:text-[#4fd1b0]">Goreach 方案</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in compareRows" :key="row.risk" class="border-t border-gray-100 dark:border-dark-700">
              <th scope="row" class="py-2.5 pr-3 font-medium text-gray-700 dark:text-gray-300">{{ row.risk }}</th>
              <td class="hidden py-2.5 pr-3 text-gray-500 dark:text-gray-400 sm:table-cell">{{ row.self }}</td>
              <td class="py-2.5 pr-3 text-gray-500 dark:text-gray-400">{{ row.relay }}</td>
              <td class="bg-[#eef7f3] px-3 py-2.5 font-medium text-[#0e8a6d] dark:bg-[#12302a] dark:text-[#4fd1b0]">
                <span class="inline-flex items-start gap-1"><Icon name="check" size="xs" class="mt-0.5 shrink-0" />{{ row.ours }}</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section class="card p-5 sm:p-6">
      <h3 class="text-base font-bold text-gray-900 dark:text-white">{{ how.title }}</h3>
      <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ how.sub }}</p>
      <ol class="mt-3 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <li v-for="(step, i) in steps" :key="step.title" class="rounded-xl border border-gray-100 p-3 dark:border-dark-700">
          <span class="flex h-6 w-6 items-center justify-center rounded-md bg-[#e9f5f1] text-xs font-bold text-[#e2652a] dark:bg-[#1c2540] dark:text-[#f08a4b]">{{ i + 1 }}</span>
          <p class="mt-2 text-sm font-semibold text-gray-900 dark:text-white">{{ step.title }}</p>
          <p class="mt-0.5 text-xs leading-relaxed text-gray-500 dark:text-gray-400">{{ step.desc }}</p>
        </li>
      </ol>
      <p class="mt-3 flex gap-2 rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs leading-relaxed text-amber-900 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-100">
        <Icon name="clock" size="xs" class="mt-0.5 shrink-0" /><span><b>开通提示：</b>{{ openingNotice }}</span>
      </p>
    </section>

    <section class="card p-5 sm:p-6">
      <h3 class="text-base font-bold text-gray-900 dark:text-white">{{ faqTitle }}</h3>
      <div class="mt-2 divide-y divide-gray-100 dark:divide-dark-700">
        <details v-for="item in faqs" :key="item.q" class="group py-2.5">
          <summary class="flex cursor-pointer list-none items-center justify-between gap-3 text-sm font-medium text-gray-800 dark:text-gray-200">
            {{ item.q }}
            <Icon name="chevronDown" size="sm" class="shrink-0 text-gray-400 transition-transform group-open:rotate-180" />
          </summary>
          <p class="mt-1.5 text-xs leading-relaxed text-gray-500 dark:text-gray-400">{{ item.a }}</p>
        </details>
      </div>
    </section>
  </div>

  <!-- 确认支付页：付款前再确认一次权益与须知 -->
  <section v-else class="card p-5" data-testid="goreach-pitch-confirm">
    <p class="text-sm font-semibold text-gray-900 dark:text-white">{{ renewing ? '续费后继续享有' : '订阅后你将获得' }}</p>
    <ul class="mt-2 grid gap-x-4 gap-y-1.5 sm:grid-cols-2">
      <li v-for="item in advantages" :key="item.title" class="flex items-start gap-1.5 text-xs text-gray-600 dark:text-gray-300">
        <Icon name="checkCircle" size="xs" class="mt-0.5 shrink-0 text-[#0e8a6d] dark:text-[#4fd1b0]" />{{ item.title }}
      </li>
    </ul>
    <p class="mt-3 border-t border-gray-100 pt-3 text-[11px] leading-relaxed text-gray-500 dark:border-dark-700 dark:text-gray-400">
      <template v-if="renewing && expired">席位已到期，续费后恢复使用；原账号若已回收，会分配新的账号，等待期间不计天数。</template><template v-else-if="renewing">续费立即生效，沿用原席位与原账号，无需重新开通。</template><template v-else>{{ openingNotice }}</template> {{ afterSalesNote }}
    </p>
  </section>
</template>

<script setup lang="ts">
import Icon from '@/components/icons/Icon.vue'
import {
  GOREACH_ADVANTAGES,
  GOREACH_AFTER_SALES,
  GOREACH_AFTER_SALES_NOTE,
  GOREACH_COMPARE_INTRO,
  GOREACH_COMPARE_ROWS,
  GOREACH_FAQ_TITLE,
  GOREACH_FAQS,
  GOREACH_HOW_INTRO,
  GOREACH_HOW_STEPS,
  GOREACH_INTRO,
  GOREACH_OPENING_NOTICE,
  GOREACH_POLICY_RISK,
} from '@/components/home/goreachContent'

// renewing：确认页是否为续费已有专属席位（续费不需要等待开通）；expired：该席位已到期，账号可能已回收
withDefaults(defineProps<{ section?: 'intro' | 'details' | 'confirm'; renewing?: boolean; expired?: boolean }>(), { section: 'intro', renewing: false, expired: false })

const intro = GOREACH_INTRO
const advantages = GOREACH_ADVANTAGES
const svc = GOREACH_AFTER_SALES
const compare = GOREACH_COMPARE_INTRO
const compareRows = GOREACH_COMPARE_ROWS
const policy = GOREACH_POLICY_RISK
const how = GOREACH_HOW_INTRO
const steps = GOREACH_HOW_STEPS
const faqTitle = GOREACH_FAQ_TITLE
const faqs = GOREACH_FAQS
const openingNotice = GOREACH_OPENING_NOTICE
const afterSalesNote = GOREACH_AFTER_SALES_NOTE

// 售后规则区的小面板样式（与价格卡同一组浅色调）
const box = 'rounded-xl border border-gray-100 px-4 py-3 dark:border-dark-700'
const boxTitle = 'flex items-center gap-2 text-sm font-semibold text-gray-900 dark:text-white'
const boxText = 'mt-1 text-xs leading-relaxed text-gray-500 dark:text-gray-400'
</script>
