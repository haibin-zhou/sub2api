<template>
  <div class="gp-card" :data-tier="card.tier">
    <div class="plan-head">
      <h3 data-testid="plan-tier">{{ card.tier }}</h3>
      <span data-testid="plan-usage">{{ card.usageNote }}</span>
    </div>

    <div class="seats" role="group" aria-label="席位数量">
      <span>席位数量</span>
      <template v-if="seatSwitchable">
        <button
          v-for="n in card.seatOptions"
          :key="n"
          type="button"
          :aria-pressed="n === seats"
          :class="['seat-pill', { on: n === seats }]"
          :data-testid="`seat-pill-${n}`"
          @click="chooseSeats(n)"
        >{{ n }} 席位</button>
      </template>
      <span v-else class="seat-pill on" :data-testid="`seat-pill-${seats}`">{{ seats }} 席位</span>
    </div>

    <!-- 版本块是原生按钮：键盘可达，Enter/Space 由浏览器处理；内部只用 span 以保持合法的按钮内容 -->
    <button
      v-for="v in VERSIONS"
      :key="v"
      type="button"
      :class="['ver', { pick: version === v, off: !planAt(v, seats) }]"
      :data-testid="`ver-${v}`"
      :aria-pressed="version === v"
      :disabled="!planAt(v, seats)"
      @click="chooseVersion(v)"
    >
      <span v-if="v === 'warranty'" class="ver-rec">{{ GOREACH_WARRANTY_BADGE }}</span>
      <span class="ver-tag">{{ GOREACH_VERSION_COPY[v].label }}</span>
      <template v-if="planAt(v, seats)">
        <span class="ver-pr">
          <span class="cur">{{ symbolOf(planAt(v, seats)!) }}</span>
          <b class="num">{{ amountText(planAt(v, seats)!.price) }}</b>
          <span v-if="planAt(v, seats)!.currency" class="unit">{{ planAt(v, seats)!.currency }}</span>
          <span v-if="usdOf(planAt(v, seats)!)" class="usd">≈ {{ usdOf(planAt(v, seats)!) }}</span>
        </span>
        <span class="ver-fx">{{ GOREACH_PLAN_PERIOD }}</span>
      </template>
      <span v-else class="ver-pr ver-none">{{ seats }} 席位暂无此版本</span>
      <span class="ver-seat">
        <template v-if="card.seatOptions.length <= 1">{{ seats }} 席位 · {{ GOREACH_SINGLE_SEAT_NOTE }}</template>
        <template v-else>
          <template v-for="(entry, i) in seatPrices(v)" :key="entry.seats">
            <template v-if="i > 0"> · </template>{{ entry.seats }} 席位 <b>{{ entry.text }}</b>
          </template>
        </template>
      </span>
      <span class="ver-desc">{{ GOREACH_VERSION_COPY[v].desc }}</span>
    </button>

    <p class="plan-note" data-testid="plan-note">{{ GOREACH_TIER_NOTES[card.tier] }}</p>
    <button
      type="button"
      class="plan-cta"
      data-testid="plan-cta"
      :disabled="disabled || !selectedPlan"
      @click="onSelect"
    >{{ ctaLabel }}</button>
  </div>
</template>

<script setup lang="ts" generic="P extends PlanLike">
import { computed, ref, watch } from 'vue'
import type { PlanLike, TierCardModel } from './planMatrix'
import { currencySymbol, usdReferenceText } from './currency'
import {
  GOREACH_PLAN_CTA,
  GOREACH_PLAN_PERIOD,
  GOREACH_SEAT_RENEWAL_CTA,
  GOREACH_SINGLE_SEAT_NOTE,
  GOREACH_TIER_NOTES,
  GOREACH_VERSION_COPY,
  GOREACH_WARRANTY_BADGE,
} from '@/components/home/goreachContent'

type Version = 'normal' | 'warranty'
const VERSIONS: Version[] = ['normal', 'warranty']

const props = defineProps<{
  card: TierCardModel<P>
  /** 覆盖底部按钮文案（默认「立即开通」） */
  ctaText?: string
  disabled?: boolean
  /** 选中这些套餐即为续费用户已有的专属席位：按钮改为「续费我的席位」 */
  renewalPlanIds?: number[]
}>()
const emit = defineEmits<{ select: [plan: P] }>()

