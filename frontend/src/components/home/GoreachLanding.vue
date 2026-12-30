<template>
  <div ref="rootEl" class="goreach" @click="onAnchorClick">
    <header class="nav">
      <div class="wrap">
        <router-link class="brand" to="/home" aria-label="Goreach 首页"
          ><img v-if="siteLogo" class="brand-logo" :src="siteLogo" alt="" aria-hidden="true" /><span
            v-else
            class="brand-mark"
            aria-hidden="true"
          ></span
          >Goreach</router-link
        >
        <nav class="nav-links" aria-label="页面导航">
          <a v-for="item in NAV" :key="item.id" :href="`#${item.id}`">{{ item.label }}</a>
        </nav>
        <div class="nav-auth">
          <router-link v-if="isAuthenticated" class="gr-btn gr-btn-primary gr-btn-sm" :to="dashboardPath"
            >进入控制台</router-link
          >
          <template v-else>
            <router-link class="gr-btn gr-btn-sm" to="/login">登录</router-link>
            <router-link class="gr-btn gr-btn-primary gr-btn-sm" to="/register">注册</router-link>
          </template>
        </div>
      </div>
    </header>

    <main class="wrap">
      <!-- 01 核心利益点 -->
      <section id="top" class="intro-sec">
        <div class="intro">
          <span class="intag"><i aria-hidden="true"></i>{{ INTRO.tag }}</span>
          <h1>{{ INTRO.title }}</h1>
          <p class="intro-sub">{{ INTRO.sub }}</p>
          <div class="iig">
            <div v-for="item in ADVANTAGES" :key="item.title" class="ii">
              <Icon :name="item.icon" size="lg" :stroke-width="1.7" class="ii-ic" aria-hidden="true" />
              <h3>{{ item.title }}</h3>
              <p>{{ item.desc }}</p>
            </div>
          </div>
        </div>
      </section>

      <!-- 02 订阅价格 -->
      <section id="pricing">
        <p class="k"><b>02</b>订阅价格</p>
        <h2>{{ PRICING.title }}</h2>
        <p class="sub">{{ PRICING.sub }}</p>
        <div v-if="matrix.cards.length" class="plan-grid">
          <GoreachPlanCard
            v-for="card in matrix.cards"
            :key="card.tier"
            :card="card"
            :cta-text="isAuthenticated ? GOREACH_PLAN_CTA : '注册并开通'"
            @select="onSelectPlan"
          />
        </div>
        <div v-if="extraPlans.length" class="extra-grid">
          <article v-for="plan in extraPlans" :key="plan.key" class="plan-extra">
            <h3>{{ plan.name }}</h3>
            <p v-if="plan.description" class="extra-desc">{{ plan.description }}</p>
            <p class="extra-pr">
              <span class="cur">{{ plan.symbol }}</span><b class="num">{{ plan.priceText }}</b
              ><span class="per">/ {{ plan.period }}</span><span v-if="plan.usdText" class="usd">≈ {{ plan.usdText }}</span>
            </p>
            <p v-if="plan.originalText" class="was">原价 {{ plan.symbol }}{{ plan.originalText }}</p>
            <ul v-if="plan.features.length">
              <li v-for="(f, i) in plan.features" :key="i">{{ f }}</li>
            </ul>
            <router-link class="gr-btn gr-btn-primary extra-cta" :to="planLink(plan.id)">{{
              isAuthenticated ? GOREACH_PLAN_CTA : '注册并开通'
            }}</router-link>
          </article>
        </div>
        <p class="foot">{{ PRICING.foot }}</p>
      </section>

      <!-- 03 售后服务 -->
      <section id="service">
        <p class="k"><b>03</b>售后服务</p>
        <h2>{{ SVC.title }}</h2>
        <p class="sub">{{ SVC.sub }}</p>
        <div class="svc-grid">
          <div v-for="v in SVC.versions" :key="v.title" class="svc-box">
            <h3><span class="ico" aria-hidden="true">{{ v.mark }}</span>{{ v.title }}</h3>
            <p>{{ v.desc }}</p>
          </div>
        </div>
        <div class="svc-box svc-wide">
          <h3>{{ SVC.share.title }}</h3>
          <p v-for="line in SVC.share.lines" :key="line">{{ line }}</p>
        </div>
        <div class="svc-grid svc-wide">
          <div v-for="m in [SVC.refund, SVC.reseat]" :key="m.title" class="svc-box">
            <h3>{{ m.title }}</h3>
            <p>{{ m.formula }}</p>
            <span class="svc-formula">{{ m.note }}</span>
          </div>
        </div>
        <div class="svc-callout">
          <p v-for="line in SVC.choice" :key="line">{{ line }}</p>
        </div>
        <div class="svc-example">
          <div>
            <h3>{{ SVC.example.title }}</h3>
            <p v-for="line in SVC.example.lines" :key="line">{{ line }}</p>
          </div>
          <div class="svc-eg-num">
            <div>{{ SVC.example.refundLabel }} <b>{{ SVC.example.refund }}</b></div>
            <div>{{ SVC.example.reseatLabel }} <b>{{ SVC.example.reseat }}</b></div>
          </div>
        </div>
        <div class="svc-rules">
          <h3>{{ SVC.exclusions.title }}</h3>
          <ul>
            <li v-for="item in SVC.exclusions.items" :key="item">{{ item }}</li>
          </ul>
        </div>
        <div class="svc-foot">
          <div v-for="f in SVC.footnotes" :key="f">{{ f }}</div>
        </div>
      </section>

      <!-- 04 方案对比 -->
      <section id="risk">
        <p class="k"><b>04</b>方案对比</p>
        <h2>{{ COMPARE.title }}</h2>
        <p class="sub">{{ COMPARE.sub }}</p>
        <div class="warn" role="note">
          <h3>{{ POLICY.title }}</h3>
          <p>{{ POLICY.text }}</p>
        </div>
        <div class="tw">
          <table class="compare">
            <thead>
              <tr>
                <th scope="col">风险点</th>
                <th scope="col">自行注册</th>
                <th scope="col">普通中转 / 合租</th>
                <th scope="col">Goreach 方案</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in COMPARE_ROWS" :key="row.risk">
                <th scope="row">{{ row.risk }}</th>
                <td>{{ row.self }}</td>
                <td>{{ row.relay }}</td>
                <td>{{ row.ours }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <!-- 05 使用方式 -->
      <section id="how">
        <p class="k"><b>05</b>使用方式</p>
        <h2>{{ HOW.title }}</h2>
        <p class="sub">{{ HOW.sub }}</p>
        <ol class="steps">
          <li v-for="(step, i) in HOW_STEPS" :key="step.title" class="step">
            <span class="sn">{{ i + 1 }}</span>
            <h3>{{ step.title }}</h3>
            <p>{{ step.desc }}</p>
          </li>
        </ol>
        <div class="bridge">
          <h3>{{ WORKBENCH.title }}</h3>
          <p class="bdesc">{{ WORKBENCH.desc }}</p>
          <div class="flow">
            <div class="fcard">
              <div class="fic" aria-hidden="true">G</div>
              <div class="ft">{{ WORKBENCH.hub.name }}</div>
              <div class="fd">{{ WORKBENCH.hub.desc }}</div>
              <span class="fb">{{ WORKBENCH.hub.badge }}</span>
            </div>
            <div class="fmid" aria-hidden="true"><i></i><span>{{ WORKBENCH.link }}</span></div>
            <div class="fapps">
              <div v-for="app in WORKBENCH.apps" :key="app.key" class="fapp">
                <span :class="['ai', `ai-${app.key}`]" aria-hidden="true">{{ app.mark }}</span>
                <div>
                  <b>{{ app.name }}</b><em>{{ app.desc }}</em>
                </div>
              </div>
            </div>
          </div>
          <p class="fnote">{{ WORKBENCH.note }}</p>
        </div>
      </section>

      <!-- 06 常见问题 -->
      <section id="faq">
        <p class="k"><b>06</b>FAQ</p>
        <div class="faq-wrap">
          <h2>{{ FAQ_TITLE }}</h2>
          <details v-for="(item, index) in FAQS" :key="item.q" :open="index === 0">
            <summary>{{ item.q }}</summary>
            <p class="ans">{{ item.a }}</p>
          </details>
        </div>
      </section>
    </main>

    <footer>
      <div class="wrap">
        <span>© 2026 Goreach</span>
        <span class="foot-links">
          <a href="#service">售后条款</a>
          <router-link v-if="isAuthenticated" :to="dashboardPath">进入控制台</router-link>
          <template v-else>
            <router-link to="/login">登录</router-link><router-link to="/register">注册</router-link>
          </template>
        </span>
      </div>
    </footer>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { paymentAPI, type PublicPlan } from '@/api/payment'
import Icon from '@/components/icons/Icon.vue'
import GoreachPlanCard from '@/components/payment/GoreachPlanCard.vue'
import { buildPlanMatrix } from '@/components/payment/planMatrix'
import { FALLBACK_PLANS, toDisplayPlans } from './landingPlans'
import {
  GOREACH_ADVANTAGES as ADVANTAGES,
  GOREACH_AFTER_SALES as SVC,
  GOREACH_COMPARE_INTRO as COMPARE,
  GOREACH_COMPARE_ROWS as COMPARE_ROWS,
  GOREACH_FAQ_TITLE as FAQ_TITLE,
  GOREACH_FAQS as FAQS,
  GOREACH_HOW_INTRO as HOW,
  GOREACH_HOW_STEPS as HOW_STEPS,
  GOREACH_INTRO as INTRO,
  GOREACH_PLAN_CTA,
  GOREACH_POLICY_RISK as POLICY,
  GOREACH_PRICING_INTRO as PRICING,
  GOREACH_WORKBENCH as WORKBENCH,
} from './goreachContent'

const props = withDefaults(
  defineProps<{
    isAuthenticated: boolean
    dashboardPath: string
    /** 后台「站点 Logo」（已经过 sanitizeUrl）；为空时显示内置的简易标记 */
    siteLogo?: string
  }>(),
  { siteLogo: '' },
)

const NAV = [
  { id: 'top', label: '核心利益点' },
  { id: 'pricing', label: '订阅价格' },
  { id: 'service', label: '售后服务' },
  { id: 'risk', label: '方案对比' },
  { id: 'how', label: '使用方式' },
  { id: 'faq', label: '常见问题' },
]

const router = useRouter()
const rootEl = ref<HTMLElement | null>(null)

// 在售套餐读取失败或为空时，使用内置的 8 个约定套餐（id ≤ 0，不会作为真实套餐 id 下发）
const remotePlans = ref<PublicPlan[]>([])
const matrix = computed(() => buildPlanMatrix(remotePlans.value.length ? remotePlans.value : FALLBACK_PLANS))
const extraPlans = computed(() => toDisplayPlans(matrix.value.unmatched))

onMounted(async () => {
  try {
    const res = await paymentAPI.getPublicPlans()
    remotePlans.value = Array.isArray(res.data) ? res.data : []
  } catch {
    remotePlans.value = []
  }
  // 带锚点直接打开（如待审核页的「查看套餐」→ /home#pricing）时，内容渲染后再滚过去
  if (window.location.hash === '#pricing') {
    await nextTick()
    document.getElementById('pricing')?.scrollIntoView({ block: 'start' })
  }
})

/** 已登录直达购买页订阅区（带上套餐 id）；访客先注册，注册后回到同一目标 */
function planLink(id: number): string {
  const target = id > 0 ? `/purchase?tab=subscription&plan=${id}` : '/purchase?tab=subscription'
  return props.isAuthenticated ? target : `/register?redirect=${encodeURIComponent(target)}`
}

function onSelectPlan(plan: PublicPlan) {
  void router.push(planLink(plan.id))
}

/**
 * In-page anchors (#pricing, #faq ...) would otherwise change location.hash,
 * which Vue Router (web history) picks up via popstate and then applies the
 * global scrollBehavior ({ top: 0 }), jumping back to the top. Handle them here.
 */
function onAnchorClick(event: MouseEvent) {
  if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
    return
  }
  const anchor = (event.target as Element | null)?.closest?.('a[href^="#"]')
  if (!anchor) return
  event.preventDefault()
  const id = anchor.getAttribute('href')?.slice(1) ?? ''
  const target = id ? document.getElementById(id) : rootEl.value
  if (!target) return
  const reduceMotion =
    typeof window.matchMedia === 'function' && window.matchMedia('(prefers-reduced-motion: reduce)').matches
  target.scrollIntoView({ behavior: reduceMotion ? 'auto' : 'smooth', block: 'start' })
}
</script>

<style scoped>
/* 配色取参考稿「Anthropic 风格：浅色科技简洁」；暗色跟随站点 html.dark */
.goreach {
  --bg: #f6f8f7;
  --p: #ffffff;
  --p2: #f1f6f4;
  --bd: #e3eae6;
  --bd2: #ccd9d2;
  --tx: #1b211e;
  --mu: #5d6a64;
  --a: #e2652a;
  --g: #0e8a6d;
  --w: #b8791f;
  --r: #c1493a;
  --s1: #e9f5f1;
  --s2: #eef7f3;
  --bar: rgba(255, 255, 255, 0.86);
  --intro-bg: linear-gradient(128deg, #e2f3ee 0%, #eef8f5 38%, #ffffff 100%);
  --intro-bd: #d8e9e2;
  --intag-bg: #d8f0e8;
  --intag-tx: #0d7a60;
  --intag-bd: #c3e6da;

  color-scheme: light;
  min-height: 100vh;
  background: var(--bg);
  color: var(--tx);
  font: 15px/1.7 -apple-system, BlinkMacSystemFont, 'Segoe UI', Inter, 'PingFang SC', 'Microsoft YaHei', sans-serif;
  letter-spacing: 0.005em;
  -webkit-font-smoothing: antialiased;
}
:global(html.dark .goreach) {
  --bg: #0d1117;
  --p: #161e2a;
  --p2: #1c2635;
  --bd: #273245;
  --bd2: #3a4a62;
  --tx: #e9eef6;
  --mu: #98a6ba;
  --a: #f08a4b;
  --g: #4fd1b0;
  --w: #e8c07a;
  --r: #ef9a9a;
  --s1: #1c2540;
  --s2: #12302a;
  --bar: rgba(22, 30, 42, 0.9);
  --intro-bg: linear-gradient(128deg, #122a26, #16202b 60%, #161e2a);
  --intro-bd: #273245;
  --intag-bg: #173b33;
  --intag-tx: #6fdcbc;
  --intag-bd: #245246;
  color-scheme: dark;
}
.goreach *,
.goreach *::before,
.goreach *::after {
  box-sizing: border-box;
}
a {
  color: inherit;
  text-decoration: none;
}
h1,
h2,
h3,
p,
ul,
ol {
  margin: 0;
}
ul,
ol {
  padding: 0;
  list-style: none;
}
:focus-visible {
  outline: 2px solid var(--a);
  outline-offset: 3px;
  border-radius: 6px;
}
.wrap {
  max-width: 1080px;
  margin: auto;
  padding: 0 24px;
}

/* ---- 顶栏 ---- */
.nav {
  position: sticky;
  top: 0;
  z-index: 60;
  background: var(--bar);
  backdrop-filter: blur(12px);
  border-bottom: 1px solid var(--bd);
}
.nav .wrap {
  height: 62px;
  display: flex;
  align-items: center;
  gap: 24px;
}
.brand {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 17px;
  font-weight: 600;
}
.brand-logo {
  height: 24px;
  width: auto;
  max-width: 120px;
  object-fit: contain;
}
.brand-mark {
  width: 22px;
  height: 22px;
  border-radius: 6px;
  background: var(--a);
}
.nav-links {
  margin-left: auto;
  display: flex;
  gap: 24px;
  color: var(--mu);
  font-size: 13px;
}
.nav-links a:hover {
  color: var(--tx);
}
.nav-auth {
  display: flex;
  gap: 8px;
}
.gr-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--bd2);
  background: var(--p);
  color: var(--tx);
  border-radius: 8px;
  padding: 7px 13px;
  font-size: 13px;
  cursor: pointer;
  white-space: nowrap;
}
.gr-btn:hover {
  border-color: var(--a);
  color: var(--a);
}
.gr-btn-primary {
  background: var(--a);
  border-color: var(--a);
  color: #fff;
  font-weight: 600;
}
.gr-btn-primary:hover {
  opacity: 0.9;
  color: #fff;
}
.gr-btn-sm {
  padding: 5px 12px;
  font-size: 12.5px;
}