function planAt(v: Version, n: number): P | undefined {
  return (v === 'warranty' ? props.card.warranty : props.card.normal)[n]
}

function defaultVersion(n: number): Version {
  return planAt('warranty', n) ? 'warranty' : 'normal'
}

const seats = ref(props.card.seatOptions[0] ?? 1)
const version = ref<Version>(defaultVersion(seats.value))

// 卡片数据刷新（如重新拉取套餐）后，若当前席位已不存在则回到默认。
// 这里不用 deep：依赖上游 buildPlanMatrix 的 computed 每次重算都返回新的 card 对象（引用变化即触发）。
watch(
  () => props.card,
  (card) => {
    if (!card.seatOptions.includes(seats.value)) seats.value = card.seatOptions[0] ?? 1
    if (!planAt(version.value, seats.value)) version.value = defaultVersion(seats.value)
  },
)

const seatSwitchable = computed(() => props.card.seatOptions.length > 1)
const selectedPlan = computed(() => planAt(version.value, seats.value))

function chooseSeats(n: number) {
  seats.value = n
  if (!planAt(version.value, n)) version.value = version.value === 'warranty' ? 'normal' : 'warranty'
}

function chooseVersion(v: Version) {
  if (planAt(v, seats.value)) version.value = v
}

function symbolOf(plan: PlanLike): string {
  return currencySymbol(plan.currency || 'USD')
}

function amountText(n: number): string {
  return Number.isInteger(n) ? String(n) : n.toFixed(2)
}

function usdOf(plan: PlanLike): string {
  return usdReferenceText(plan.price, plan.currency)
}

function seatPrices(v: Version): Array<{ seats: number; text: string }> {
  const list: Array<{ seats: number; text: string }> = []
  for (const n of props.card.seatOptions) {
    const plan = planAt(v, n)
    if (plan) list.push({ seats: n, text: `${symbolOf(plan)}${amountText(plan.price)}` })
  }
  return list
}

const ctaLabel = computed(() => {
  const plan = selectedPlan.value
  if (plan && props.renewalPlanIds?.includes(plan.id)) return GOREACH_SEAT_RENEWAL_CTA
  return props.ctaText || GOREACH_PLAN_CTA
})

function onSelect() {
  if (props.disabled || !selectedPlan.value) return
  emit('select', selectedPlan.value)
}
</script>

<style scoped>
/* 配色取参考稿「Anthropic 风格：浅色科技简洁」；暗色模式跟随站点 html.dark */
.gp-card {
  --gp-p: #ffffff;
  --gp-p2: #f1f6f4;
  --gp-bd: #e3eae6;
  --gp-bd2: #ccd9d2;
  --gp-tx: #1b211e;
  --gp-mu: #5d6a64;
  --gp-a: #e2652a;
  --gp-g: #0e8a6d;
  --gp-pick-bg: linear-gradient(180deg, #fff8f3, #ffffff);
  --gp-shadow: 0 2px 10px rgba(20, 40, 30, 0.04);

  display: flex;
  flex-direction: column;
  background: var(--gp-p);
  color: var(--gp-tx);
  border: 1px solid var(--gp-bd);
  border-top: 3px solid var(--gp-a);
  border-radius: 14px;
  padding: 26px 26px 24px;
  box-shadow: var(--gp-shadow);
  text-align: left;
}

:global(html.dark .gp-card) {
  --gp-p: #161e2a;
  --gp-p2: #1c2635;
  --gp-bd: #273245;
  --gp-bd2: #3a4a62;
  --gp-tx: #e9eef6;
  --gp-mu: #98a6ba;
  --gp-a: #f08a4b;
  --gp-g: #4fd1b0;
  --gp-pick-bg: #1c2635;
  --gp-shadow: 0 2px 10px rgba(0, 0, 0, 0.25);
}

.plan-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 18px;
}
.plan-head h3 {
  margin: 0;
  font-size: 20px;
  font-weight: 700;
  letter-spacing: -0.02em;
  color: var(--gp-tx);
}
.plan-head span {
  font-size: 12px;
  color: var(--gp-mu);
}