/* ---- 板块通用 ---- */
section {
  padding: 76px 0;
  border-bottom: 1px solid var(--bd);
  scroll-margin-top: 62px;
}
.k {
  color: var(--g);
  font-size: 11.5px;
  font-weight: 600;
  letter-spacing: 0.1em;
  margin-bottom: 14px;
}
.k b {
  display: inline-flex;
  width: 20px;
  height: 20px;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--bd2);
  border-radius: 5px;
  margin-right: 8px;
  font-weight: 400;
}
h2 {
  font-size: clamp(26px, 3.2vw, 32px);
  font-weight: 650;
  margin: 0 0 12px;
  letter-spacing: -0.025em;
  line-height: 1.3;
}
.sub {
  color: var(--mu);
  font-size: 14.5px;
  line-height: 1.8;
  max-width: 760px;
  margin: 0 0 32px;
}

/* ---- 01 核心利益点 ---- */
.intro-sec {
  padding: 48px 0 74px;
  border-bottom: none;
}
.intro {
  background: var(--intro-bg);
  border: 1px solid var(--intro-bd);
  border-radius: 20px;
  padding: 40px 44px 6px;
  box-shadow: 0 1px 3px rgba(20, 60, 45, 0.04);
}
.intag {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  background: var(--intag-bg);
  color: var(--intag-tx);
  border: 1px solid var(--intag-bd);
  border-radius: 99px;
  padding: 5px 13px;
  font-size: 12px;
  font-weight: 600;
  margin-bottom: 22px;
}
.intag i {
  width: 13px;
  height: 13px;
  border: 1.6px solid currentColor;
  border-radius: 50%;
  display: inline-block;
  position: relative;
}
.intag i::after {
  content: '';
  position: absolute;
  left: 2.5px;
  top: -4px;
  width: 4px;
  height: 4px;
  background: currentColor;
  border-radius: 50%;
}
.intro h1 {
  font-size: clamp(25px, 3.1vw, 33px);
  font-weight: 700;
  line-height: 1.4;
  letter-spacing: -0.02em;
  margin: 0 0 12px;
}
.intro-sub {
  color: var(--mu);
  font-size: 14px;
  line-height: 1.8;
  max-width: 900px;
}
.iig {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  margin-top: 34px;
  border-top: 1px dashed var(--bd2);
}
.ii {
  padding: 24px 20px 24px 0;
  border-bottom: 1px dashed var(--bd2);
}
.ii:not(:nth-child(3n)) {
  border-right: 1px dashed var(--bd2);
  padding-right: 24px;
}
.ii:not(:nth-child(3n + 1)) {
  padding-left: 24px;
}
.ii:nth-last-child(-n + 3) {
  border-bottom: none;
}
.ii-ic {
  display: block;
  color: var(--g);
  margin-bottom: 12px;
}
.ii h3 {
  font-size: 14.5px;
  font-weight: 650;
  margin: 0 0 6px;
  letter-spacing: -0.01em;
}
.ii p {
  color: var(--mu);
  font-size: 12.5px;
  line-height: 1.75;
}

/* ---- 02 订阅价格 ---- */
.plan-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 20px;
  align-items: start;
}
.extra-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: 20px;
  margin-top: 20px;
}
.plan-extra {
  display: flex;
  flex-direction: column;
  background: var(--p);
  border: 1px solid var(--bd);
  border-top: 3px solid var(--bd2);
  border-radius: 14px;
  padding: 22px 24px;
}
.plan-extra h3 {
  font-size: 18px;
  font-weight: 700;
  letter-spacing: -0.02em;
}
.extra-desc {
  color: var(--mu);
  font-size: 12.5px;
  margin-top: 4px;
}
.extra-pr {
  display: flex;
  align-items: baseline;
  gap: 5px;
  flex-wrap: wrap;
  margin-top: 14px;
}
.extra-pr .cur,
.extra-pr .per,
.extra-pr .usd {
  font-size: 12.5px;
  color: var(--mu);
}
.extra-pr .num {
  font-size: 30px;
  font-weight: 700;
  color: var(--a);
  letter-spacing: -0.03em;
  line-height: 1.1;
}
.extra-pr .usd {
  margin-left: auto;
}
.was {
  color: var(--mu);
  font-size: 12px;
  text-decoration: line-through;
  margin-top: 2px;
}
.plan-extra ul {
  flex: 1;
  margin: 14px 0;
  padding-top: 12px;
  border-top: 1px dashed var(--bd);
}
.plan-extra li,
.svc-rules li {
  display: flex;
  gap: 10px;
  color: var(--mu);
  font-size: 12.5px;
  line-height: 1.6;
  margin-bottom: 6px;
}
.plan-extra li::before,
.svc-rules li::before {
  content: '';
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--g);
  flex: none;
  margin-top: 7px;
}
.extra-cta {
  width: 100%;
  padding: 10px;
}
.foot {
  color: var(--mu);
  font-size: 12.5px;
  margin-top: 22px;
  text-align: center;
}