.seats {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  border: 1px solid var(--gp-bd);
  background: var(--gp-p2);
  border-radius: 9px;
  padding: 9px 11px;
  margin-bottom: 18px;
  font-size: 12px;
  color: var(--gp-mu);
}
.seat-pill {
  border: 1px solid var(--gp-bd2);
  background: var(--gp-p);
  border-radius: 6px;
  padding: 3px 9px;
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--gp-mu);
}
button.seat-pill {
  cursor: pointer;
  transition: border-color 0.15s, color 0.15s;
}
button.seat-pill:hover:not(.on) {
  border-color: var(--gp-a);
  color: var(--gp-a);
}
.seat-pill.on {
  background: var(--gp-a);
  border-color: var(--gp-a);
  color: #fff;
  font-weight: 600;
}

.ver {
  position: relative;
  display: block;
  width: 100%;
  font: inherit;
  color: inherit;
  text-align: left;
  border: 1px solid var(--gp-bd);
  border-radius: 11px;
  padding: 16px 18px;
  margin-bottom: 12px;
  background: var(--gp-p);
  cursor: pointer;
  transition: border-color 0.15s, background 0.15s;
}
.ver:hover:not(.pick):not(.off) {
  border-color: var(--gp-bd2);
}
.ver:focus-visible,
.seat-pill:focus-visible,
.plan-cta:focus-visible {
  outline: 2px solid var(--gp-a);
  outline-offset: 2px;
}
.ver.pick {
  border-color: var(--gp-a);
  background: var(--gp-pick-bg);
}
.ver.off {
  cursor: not-allowed;
  opacity: 0.5;
}
.ver-rec {
  position: absolute;
  top: -10px;
  right: 14px;
  background: var(--gp-a);
  color: #fff;
  font-size: 11px;
  font-weight: 600;
  border-radius: 99px;
  padding: 3px 11px;
}
.ver.off .ver-rec {
  background: var(--gp-mu);
}
.ver-tag {
  display: inline-block;
  font-size: 11px;
  font-weight: 600;
  color: var(--gp-mu);
  letter-spacing: 0.04em;
  margin-bottom: 8px;
}
.ver.pick .ver-tag {
  color: var(--gp-a);
}
.ver-pr {
  display: flex;
  align-items: baseline;
  gap: 5px;
  flex-wrap: wrap;
}
.ver-pr .cur {
  font-size: 13px;
  color: var(--gp-mu);
}
.ver-pr .num {
  font-size: 32px;
  font-weight: 700;
  color: var(--gp-a);
  letter-spacing: -0.03em;
  line-height: 1.1;
}
.ver-pr .unit {
  font-size: 12px;
  color: var(--gp-mu);
}
.ver-pr .usd {
  font-size: 12.5px;
  color: var(--gp-mu);
  margin-left: auto;
}
.ver-none {
  font-size: 13px;
  color: var(--gp-mu);
  min-height: 35px;
  align-items: center;
}
.ver-fx,
.ver-seat {
  display: block;
  font-size: 11.5px;
  color: var(--gp-mu);
  margin: 6px 0 0;
}
.ver-seat b {
  color: var(--gp-tx);
  font-weight: 600;
}
.ver-desc {
  display: block;
  font-size: 12px;
  color: var(--gp-mu);
  line-height: 1.7;
  margin: 10px 0 0;
  padding-top: 10px;
  border-top: 1px dashed var(--gp-bd);
}

.plan-note {
  font-size: 12px;
  color: var(--gp-mu);
  margin: 14px 0 18px;
  line-height: 1.7;
}
.plan-cta {
  margin-top: auto;
  width: 100%;
  padding: 11px;
  border: none;
  border-radius: 9px;
  background: var(--gp-a);
  color: #fff;
  font-size: 14px;
  font-weight: 600;
  cursor: pointer;
  transition: opacity 0.15s;
}
.plan-cta:hover:not(:disabled) {
  opacity: 0.9;
}
.plan-cta:disabled {
  cursor: not-allowed;
  opacity: 0.5;
}

@media (max-width: 520px) {
  .gp-card {
    padding: 22px 18px 20px;
  }
  .ver-pr .usd {
    margin-left: 0;
  }
}
</style>