/* ---- 03 售后服务 ---- */
.svc-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 16px;
}
.svc-box {
  border: 1px solid var(--bd);
  background: var(--p);
  border-radius: 14px;
  padding: 20px 22px;
}
.svc-box h3 {
  margin: 0 0 8px;
  font-size: 15px;
  font-weight: 600;
  display: flex;
  align-items: center;
  gap: 8px;
}
.svc-box .ico {
  color: var(--w);
}
.svc-box p {
  color: var(--mu);
  font-size: 13px;
  line-height: 1.75;
}
.svc-wide {
  margin-top: 16px;
}
.svc-formula {
  display: block;
  margin-top: 10px;
  background: var(--p2);
  border-radius: 8px;
  padding: 9px 12px;
  color: var(--g);
  font-size: 12.5px;
  line-height: 1.6;
}
.svc-callout {
  margin-top: 16px;
  border: 1px solid var(--bd2);
  background: var(--s1);
  border-radius: 14px;
  padding: 16px 20px;
  text-align: center;
  font-size: 13.5px;
  line-height: 1.8;
}
.svc-example {
  margin-top: 16px;
  border: 1px solid var(--bd);
  background: var(--p);
  border-radius: 14px;
  padding: 20px 22px;
  display: grid;
  grid-template-columns: 1fr auto;
  gap: 18px;
  align-items: center;
}
.svc-example h3 {
  font-size: 14px;
  margin: 0 0 10px;
  font-weight: 600;
}
.svc-example p {
  color: var(--mu);
  font-size: 12.5px;
  line-height: 1.9;
}
.svc-eg-num {
  text-align: right;
  white-space: nowrap;
}
.svc-eg-num div {
  font-size: 13px;
  color: var(--mu);
  margin-bottom: 8px;
}
.svc-eg-num b {
  font-size: 22px;
  color: var(--w);
  font-weight: 600;
  margin-left: 6px;
}
.svc-rules {
  margin-top: 16px;
  border-left: 3px solid var(--r);
  background: var(--p);
  border-radius: 12px;
  padding: 18px 22px;
}
.svc-rules h3 {
  font-size: 14px;
  margin: 0 0 10px;
  font-weight: 600;
}
.svc-foot {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 16px;
  margin-top: 16px;
}
.svc-foot div {
  border: 1px solid var(--bd);
  background: var(--p);
  border-radius: 10px;
  padding: 12px 16px;
  color: var(--mu);
  font-size: 12px;
}

/* ---- 04 方案对比 ---- */
.warn {
  background: var(--p);
  border: 1px solid var(--bd);
  border-left: 3px solid var(--r);
  border-radius: 12px;
  padding: 20px 24px;
  margin-bottom: 26px;
}
.warn h3 {
  margin: 0 0 6px;
  font-size: 15px;
  font-weight: 600;
}
.warn p {
  color: var(--mu);
  font-size: 13.5px;
}
.tw {
  overflow-x: auto;
  border: 1px solid var(--bd);
  border-radius: 14px;
  background: var(--p);
}
.compare {
  width: 100%;
  border-collapse: collapse;
  min-width: 720px;
}
.compare th,
.compare td {
  padding: 14px 18px;
  text-align: left;
  font-size: 13.5px;
  border-bottom: 1px solid var(--bd);
  vertical-align: top;
}
.compare thead th {
  color: var(--mu);
  font-size: 12px;
  font-weight: 500;
  background: var(--p2);
}
.compare tbody th {
  font-weight: 600;
  width: 25%;
}
.compare td {
  color: var(--mu);
}
.compare td:last-child,
.compare th:last-child {
  color: var(--g);
  background: var(--s2);
}
.compare tbody tr:last-child > * {
  border-bottom: none;
}

/* ---- 05 使用方式 ---- */
.steps {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 16px;
}
.step {
  background: var(--p);
  border: 1px solid var(--bd);
  border-radius: 14px;
  padding: 24px;
  box-shadow: 0 1px 2px rgba(20, 40, 30, 0.03);
}
.sn {
  display: inline-flex;
  width: 28px;
  height: 28px;
  align-items: center;
  justify-content: center;
  border-radius: 8px;
  background: var(--s1);
  color: var(--a);
  font-size: 13px;
  margin-bottom: 14px;
}
.step h3 {
  font-size: 14.5px;
  font-weight: 600;
  margin: 0 0 8px;
  line-height: 1.45;
}
.step p {
  color: var(--mu);
  font-size: 12.5px;
}
.bridge {
  margin-top: 34px;
  border: 1px solid var(--bd);
  border-radius: 16px;
  background: var(--p);
  padding: 26px 24px;
}
.bridge h3 {
  margin: 0 0 6px;
  font-size: 16px;
  font-weight: 600;
}
.bdesc {
  color: var(--mu);
  font-size: 13px;
  margin: 0 0 22px;
  max-width: 660px;
}
.flow {
  display: grid;
  grid-template-columns: 1fr auto 1.9fr;
  gap: 6px;
  align-items: center;
}
.fcard {
  border: 1px solid var(--bd2);
  border-radius: 14px;
  background: var(--s1);
  padding: 18px 16px;
  text-align: center;
}
.fic {
  width: 40px;
  height: 40px;
  border-radius: 11px;
  margin: 0 auto 10px;
  display: grid;
  place-items: center;
  font-weight: 700;
  font-size: 16px;
  background: var(--a);
  color: #fff;
}
.ft {
  font-weight: 600;
  font-size: 14.5px;
}
.fd {
  color: var(--mu);
  font-size: 11.5px;
  line-height: 1.5;
  margin-top: 4px;
}
.fb {
  display: inline-block;
  margin-top: 10px;
  font-size: 11px;
  color: var(--g);
  background: var(--s2);
  border-radius: 99px;
  padding: 2px 9px;
}
.fmid {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  padding: 0 16px;
}
.fmid i {
  display: block;
  width: 56px;
  height: 2px;
  background: var(--bd2);
  position: relative;
}
.fmid i::after {
  content: '';
  position: absolute;
  right: -2px;
  top: -4px;
  border: 5px solid transparent;
  border-left-color: var(--bd2);
}
.fmid span {
  font-size: 11.5px;
  color: var(--g);
  white-space: nowrap;
}
.fapps {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
}
.fapp {
  display: flex;
  align-items: center;
  gap: 10px;
  border: 1px solid var(--bd);
  border-radius: 12px;
  background: var(--bg);
  padding: 10px 12px;
}
.fapp b {
  display: block;
  font-size: 12.5px;
  font-weight: 600;
  line-height: 1.35;
}
.fapp em {
  display: block;
  font-style: normal;
  font-size: 11px;
  color: var(--mu);
  line-height: 1.4;
  margin-top: 1px;
}
.ai {
  width: 32px;
  height: 32px;
  border-radius: 9px;
  flex: none;
  display: grid;
  place-items: center;
  font-size: 13px;
  font-weight: 700;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}
.ai-ps {
  background: #0c2d48;
  color: #7fd4ff;
}
.ai-cc {
  background: #d97757;
  color: #fff;
}
.ai-sw {
  background: #2b3a55;
  color: #9fb4ff;
}
.ai-wb {
  background: linear-gradient(135deg, #2aa8ff, #00d6b2);
  color: #04202c;
}
.fnote {
  color: var(--mu);
  font-size: 11px;
  margin: 18px 0 0;
  opacity: 0.8;
}

/* ---- 06 常见问题 ---- */
#faq {
  border-bottom: none;
}
.faq-wrap {
  border: 1px solid var(--bd);
  border-radius: 16px;
  background: var(--p);
  padding: 24px 34px 10px;
  box-shadow: 0 1px 3px rgba(20, 40, 30, 0.03);
}
.faq-wrap h2 {
  font-size: 19px;
  font-weight: 700;
  margin: 0 0 6px;
}
details {
  position: relative;
  border-bottom: 1px solid var(--bd);
}
details:last-child {
  border-bottom: none;
}
summary {
  list-style: none;
  cursor: pointer;
  padding: 17px 30px 15px 0;
  font-size: 14.5px;
  font-weight: 600;
}
summary::-webkit-details-marker {
  display: none;
}
summary::after {
  content: '\2304';
  position: absolute;
  right: 2px;
  top: 15px;
  color: var(--mu);
  font-size: 16px;
}
details[open] summary::after {
  content: '\2303';
}
.ans {
  padding: 0 0 18px;
  color: var(--mu);
  font-size: 13px;
  line-height: 1.8;
}

/* ---- 页脚 ---- */
footer {
  padding: 36px 0 52px;
  border-top: 1px solid var(--bd);
  color: var(--mu);
  font-size: 12.5px;
}
footer .wrap {
  display: flex;
  justify-content: space-between;
  gap: 20px;
  flex-wrap: wrap;
}
.foot-links {
  display: flex;
  gap: 16px;
}
.foot-links a:hover {
  color: var(--tx);
}

@media (max-width: 860px) {
  .nav-links {
    display: none;
  }
  .nav-auth {
    margin-left: auto;
  }
  section {
    padding: 54px 0;
  }
  .plan-grid,
  .svc-grid,
  .svc-foot,
  .svc-example,
  .flow {
    grid-template-columns: 1fr;
  }
  .svc-eg-num {
    text-align: left;
  }
  .steps {
    grid-template-columns: repeat(2, 1fr);
  }
  .fmid {
    flex-direction: row;
    padding: 12px 0;
  }
  .fmid i {
    width: 40px;
  }
  .iig {
    grid-template-columns: repeat(2, 1fr);
  }
  .ii,
  .ii:not(:nth-child(3n)),
  .ii:not(:nth-child(3n + 1)),
  .ii:nth-last-child(-n + 3) {
    border-right: none;
    border-bottom: 1px dashed var(--bd2);
    padding: 22px 0;
  }
  .ii:nth-child(odd) {
    padding-right: 20px;
    border-right: 1px dashed var(--bd2);
  }
  .ii:nth-child(even) {
    padding-left: 20px;
  }
  .ii:nth-last-child(-n + 2) {
    border-bottom: none;
  }
}
@media (max-width: 520px) {
  .intro {
    padding: 28px 24px 4px;
  }
  .iig,
  .steps,
  .fapps {
    grid-template-columns: 1fr;
  }
  .ii,
  .ii:nth-child(odd),
  .ii:nth-child(even) {
    padding: 20px 0;
    border-right: none;
  }
  .ii:nth-last-child(-n + 2) {
    border-bottom: 1px dashed var(--bd2);
  }
  .ii:last-child {
    border-bottom: none;
  }
  .faq-wrap {
    padding: 20px 20px 8px;
  }
}
</style>
