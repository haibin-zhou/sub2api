import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, shallowMount } from '@vue/test-utils'
import PaymentView from '../PaymentView.vue'
import { saveWechatResumeCoupons, takeWechatResumeCoupons, WECHAT_RESUME_COUPONS_STORAGE_KEY } from '../paymentWechatResume'
import { PAYMENT_RECOVERY_STORAGE_KEY } from '@/components/payment/paymentFlow'
import { formatPaymentAmount } from '@/components/payment/currency'
import AmountInput from '@/components/payment/AmountInput.vue'
import PaymentMethodSelector, { type PaymentMethodOption } from '@/components/payment/PaymentMethodSelector.vue'
import PaymentStatusPanel from '@/components/payment/PaymentStatusPanel.vue'
import SubscriptionPlanCard from '@/components/payment/SubscriptionPlanCard.vue'
import GoreachPlanCard from '@/components/payment/GoreachPlanCard.vue'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import type { CheckoutInfoResponse, MethodLimit, SubscriptionPlan } from '@/types/payment'

const routeState = vi.hoisted(() => ({
  path: '/purchase',
  query: {} as Record<string, unknown>,
}))

const routerReplace = vi.hoisted(() => vi.fn())
const routerPush = vi.hoisted(() => vi.fn())
const routerResolve = vi.hoisted(() => vi.fn(() => ({ href: '/payment/stripe?mock=1' })))
const createOrder = vi.hoisted(() => vi.fn())
const refreshUser = vi.hoisted(() => vi.fn())
const fetchActiveSubscriptions = vi.hoisted(() => vi.fn().mockResolvedValue(undefined))
const showError = vi.hoisted(() => vi.fn())
const showInfo = vi.hoisted(() => vi.fn())
const showWarning = vi.hoisted(() => vi.fn())
const getCheckoutInfo = vi.hoisted(() => vi.fn())
const quoteSubscription = vi.hoisted(() => vi.fn())
const cancelOrder = vi.hoisted(() => vi.fn())
const listAvailableCoupons = vi.hoisted(() => vi.fn().mockResolvedValue({ items: [], max_coupons_per_order: 3 }))
const bridgeInvoke = vi.hoisted(() => vi.fn())
const translate = vi.hoisted(() => vi.fn((key: string) => key))
const authState = vi.hoisted(() => ({ balance: 0 }))
// Public settings live in a reactive holder so tests can flip feature flags after mount
// and exercise the watchers that react to them.
const appStoreState = vi.hoisted(() => ({
  setPublicSettings: (_value: Record<string, unknown> | undefined) => {},
}))

vi.mock('vue-router', async () => {
  const actual = await vi.importActual<typeof import('vue-router')>('vue-router')
  return {
    ...actual,
    useRoute: () => routeState,
    useRouter: () => ({
      replace: routerReplace,
      push: routerPush,
      resolve: routerResolve,
    }),
  }
})

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: translate,
    }),
  }
})

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    user: {
      username: 'demo-user',
      get balance() {
        return authState.balance
      },
    },
    refreshUser,
  }),
}))

vi.mock('@/stores/payment', () => ({
  usePaymentStore: () => ({
    createOrder,
  }),
}))

const subscriptionState = vi.hoisted(() => ({ activeSubscriptions: [] as unknown[] }))

vi.mock('@/stores/subscriptions', () => ({
  useSubscriptionStore: () => ({
    get activeSubscriptions() {
      return subscriptionState.activeSubscriptions
    },
    fetchActiveSubscriptions,
  }),
}))

vi.mock('@/stores', async () => {
  const { reactive } = await import('vue')
  const state = reactive({ cachedPublicSettings: undefined as Record<string, unknown> | undefined })
  appStoreState.setPublicSettings = (value) => {
    state.cachedPublicSettings = value
  }
  return {
    useAppStore: () => ({
      showError,
      showInfo,
      showWarning,
      get cachedPublicSettings() {
        return state.cachedPublicSettings
      },
    }),
  }
})

vi.mock('@/stores/app', async () => {
  const { useAppStore } = await import('@/stores')
  return { useAppStore }
})

vi.mock('@/api/payment', () => ({
  paymentAPI: {
    getCheckoutInfo,
    quoteSubscription,
    cancelOrder,
  },
}))

vi.mock('@/api/referral', () => ({
  referralAPI: { listAvailableCoupons },
  default: { listAvailableCoupons },
}))

vi.mock('@/utils/device', () => ({
  isMobileDevice: () => true,
}))

function checkoutInfoFixture(overrides: Partial<CheckoutInfoResponse> = {}) {
  const wxpayMethod: MethodLimit = {
    daily_limit: 0,
    daily_used: 0,
    daily_remaining: 0,
    single_min: 0,
    single_max: 0,
    fee_rate: 0,
    available: true,
  }
  const data: CheckoutInfoResponse = {
    methods: {
      wxpay: wxpayMethod,
    },
    global_min: 0,
    global_max: 0,
    plans: [],
    balance_disabled: false,
    balance_recharge_multiplier: 1,
    subscription_usd_to_cny_rate: 0,
    recharge_fee_rate: 0,
    help_text: '',
    help_image_url: '',
    stripe_publishable_key: '',
  }

  return {
    data: { ...data, ...overrides },
  }
}

function checkoutInfoWithPlansFixture(options: {
  checkout?: Partial<CheckoutInfoResponse>
  method?: Partial<MethodLimit>
  plan?: Partial<SubscriptionPlan>
} = {}) {
  const base = checkoutInfoFixture(options.checkout).data
  const plan: SubscriptionPlan = {
    id: 7,
    group_id: 3,
    name: 'Starter',
    description: '',
    price: 128,
    original_price: 0,
    validity_days: 30,
    validity_unit: 'day',
    rate_multiplier: 1,
    daily_limit_usd: null,
    weekly_limit_usd: null,
    monthly_limit_usd: null,
    features: [],
    group_platform: 'openai',
    sort_order: 1,
    for_sale: true,
    group_name: 'OpenAI',
    ...options.plan,
  }

  return {
    data: {
      ...base,
      methods: {
        ...base.methods,
        wxpay: {
          ...base.methods.wxpay,
          ...options.method,
        },
      },
      plans: [plan],
    },
  }
}

function jsapiOrderFixture(resumeToken: string) {
  return {
    order_id: 123,
    amount: 88,
    pay_amount: 88,
    fee_rate: 0,
    expires_at: '2099-01-01T00:10:00.000Z',
    payment_type: 'wxpay',
    out_trade_no: 'sub2_jsapi_123',
    result_type: 'jsapi_ready' as const,
    resume_token: resumeToken,
    jsapi: {
      appId: 'wx123',
      timeStamp: '1712345678',
      nonceStr: 'nonce',
      package: 'prepay_id=wx123',
      signType: 'RSA',
      paySign: 'signed',
    },
  }
}

function oauthOrderFixture() {
  return {
    order_id: 456,
    amount: 128,
    pay_amount: 128,
    fee_rate: 0,
    expires_at: '2099-01-01T00:10:00.000Z',
    payment_type: 'wxpay',
    result_type: 'oauth_required' as const,
    oauth: {
      authorize_url: '/api/v1/auth/oauth/wechat/payment/start?payment_type=wxpay&redirect=%2Fpurchase%3Ffrom%3Dwechat',
      appid: 'wx123',
      scope: 'snsapi_base',
      redirect_url: '/auth/wechat/payment/callback',
    },
  }
}

async function mountSubscriptionConfirm(options: Parameters<typeof checkoutInfoWithPlansFixture>[0] = {}) {
  vi.useRealTimers()
  routeState.path = '/purchase'
  routeState.query = {
    tab: 'subscription',
    group: '3',
  }
  routerReplace.mockReset().mockResolvedValue(undefined)
  routerPush.mockReset().mockResolvedValue(undefined)
  routerResolve.mockClear()
  createOrder.mockReset()
  refreshUser.mockReset()
  fetchActiveSubscriptions.mockReset().mockResolvedValue(undefined)
  showError.mockReset()
  showInfo.mockReset()
  showWarning.mockReset()
  getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoWithPlansFixture(options))
  bridgeInvoke.mockReset()
  window.localStorage.clear()
  ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = undefined

  const wrapper = shallowMount(PaymentView, {
    global: {
      stubs: {
        AppLayout: {
          template: '<div><slot /></div>',
        },
        Teleport: true,
        Transition: false,
      },
    },
  })
  await flushPromises()
  await flushPromises()
  return wrapper
}

async function mountSubscriptionPlanList(planCount: number, extraQuery: Record<string, string> = {}) {
  vi.useRealTimers()
  routeState.path = '/purchase'
  routeState.query = { tab: 'subscription', ...extraQuery }
  routerReplace.mockReset().mockResolvedValue(undefined)
  routerPush.mockReset().mockResolvedValue(undefined)
  routerResolve.mockClear()
  createOrder.mockReset()
  refreshUser.mockReset()
  fetchActiveSubscriptions.mockReset().mockResolvedValue(undefined)
  showError.mockReset()
  showInfo.mockReset()
  showWarning.mockReset()
  const basePlan = checkoutInfoWithPlansFixture().data.plans[0]
  const plans = Array.from({ length: planCount }, (_, index) => ({
    ...basePlan,
    id: index + 1,
    name: `Plan ${index + 1}`,
  }))
  getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture({ plans }))
  bridgeInvoke.mockReset()
  window.localStorage.clear()
  ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = undefined

  const wrapper = shallowMount(PaymentView, {
    global: {
      stubs: {
        AppLayout: {
          template: '<div><slot /></div>',
        },
        Teleport: true,
        Transition: false,
      },
    },
  })
  await flushPromises()
  await flushPromises()
  return wrapper
}

describe('PaymentView help text', () => {
  beforeEach(() => {
    vi.useRealTimers()
    routeState.path = '/purchase'
    routeState.query = {}
    createOrder.mockReset()
    window.localStorage.clear()
  })

  async function mountHelp(help_text: string, help_image_url = '') {
    getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture({ help_text, help_image_url }))
    const wrapper = shallowMount(PaymentView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    return wrapper
  }

  it('renders headings, emphasis, links, and lists in payment help without starting checkout', async () => {
    const wrapper = await mountHelp('## Recharge help\n\n**Read first**\n\n- [Contact support](https://example.com/help)')
    const help = wrapper.get('.markdown-body')
    expect(help.get('h2').text()).toBe('Recharge help')
    expect(help.get('strong').text()).toBe('Read first')
    expect(help.get('li a').attributes('href')).toBe('https://example.com/help')
    expect(createOrder).not.toHaveBeenCalled()
  })

  it('removes scripts, event handlers, and unsafe URLs from rendered help', async () => {
    const wrapper = await mountHelp([
      '<script>alert(1)</script>',
      '<img src="https://example.com/help.png" onerror="alert(1)">',
      '[Unsafe](javascript:alert%281%29)',
      '[Support](https://example.com/help)',
    ].join('\n\n'))
    const help = wrapper.get('.markdown-body')
    expect(help.find('script').exists()).toBe(false)
    expect(help.get('img').attributes('onerror')).toBeUndefined()
    expect(help.findAll('a').map(link => link.attributes('href'))).toEqual([undefined, 'https://example.com/help'])
  })

  it('keeps plain-text soft line breaks and the separate help image preview', async () => {
    const wrapper = await mountHelp('First line\nSecond line', 'https://example.com/help.png')
    const help = wrapper.get('.markdown-body')
    expect(help.get('p').text()).toBe('First line\nSecond line')
    expect(help.find('br').exists()).toBe(false)
    await wrapper.get('img').trigger('click')
    expect(wrapper.findAll('img')).toHaveLength(2)
    expect(wrapper.findAll('img')[1].attributes('src')).toBe('https://example.com/help.png')
  })

  it('keeps image-only help without an empty Markdown container', async () => {
    const wrapper = await mountHelp('', 'https://example.com/help.png')
    expect(wrapper.find('.markdown-body').exists()).toBe(false)
    expect(wrapper.get('img').attributes('src')).toBe('https://example.com/help.png')
  })
})

describe('PaymentView subscription plan grid', () => {
  it.each([3, 4, 6])('keeps %i plans on the existing mobile/tablet/desktop grid', async (planCount) => {
    const wrapper = await mountSubscriptionPlanList(planCount)
    const cards = wrapper.findAllComponents(SubscriptionPlanCard)

    expect(cards).toHaveLength(planCount)
    expect([...(cards[0].element.parentElement?.classList ?? [])]).toEqual(expect.arrayContaining([
      'grid',
      'grid-cols-1',
      'sm:grid-cols-2',
      'lg:grid-cols-3',
    ]))
  })
})

describe('PaymentView plan deep link (?tab=subscription&plan=<id>)', () => {
  it('preselects the linked plan and skips the plan grid', async () => {
    const wrapper = await mountSubscriptionPlanList(3, { plan: '2' })
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(0)
    expect(wrapper.get('h3').text()).toBe('Plan 2')
  })

  it.each(['999', 'abc', '2x'])('falls back to the plan grid for unknown/invalid plan %s', async (plan) => {
    const wrapper = await mountSubscriptionPlanList(3, { plan })
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(3)
  })
})

describe('PaymentView recharge rate preview', () => {
  it('uses the selected payment method currency in both locale templates', async () => {
    translate.mockClear()
    routeState.path = '/purchase'
    routeState.query = {}
    getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture({
      balance_recharge_multiplier: 0.5,
      methods: {
        stripe: {
          ...checkoutInfoFixture().data.methods.wxpay,
          currency: 'USD',
        },
      },
    }))

    const wrapper = shallowMount(PaymentView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    wrapper.getComponent(AmountInput).vm.$emit('update:modelValue', 10)
    await flushPromises()

    expect(translate).toHaveBeenCalledWith('payment.rechargeRatePreview', {
      currency: 'USD',
      usd: '0.50',
    })
    expect(en.payment.rechargeRatePreview).toBe('Current rate: 1 {currency} = {usd} USD')
    expect(zh.payment.rechargeRatePreview).toBe('当前倍率：1 {currency} = {usd} USD')
  })
})

describe('PaymentView subscription confirmation amounts', () => {
  it('shows converted CNY pay amount using the subscription rate, not the balance multiplier', async () => {
    const wrapper = await mountSubscriptionConfirm({
      checkout: {
        balance_recharge_multiplier: 0.14,
        subscription_usd_to_cny_rate: 7.15,
      },
      method: {
        currency: 'CNY',
      },
      plan: {
        price: 9.99,
        original_price: 12.99,
      },
    })

    const text = wrapper.text()
    const convertedPrice = formatPaymentAmount(71.43, 'CNY')
    const convertedOriginalPrice = formatPaymentAmount(92.88, 'CNY')

    expect(text).toContain(convertedPrice)
    expect(text).toContain(convertedOriginalPrice)
    expect(text).not.toContain(formatPaymentAmount(9.99, 'CNY'))
    // 换算必须使用订阅汇率（×7.15），而不是余额倍率（÷0.14 = 71.36）
    expect(text).not.toContain(formatPaymentAmount(71.36, 'CNY'))
    expect(wrapper.findAll('button').some(button => button.text().includes(convertedPrice))).toBe(true)
  })

  it('keeps plan price when the subscription rate is not configured or payment currency is not CNY', async () => {
    // opt-in 回归锁：即使余额倍率已配置，未配置订阅汇率时 CNY 订阅仍按 price 直付
    const cnyWrapper = await mountSubscriptionConfirm({
      checkout: {
        balance_recharge_multiplier: 0.14,
        subscription_usd_to_cny_rate: 0,
      },
      method: {
        currency: 'CNY',
      },
      plan: {
        price: 7.99,
      },
    })

    expect(cnyWrapper.text()).toContain(formatPaymentAmount(7.99, 'CNY'))
    expect(cnyWrapper.text()).not.toContain(formatPaymentAmount(57.07, 'CNY'))
    expect(cnyWrapper.text()).not.toContain(formatPaymentAmount(57.13, 'CNY'))

    const usdWrapper = await mountSubscriptionConfirm({
      checkout: {
        subscription_usd_to_cny_rate: 7.15,
      },
      method: {
        currency: 'USD',
      },
      plan: {
        price: 7.99,
        original_price: 9.99,
      },
    })

    expect(usdWrapper.text()).toContain(formatPaymentAmount(7.99, 'USD'))
    expect(usdWrapper.text()).toContain(formatPaymentAmount(9.99, 'USD'))
  })

  it('adds fee rate after CNY rate conversion to match backend pay_amount', async () => {
    const wrapper = await mountSubscriptionConfirm({
      checkout: {
        subscription_usd_to_cny_rate: 7.15,
        recharge_fee_rate: 2.5,
      },
      method: {
        currency: 'CNY',
      },
      plan: {
        price: 9.99,
      },
    })

    const text = wrapper.text()
    const convertedPrice = formatPaymentAmount(71.43, 'CNY')
    const fee = formatPaymentAmount(1.79, 'CNY')
    const total = formatPaymentAmount(73.22, 'CNY')

    expect(text).toContain(convertedPrice)
    expect(text).toContain(fee)
    expect(text).toContain(total)
    expect(wrapper.findAll('button').some(button => button.text().includes(total))).toBe(true)
  })
})

describe('PaymentView payment recovery', () => {
  beforeEach(() => {
    vi.useRealTimers()
    routeState.path = '/purchase'
    routeState.query = {}
    routerReplace.mockReset().mockResolvedValue(undefined)
    routerPush.mockReset().mockResolvedValue(undefined)
    routerResolve.mockClear()
    createOrder.mockReset()
    refreshUser.mockReset()
    fetchActiveSubscriptions.mockReset().mockResolvedValue(undefined)
    showError.mockReset()
    showInfo.mockReset()
    showWarning.mockReset()
    bridgeInvoke.mockReset()
    window.localStorage.clear()
    ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = undefined
  })

  it('restores a custom EasyPay method as the selected payment method', async () => {
    getCheckoutInfo.mockResolvedValue(checkoutInfoFixture({
      methods: {
        wxpay: checkoutInfoFixture().data.methods.wxpay,
        ldc: {
          daily_limit: 0,
          daily_used: 0,
          daily_remaining: 0,
          single_min: 0,
          single_max: 0,
          fee_rate: 0,
          available: true,
          display_name: 'LDC Pay',
        },
      },
    }))
    window.localStorage.setItem(PAYMENT_RECOVERY_STORAGE_KEY, JSON.stringify({
      orderId: 888,
      amount: 66,
      qrCode: 'ldc-qr',
      expiresAt: '2099-01-01T00:10:00.000Z',
      paymentType: 'ldc',
      payUrl: 'https://pay.example.com/ldc',
      outTradeNo: 'sub2_ldc_888',
      clientSecret: '',
      intentId: '',
      currency: '',
      countryCode: '',
      paymentEnv: '',
      payAmount: 66,
      orderType: 'balance',
      paymentMode: 'popup',
      resumeToken: '',
      createdAt: Date.now(),
    }))

    const wrapper = shallowMount(PaymentView, {
      global: {
        stubs: {
          AppLayout: {
            template: '<div><slot /></div>',
          },
          PaymentStatusPanel: {
            template: '<button data-test="payment-done" @click="$emit(\'done\')" />',
          },
          PaymentMethodSelector: {
            props: ['selected'],
            template: '<div data-test="method-selector">{{ selected }}</div>',
          },
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()
    await wrapper.find('[data-test="payment-done"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-test="method-selector"]').text()).toBe('ldc')
  })
})

describe('PaymentView WeChat JSAPI flow', () => {
  beforeEach(() => {
    routeState.path = '/purchase'
    routeState.query = {
      wechat_resume: '1',
      wechat_resume_token: 'resume-token-123',
    }
    routerReplace.mockReset().mockResolvedValue(undefined)
    routerPush.mockReset().mockResolvedValue(undefined)
    routerResolve.mockClear()
    createOrder.mockReset()
    refreshUser.mockReset()
    fetchActiveSubscriptions.mockReset().mockResolvedValue(undefined)
    showError.mockReset()
    showInfo.mockReset()
    showWarning.mockReset()
    getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture())
    bridgeInvoke.mockReset()
    window.localStorage.clear()
    ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = {
      invoke: bridgeInvoke,
    }
  })

  it('resets payment state and redirects to /payment/result after JSAPI reports success', async () => {
    createOrder.mockResolvedValue(jsapiOrderFixture('resume-token-123'))
    bridgeInvoke.mockImplementation((_action, _payload, callback) => {
      callback({ err_msg: 'get_brand_wcpay_request:ok' })
    })

    shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()

    expect(routerReplace).toHaveBeenCalledWith({ path: '/purchase', query: {} })
    expect(routerPush).toHaveBeenCalledWith({
      path: '/payment/result',
      query: {
        order_id: '123',
        out_trade_no: 'sub2_jsapi_123',
        resume_token: 'resume-token-123',
      },
    })
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
  })

  it('resets payment state when JSAPI reports cancellation', async () => {
    createOrder.mockResolvedValue(jsapiOrderFixture('resume-token-cancel'))
    bridgeInvoke.mockImplementation((_action, _payload, callback) => {
      callback({ err_msg: 'get_brand_wcpay_request:cancel' })
    })

    shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()

    expect(showInfo).toHaveBeenCalledWith('payment.qr.cancelled')
    expect(routerPush).not.toHaveBeenCalled()
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
  })

  it('clears stale recovery state when JSAPI never becomes available', async () => {
    vi.useFakeTimers()
    createOrder.mockResolvedValue(jsapiOrderFixture('resume-token-missing-bridge'))
    ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = undefined

    const wrapper = shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })

    await flushPromises()
    await vi.advanceTimersByTimeAsync(4000)
    await flushPromises()
    await flushPromises()

    expect(showError).toHaveBeenCalledWith(
      'payment.errors.wechatJsapiUnavailable payment.errors.wechatOpenInWeChatHint',
    )
    expect(routerPush).not.toHaveBeenCalled()
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
    expect(wrapper.html()).not.toContain('payment-status-panel-stub')
  })

  it('clears a stale recovery snapshot before handling wechat resume callback params', async () => {
    createOrder.mockRejectedValueOnce(new Error('resume failed'))
    window.localStorage.setItem(PAYMENT_RECOVERY_STORAGE_KEY, JSON.stringify({
      orderId: 999,
      amount: 66,
      qrCode: 'stale-qr',
      expiresAt: '2099-01-01T00:10:00.000Z',
      paymentType: 'alipay',
      payUrl: 'https://pay.example.com/stale',
      outTradeNo: 'stale-out-trade-no',
      clientSecret: '',
      intentId: '',
      currency: '',
      countryCode: '',
      paymentEnv: '',
      payAmount: 66,
      orderType: 'balance',
      paymentMode: 'popup',
      resumeToken: '',
      createdAt: Date.UTC(2099, 0, 1, 0, 0, 0),
    }))

    shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()

    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({
      wechat_resume_token: 'resume-token-123',
    }))
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
  })

  it('keeps subscription resume context for token-only WeChat callbacks', async () => {
    routeState.query = {
      wechat_resume: '1',
      wechat_resume_token: 'resume-subscription-7',
      payment_type: 'wxpay_direct',
      order_type: 'subscription',
      plan_id: '7',
    }
    getCheckoutInfo.mockResolvedValue(checkoutInfoWithPlansFixture())
    createOrder.mockResolvedValue(oauthOrderFixture())

    const originalLocation = window.location
    const locationState = {
      href: 'http://localhost/purchase',
      origin: 'http://localhost',
    }
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: locationState,
    })

    shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()

    expect(routerReplace).toHaveBeenCalledWith({ path: '/purchase', query: {} })
    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({
      payment_type: 'wxpay',
      order_type: 'subscription',
      plan_id: 7,
      wechat_resume_token: 'resume-subscription-7',
    }))
    expect(locationState.href).toContain('/api/v1/auth/oauth/wechat/payment/start?')
    expect(new URL(locationState.href, 'http://localhost').searchParams.get('redirect')).toBe(
      '/purchase?from=wechat&payment_type=wxpay&order_type=subscription&plan_id=7',
    )

    Object.defineProperty(window, 'location', {
      configurable: true,
      value: originalLocation,
    })
  })

  it('falls back to QR flow when mobile WeChat payment is unavailable', async () => {
    routeState.query = {
      wechat_resume: '1',
      wechat_resume_token: 'resume-token-h5',
      payment_type: 'wxpay_direct',
    }
    createOrder
      .mockRejectedValueOnce({ reason: 'WECHAT_H5_NOT_AUTHORIZED' })
      .mockResolvedValueOnce({
        order_id: 778,
        amount: 88,
        pay_amount: 88,
        fee_rate: 0,
        expires_at: '2099-01-01T00:10:00.000Z',
        payment_type: 'wxpay',
        qr_code: 'weixin://wxpay/bizpayurl?pr=fallback-native',
        out_trade_no: 'sub2_qr_778',
      })

    shallowMount(PaymentView, {
      global: {
        stubs: {
          Teleport: true,
          Transition: false,
        },
      },
    })
    await flushPromises()
    await flushPromises()

    expect(createOrder).toHaveBeenNthCalledWith(1, expect.objectContaining({
      payment_type: 'wxpay',
      is_mobile: true,
      wechat_resume_token: 'resume-token-h5',
    }))
    expect(createOrder).toHaveBeenNthCalledWith(2, expect.objectContaining({
      payment_type: 'wxpay',
      is_mobile: false,
      payment_source: 'hosted_redirect',
    }))
    expect(showWarning).toHaveBeenCalledWith('payment.errors.mobilePaymentFallbackToQr')
    expect(showError).not.toHaveBeenCalled()
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toContain('weixin://wxpay/bizpayurl?pr=fallback-native')
  })
})

describe('PaymentView WeChat JSAPI with coupons', () => {
  const discountedJsapiOrder = () => ({ ...jsapiOrderFixture('resume-token-coupon'), amount: 350, pay_amount: 236.19, discount_amount: 117.3, currency: 'HKD' })
  const qrOrder = { order_id: 779, amount: 350, pay_amount: 236.19, fee_rate: 0, expires_at: '2099-01-01T00:10:00.000Z',
    payment_type: 'wxpay', qr_code: 'weixin://wxpay/bizpayurl?pr=fallback-coupon', out_trade_no: 'sub2_qr_779' }

  const mountResume = async () => {
    shallowMount(PaymentView, { global: { stubs: { Teleport: true, Transition: false } } })
    await flushPromises()
    await flushPromises()
    await flushPromises()
  }

  beforeEach(() => {
    routeState.path = '/purchase'
    routeState.query = { wechat_resume: '1', wechat_resume_token: 'resume-token-coupon', order_type: 'subscription', plan_id: '7' }
    routerReplace.mockReset().mockResolvedValue(undefined)
    routerPush.mockReset().mockResolvedValue(undefined)
    routerResolve.mockClear()
    createOrder.mockReset()
    cancelOrder.mockReset().mockResolvedValue({ data: { status: 'CANCELLED' } })
    showError.mockReset()
    showInfo.mockReset()
    showWarning.mockReset()
    getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoWithPlansFixture({ plan: { id: 7, price: 350 } }))
    bridgeInvoke.mockReset()
    window.localStorage.clear()
    window.sessionStorage.clear()
    ;(window as Window & { WeixinJSBridge?: { invoke: typeof bridgeInvoke } }).WeixinJSBridge = { invoke: bridgeInvoke }
  })

  afterEach(() => {
    window.sessionStorage.clear()
  })

  it('cancels the discounted order when the user cancels JSAPI so the coupons are released', async () => {
    createOrder.mockResolvedValue(discountedJsapiOrder())
    bridgeInvoke.mockImplementation((_a, _p, cb) => cb({ err_msg: 'get_brand_wcpay_request:cancel' }))
    await mountResume()
    expect(cancelOrder).toHaveBeenCalledWith(123)
    expect(showInfo).toHaveBeenCalledWith('payment.qr.cancelled')
  })

  it('does not cancel an order without coupons on JSAPI cancel', async () => {
    createOrder.mockResolvedValue(jsapiOrderFixture('resume-token-coupon'))
    bridgeInvoke.mockImplementation((_a, _p, cb) => cb({ err_msg: 'get_brand_wcpay_request:cancel' }))
    await mountResume()
    expect(cancelOrder).not.toHaveBeenCalled()
  })

  it('on JSAPI failure cancels first, then falls back to QR with the same coupons', async () => {
    saveWechatResumeCoupons(window.sessionStorage, 7, [11, 12])
    createOrder.mockResolvedValueOnce(discountedJsapiOrder()).mockResolvedValueOnce(qrOrder)
    bridgeInvoke.mockImplementation((_a, _p, cb) => cb({ err_msg: 'get_brand_wcpay_request:fail' }))
    await mountResume()
    expect(cancelOrder).toHaveBeenCalledWith(123)
    expect(cancelOrder.mock.invocationCallOrder[0]).toBeLessThan(createOrder.mock.invocationCallOrder[1])
    expect(createOrder).toHaveBeenNthCalledWith(2, expect.objectContaining({ is_mobile: false, plan_id: 7, coupon_ids: [11, 12] }))
    expect(showWarning).toHaveBeenCalledWith('payment.errors.mobilePaymentFallbackToQr')
    expect(showWarning).not.toHaveBeenCalledWith('referral.purchase.fallbackWithoutCoupons')
    expect(window.sessionStorage.getItem(WECHAT_RESUME_COUPONS_STORAGE_KEY)).toBeNull()
  })

  it('when cancel fails, falls back to QR without coupons and explains', async () => {
    saveWechatResumeCoupons(window.sessionStorage, 7, [11, 12])
    cancelOrder.mockRejectedValue({ reason: 'CANCEL_RATE_LIMITED' })
    createOrder.mockResolvedValueOnce(discountedJsapiOrder()).mockResolvedValueOnce(qrOrder)
    bridgeInvoke.mockImplementation((_a, _p, cb) => cb({ err_msg: 'get_brand_wcpay_request:fail' }))
    await mountResume()
    expect(cancelOrder).toHaveBeenCalledWith(123)
    expect(createOrder).toHaveBeenNthCalledWith(2, expect.not.objectContaining({ coupon_ids: expect.anything() }))
    expect(showWarning).toHaveBeenCalledWith('referral.purchase.fallbackWithoutCoupons')
  })

  it('when the bridge throws, cancels and retries without coupons if the coupons are still held', async () => {
    saveWechatResumeCoupons(window.sessionStorage, 7, [11])
    createOrder
      .mockResolvedValueOnce(discountedJsapiOrder())
      .mockRejectedValueOnce({ reason: 'COUPON_INVALID', message: 'coupon has been used or expired' })
      .mockResolvedValueOnce(qrOrder)
    bridgeInvoke.mockImplementation(() => { throw { reason: 'WECHAT_JSAPI_FAILED', message: 'bridge error' } })
    await mountResume()
    expect(cancelOrder).toHaveBeenCalledWith(123)
    expect(createOrder).toHaveBeenNthCalledWith(2, expect.objectContaining({ coupon_ids: [11] }))
    expect(createOrder).toHaveBeenNthCalledWith(3, expect.not.objectContaining({ coupon_ids: expect.anything() }))
    expect(showWarning).toHaveBeenCalledWith('referral.purchase.fallbackWithoutCoupons')
  })
})

describe('PaymentView subscription feature flag', () => {
  afterEach(() => {
    appStoreState.setPublicSettings(undefined)
  })

  function tabLabels(wrapper: Awaited<ReturnType<typeof mountSubscriptionPlanList>>) {
    return wrapper
      .findAll('button')
      .map((button) => button.text())
      .filter((text) => text === 'payment.tabTopUp' || text === 'payment.tabSubscribe')
  }

  it('keeps the top-up / subscribe switcher when subscription_enabled is absent (opt-out default)', async () => {
    const wrapper = await mountSubscriptionPlanList(2)

    expect(tabLabels(wrapper)).toEqual(['payment.tabTopUp', 'payment.tabSubscribe'])
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(2)
  })

  it('drops the subscribe tab, hides the switcher and ignores ?tab=subscription when subscriptions are disabled', async () => {
    appStoreState.setPublicSettings({ subscription_enabled: false })
    const wrapper = await mountSubscriptionPlanList(2)

    expect(tabLabels(wrapper)).toEqual([])
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(0)
    expect(wrapper.text()).toContain('payment.rechargeAccount')
  })

  it('shows an unavailable notice instead of a doomed top-up form when balance recharge is disabled too', async () => {
    appStoreState.setPublicSettings({ subscription_enabled: false })
    const wrapper = await mountSubscriptionConfirm({ checkout: { balance_disabled: true } })

    expect(tabLabels(wrapper)).toEqual([])
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(0)
    expect(wrapper.text()).not.toContain('payment.confirmSubscription')
    expect(wrapper.text()).not.toContain('payment.rechargeAccount')
    expect(wrapper.text()).toContain('payment.billingUnavailable')
    wrapper.unmount()
  })

  it('falls back from the subscribe tab to top-up when the flag flips off after mount', async () => {
    const wrapper = await mountSubscriptionPlanList(2)
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(2)

    appStoreState.setPublicSettings({ subscription_enabled: false })
    await flushPromises()

    expect(tabLabels(wrapper)).toEqual([])
    expect(wrapper.findAllComponents(SubscriptionPlanCard)).toHaveLength(0)
    expect(wrapper.text()).toContain('payment.rechargeAccount')
    wrapper.unmount()
  })

  it('enters the subscribe tab when a subscription-only site turns subscriptions back on', async () => {
    appStoreState.setPublicSettings({ subscription_enabled: false })
    const wrapper = await mountSubscriptionConfirm({ checkout: { balance_disabled: true } })
    expect(wrapper.text()).toContain('payment.billingUnavailable')

    appStoreState.setPublicSettings({ subscription_enabled: true })
    await flushPromises()

    expect(wrapper.text()).not.toContain('payment.billingUnavailable')
    expect(wrapper.text()).not.toContain('payment.rechargeAccount')
    expect(wrapper.findAllComponents(SubscriptionPlanCard).length).toBeGreaterThan(0)
    wrapper.unmount()
  })
})

describe('PaymentView Goreach seat renewal', () => {
  const seat = {
    subscription_id: 101, group_id: 11, plan_group_id: 5, plan_id: 1, last_plan_id: 0,
    expired: false, provisioning: false, expires_at: '2099-01-10T00:00:00Z',
  }
  const warrantyPlan = { id: 3, group_id: 5, name: 'Standard 质保', group_name: 'Standard', price: 499 }

  async function mountSeatView(extraQuery: Record<string, string> = {}, renewalSeats: unknown[] = [seat], extraPlans: Array<Partial<SubscriptionPlan>> = []) {
    vi.useRealTimers()
    routeState.path = '/purchase'
    routeState.query = { tab: 'subscription', ...extraQuery }
    routerReplace.mockReset().mockResolvedValue(undefined)
    createOrder.mockReset().mockResolvedValue({ order_id: 1, status: 'pending', pay_url: 'https://pay.example/x', payment_type: 'alipay' })
    fetchActiveSubscriptions.mockReset().mockResolvedValue(undefined)
    const base = checkoutInfoWithPlansFixture().data.plans[0]
    const plans = [
      { ...base, id: 1, group_id: 5, name: 'Standard', group_name: 'Standard', group_platform: 'anthropic' },
      { ...base, id: 2, group_id: 6, name: 'Premium', group_name: 'Premium', group_platform: 'anthropic' },
      ...extraPlans.map((p) => ({ ...base, group_platform: 'anthropic', ...p })),
    ]
    getCheckoutInfo.mockReset().mockResolvedValue(checkoutInfoFixture({ plans, renewal_seats: renewalSeats }))
    window.localStorage.clear()
    const wrapper = shallowMount(PaymentView, {
      global: { stubs: { AppLayout: { template: '<div><slot /></div>' }, Teleport: true, Transition: false } },
    })
    await flushPromises()
    await flushPromises()
    return wrapper
  }

  afterEach(() => {
    subscriptionState.activeSubscriptions = []
  })

  it('lists seats and marks the matching tier plan card as renewal', async () => {
    const wrapper = await mountSeatView()
    expect(wrapper.get('[data-testid="my-seats"]').text()).toContain('Standard')
    const cards = wrapper.findAllComponents(GoreachPlanCard)
    expect(cards.map((c) => c.props('card').tier)).toEqual(['Standard', 'Premium'])
    expect(cards.map((c) => c.props('renewalPlanIds'))).toEqual([[1], []])
  })

  it('shows a preparing notice instead of an expiry countdown while the seat is being provisioned', async () => {
    const wrapper = await mountSeatView({}, [{ ...seat, provisioning: true }])
    const seats = wrapper.get('[data-testid="my-seats"]').text()
    expect(seats).toContain('userSubscriptions.preparingNotice')
    expect(seats).not.toContain('剩余')

    await wrapper.get('[data-testid="renew-seat-101"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="renew-target"]').text()).not.toContain('当前到期')
  })

  it('renders tier cards from the plan matrix and keeps unmatched plans on the legacy card', async () => {
    const wrapper = await mountSeatView({}, [seat], [
      { id: 3, group_id: 5, name: 'Standard 质保', group_name: 'Standard', price: 499 },
      { id: 4, group_id: 5, name: 'Standard x 2', group_name: 'Standard', price: 700 },
      { id: 9, group_id: 8, name: '老用户专享', group_name: 'Legacy', price: 100 },
    ])
    const cards = wrapper.findAllComponents(GoreachPlanCard)
    expect(cards).toHaveLength(2)
    const std = cards[0].props('card')
    expect(std.seatOptions).toEqual([1, 2])
    expect(std.normal[1].id).toBe(1)
    expect(std.warranty[1].id).toBe(3)
    expect(std.normal[2].id).toBe(4)
    expect([...cards[0].props('renewalPlanIds')].sort()).toEqual([1, 3, 4])
    const legacy = wrapper.findAllComponents(SubscriptionPlanCard)
    expect(legacy.map((c) => c.props('plan').id)).toEqual([9])
  })

  it('selecting a plan from a tier card keeps seat renewal and orders that plan id', async () => {
    const wrapper = await mountSeatView({}, [seat], [
      { id: 3, group_id: 5, name: 'Standard 质保', group_name: 'Standard', price: 499 },
    ])
    const std = wrapper.findAllComponents(GoreachPlanCard)[0]
    std.vm.$emit('select', std.props('card').warranty[1])
    await flushPromises()
    expect(wrapper.get('[data-testid="renew-target"]').text()).toContain('续费到：Standard 席位')
    const pay = wrapper.findAll('button').find((b) => b.classes().includes('py-3'))
    await pay!.trigger('click')
    await flushPromises()
    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({ plan_id: 3, order_type: 'subscription', renew_subscription_id: 101 }))
  })

  it('selecting a plan from a tier without seats creates a new subscription', async () => {
    const wrapper = await mountSeatView()
    const prem = wrapper.findAllComponents(GoreachPlanCard)[1]
    prem.vm.$emit('select', prem.props('card').normal[1])
    await flushPromises()
    expect(wrapper.find('[data-testid="renew-target"]').exists()).toBe(false)
    const pay = wrapper.findAll('button').find((b) => b.classes().includes('py-3'))
    await pay!.trigger('click')
    await flushPromises()
    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({ plan_id: 2 }))
    expect(createOrder).toHaveBeenCalledWith(expect.not.objectContaining({ renew_subscription_id: expect.anything() }))
  })

  it('renews the chosen seat and sends renew_subscription_id', async () => {
    const wrapper = await mountSeatView()
    await wrapper.get('[data-testid="renew-seat-101"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="renew-target"]').text()).toContain('续费到：Standard 席位')
    const pay = wrapper.findAll('button').find((b) => b.classes().includes('py-3'))
    expect(pay).toBeTruthy()
    await pay!.trigger('click')
    await flushPromises()
    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({ plan_id: 1, order_type: 'subscription', renew_subscription_id: 101 }))
  })

  it('defaults to the last purchased plan, switches version on the confirm page and keeps the seat', async () => {
    const wrapper = await mountSeatView({ group: '11' }, [{ ...seat, plan_id: 3, last_plan_id: 3 }], [warrantyPlan])
    expect(wrapper.get('[data-testid="renew-target"]').text()).toContain('续费到：Standard 席位')
    const last = wrapper.get('[data-testid="renew-plan-3"]')
    expect(last.attributes('aria-pressed')).toBe('true')
    expect(last.text()).toContain('上次购买')
    expect(last.text()).toContain('499')
    const normal = wrapper.get('[data-testid="renew-plan-1"]')
    expect(normal.text()).not.toContain('上次购买')

    const pay = () => wrapper.findAll('button').find((b) => b.classes().includes('py-3'))!
    await normal.trigger('click')
    expect(normal.attributes('aria-pressed')).toBe('true')
    await pay().trigger('click')
    await flushPromises()
    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({ plan_id: 1, renew_subscription_id: 101 }))
  })

  it('orders the last purchased plan when nothing is switched', async () => {
    const wrapper = await mountSeatView({ group: '11' }, [{ ...seat, plan_id: 3, last_plan_id: 3 }], [warrantyPlan])
    await wrapper.findAll('button').find((b) => b.classes().includes('py-3'))!.trigger('click')
    await flushPromises()
    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({ plan_id: 3, renew_subscription_id: 101 }))
  })

  it('offers renewal for an expired seat', async () => {
    const wrapper = await mountSeatView({}, [{ ...seat, expired: true, expires_at: '2026-01-10T00:00:00Z' }])
    const text = wrapper.get('[data-testid="my-seats"]').text()
    expect(text).toContain('已于')
    expect(text).not.toContain('剩余')
    await wrapper.get('[data-testid="renew-seat-101"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="renew-target"]').text()).toContain('已于')
    expect(wrapper.find('[data-testid="renew-plan-1"]').exists()).toBe(false)
  })

  it('does not send a renew target for a tier without seats', async () => {
    const wrapper = await mountSeatView({ plan: '2' })
    expect(wrapper.find('[data-testid="renew-target"]').exists()).toBe(false)
    const pay = wrapper.findAll('button').find((b) => b.classes().includes('py-3'))
    await pay!.trigger('click')
    await flushPromises()
    expect(createOrder).toHaveBeenCalledWith(expect.not.objectContaining({ renew_subscription_id: expect.anything() }))
  })

  it('deep-links the My Subscriptions renew button (seat group) straight to seat renewal', async () => {
    const wrapper = await mountSeatView({ group: '11' })
    expect(wrapper.get('[data-testid="renew-target"]').text()).toContain('Standard')
  })

  it('shows no seat block for customers without seats', async () => {
    const wrapper = await mountSeatView({}, [])
    expect(wrapper.find('[data-testid="my-seats"]').exists()).toBe(false)
  })
})

describe('PaymentView subscription coupons (quote-driven)', () => {
  const coupons = [
    { id: 14, face_usd: 5, expires_at: '2027-02-10T00:00:00Z' },
    { id: 11, face_usd: 5, expires_at: '2027-01-30T00:00:00Z' },
    { id: 12, face_usd: 5, expires_at: '2027-01-31T00:00:00Z' },
    { id: 13, face_usd: 5, expires_at: '2027-02-01T00:00:00Z' },
  ]
  const hkdMethod = { currency: 'HKD', fee_rate: 1.5 }
  const hkdCheckout = { recharge_fee_rate: 1.5 }
  const hkdPlan = { id: 7, price: 350 }

  function quoteFor(ids: number[]) {
    const discount = Math.round(ids.length * 5 * 7.82 * 100) / 100
    const base = Math.round((350 - discount) * 100) / 100
    const fee = Math.ceil(base * 1.5) / 100
    return {
      currency: 'HKD', plan_price: 350, original_amount: 350, discount_amount: discount, fee_amount: fee,
      pay_amount: Math.round((base + fee) * 100) / 100, coupons_applied: [...ids].sort((a, b) => a - b), max_coupons: 3, coupon_face_usd: 5,
    }
  }

  const settleQuote = async () => {
    await new Promise((r) => setTimeout(r, 260))
    await flushPromises()
  }
  const payButton = (wrapper: Awaited<ReturnType<typeof mountSubscriptionConfirm>>) =>
    wrapper.findAll('button').find((b) => b.classes().includes('py-3'))!

  beforeEach(() => {
    listAvailableCoupons.mockReset().mockResolvedValue({ items: coupons, max_coupons_per_order: 3 })
    quoteSubscription.mockReset().mockImplementation(async (req: { coupon_ids?: number[] }) => ({ data: quoteFor(req.coupon_ids ?? []) }))
  })

  afterEach(() => {
    listAvailableCoupons.mockReset().mockResolvedValue({ items: [], max_coupons_per_order: 3 })
    subscriptionState.activeSubscriptions = []
  })

  it('without available coupons the confirm step is unchanged and never quotes', async () => {
    listAvailableCoupons.mockResolvedValue({ items: [], max_coupons_per_order: 3 })
    const wrapper = await mountSubscriptionConfirm({ checkout: hkdCheckout, method: hkdMethod, plan: hkdPlan })
    await settleQuote()
    expect(wrapper.find('[data-testid="coupon-section"]').exists()).toBe(false)
    expect(quoteSubscription).not.toHaveBeenCalled()
    expect(payButton(wrapper).text()).toContain(formatPaymentAmount(355.25, 'HKD'))
  })

  it('defaults to the earliest-expiring coupons up to the max and shows quote amounts', async () => {
    const wrapper = await mountSubscriptionConfirm({ checkout: hkdCheckout, method: hkdMethod, plan: hkdPlan })
    await settleQuote()
    const section = wrapper.get('[data-testid="coupon-section"]')
    expect(section.findAll('[data-testid^="coupon-option-"]')).toHaveLength(4)
    const checked = (id: number) => (wrapper.get(`[data-testid="coupon-checkbox-${id}"]`).element as HTMLInputElement).checked
    expect([11, 12, 13].every(checked)).toBe(true)
    expect(checked(14)).toBe(false)
    // max enforced: the 4th checkbox is disabled while 3 are selected
    expect((wrapper.get('[data-testid="coupon-checkbox-14"]').element as HTMLInputElement).disabled).toBe(true)

    expect(quoteSubscription).toHaveBeenCalledTimes(1)
    expect(quoteSubscription).toHaveBeenCalledWith({ plan_id: 7, payment_type: 'wxpay', coupon_ids: [11, 12, 13] })
    const q = quoteFor([11, 12, 13])
    expect(wrapper.get('[data-testid="quote-original"]').text()).toContain(formatPaymentAmount(350, 'HKD'))
    expect(wrapper.get('[data-testid="quote-original"]').classes()).toContain('line-through')
    expect(wrapper.get('[data-testid="quote-discount"]').text()).toContain(formatPaymentAmount(q.discount_amount, 'HKD'))
    expect(wrapper.get('[data-testid="quote-fee"]').text()).toContain(formatPaymentAmount(q.fee_amount, 'HKD'))
    expect(wrapper.get('[data-testid="quote-pay"]').text()).toContain(formatPaymentAmount(q.pay_amount, 'HKD'))
    expect(payButton(wrapper).text()).toContain(formatPaymentAmount(q.pay_amount, 'HKD'))
    expect(payButton(wrapper).text()).not.toContain(formatPaymentAmount(355.25, 'HKD'))
  })

  it('re-quotes (debounced) when the selection changes', async () => {
    const wrapper = await mountSubscriptionConfirm({ checkout: hkdCheckout, method: hkdMethod, plan: hkdPlan })
    await settleQuote()
    quoteSubscription.mockClear()
    await wrapper.get('[data-testid="coupon-checkbox-13"]').setValue(false)
    await wrapper.get('[data-testid="coupon-checkbox-12"]').setValue(false)
    expect(wrapper.find('[data-testid="quote-loading"]').exists()).toBe(true)
    expect((payButton(wrapper).element as HTMLButtonElement).disabled).toBe(true)
    await settleQuote()
    expect(quoteSubscription).toHaveBeenCalledTimes(1)
    expect(quoteSubscription).toHaveBeenCalledWith({ plan_id: 7, payment_type: 'wxpay', coupon_ids: [11] })
    expect(payButton(wrapper).text()).toContain(formatPaymentAmount(quoteFor([11]).pay_amount, 'HKD'))
    expect((payButton(wrapper).element as HTMLButtonElement).disabled).toBe(false)
  })

  it('sends coupon_ids on create and shows the server discount afterwards', async () => {
    const wrapper = await mountSubscriptionConfirm({ checkout: hkdCheckout, method: hkdMethod, plan: hkdPlan })
    await settleQuote()
    createOrder.mockResolvedValue({
      order_id: 9, amount: 350, pay_amount: 236.19, discount_amount: 117.3, currency: 'HKD', fee_rate: 1.5,
      expires_at: '2099-01-01T00:10:00.000Z', payment_type: 'wxpay', pay_url: 'https://pay.example/x', result_type: 'order_created',
    })
    window.open = vi.fn(() => ({ closed: false }) as unknown as Window)
    await payButton(wrapper).trigger('click')
    await flushPromises()
    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({ plan_id: 7, order_type: 'subscription', coupon_ids: [11, 12, 13] }))
    expect(wrapper.get('[data-testid="order-discount"]').text()).toContain('referral.purchase.orderDiscount')
  })

  it('remembers the selected coupons across the WeChat OAuth redirect (for a QR fallback)', async () => {
    const wrapper = await mountSubscriptionConfirm({ checkout: hkdCheckout, method: hkdMethod, plan: hkdPlan })
    await settleQuote()
    window.sessionStorage.clear()
    createOrder.mockResolvedValue({ ...oauthOrderFixture(), order_id: 0 })
    const originalLocation = window.location
    const locationState = { href: 'http://localhost/purchase', origin: 'http://localhost' }
    Object.defineProperty(window, 'location', { configurable: true, value: locationState })
    try {
      await payButton(wrapper).trigger('click')
      await flushPromises()
      expect(locationState.href).toContain('/api/v1/auth/oauth/wechat/payment/start?')
      expect(takeWechatResumeCoupons(window.sessionStorage, 7)).toEqual([11, 12, 13])
    } finally {
      Object.defineProperty(window, 'location', { configurable: true, value: originalLocation })
    }
  })

  it('on quote error shows the message and falls back to no coupons', async () => {
    quoteSubscription.mockRejectedValue({ reason: 'COUPON_NOT_APPLICABLE', message: 'raw', metadata: { currency: 'EUR' } })
    const wrapper = await mountSubscriptionConfirm({ checkout: hkdCheckout, method: hkdMethod, plan: hkdPlan })
    await settleQuote()
    createOrder.mockResolvedValue({ order_id: 1, amount: 350, pay_amount: 355.25, fee_rate: 1.5, expires_at: '', payment_type: 'wxpay', pay_url: 'https://pay.example/x' })
    expect(wrapper.get('[data-testid="coupon-quote-error"]').text()).toContain('referral.purchase.errors.COUPON_NOT_APPLICABLE')
    expect([11, 12, 13, 14].some((id) => (wrapper.get(`[data-testid="coupon-checkbox-${id}"]`).element as HTMLInputElement).checked)).toBe(false)
    expect(payButton(wrapper).text()).toContain(formatPaymentAmount(355.25, 'HKD'))
    await payButton(wrapper).trigger('click')
    await flushPromises()
    expect(createOrder).toHaveBeenCalledWith(expect.not.objectContaining({ coupon_ids: expect.anything() }))
  })

  it('on COUPON_INVALID from create refreshes coupons, re-quotes and explains', async () => {
    const wrapper = await mountSubscriptionConfirm({ checkout: hkdCheckout, method: hkdMethod, plan: hkdPlan })
    await settleQuote()
    createOrder.mockRejectedValueOnce({ reason: 'COUPON_INVALID', message: 'coupon has been used or expired', metadata: { coupon_id: 11 } })
    listAvailableCoupons.mockResolvedValue({ items: coupons.filter((c) => c.id !== 11), max_coupons_per_order: 3 })
    quoteSubscription.mockClear()
    await payButton(wrapper).trigger('click')
    await settleQuote()
    expect(listAvailableCoupons).toHaveBeenCalledTimes(2)
    expect(showError).toHaveBeenCalledWith('referral.purchase.errors.COUPON_INVALID')
    expect(wrapper.get('[data-testid="coupon-notice"]').text()).toContain('referral.purchase.errors.COUPON_INVALID')
    expect(quoteSubscription).toHaveBeenCalledWith({ plan_id: 7, payment_type: 'wxpay', coupon_ids: [12, 13, 14] })
    expect(wrapper.findAll('[data-testid^="coupon-option-"]')).toHaveLength(3)
  })

  it('uses the quoted pay amount for the selected method min/max check', async () => {
    // 原价 355.25 超出单笔上限 300；用 3 张券后实付约 236，可下单
    const wrapper = await mountSubscriptionConfirm({ checkout: hkdCheckout, method: { ...hkdMethod, single_max: 300 }, plan: hkdPlan })
    await settleQuote()
    expect((payButton(wrapper).element as HTMLButtonElement).disabled).toBe(false)
    for (const id of [11, 12, 13]) await wrapper.get(`[data-testid="coupon-checkbox-${id}"]`).setValue(false)
    await settleQuote()
    expect((payButton(wrapper).element as HTMLButtonElement).disabled).toBe(true)
  })

  it('seat renewal keeps renew_subscription_id together with coupon_ids', async () => {
    createOrder.mockReset().mockResolvedValue({ order_id: 1, amount: 350, pay_amount: 236.19, discount_amount: 117.3, currency: 'HKD', fee_rate: 1.5, expires_at: '', payment_type: 'wxpay', pay_url: 'https://pay.example/x' })
    routeState.path = '/purchase'
    routeState.query = { tab: 'subscription', group: '11' }
    const base = checkoutInfoWithPlansFixture({ checkout: hkdCheckout, method: hkdMethod }).data
    getCheckoutInfo.mockReset().mockResolvedValue({ data: { ...base, renewal_seats: [{ subscription_id: 101, group_id: 11, plan_group_id: 5, plan_id: 1, last_plan_id: 1, expired: false, provisioning: false, expires_at: '2099-01-10T00:00:00Z' }], plans: [{ ...base.plans[0], id: 1, group_id: 5, name: 'Standard', group_name: 'Standard', group_platform: 'anthropic', price: 350 }] } })
    window.localStorage.clear()
    const wrapper = shallowMount(PaymentView, {
      global: { stubs: { AppLayout: { template: '<div><slot /></div>' }, Teleport: true, Transition: false } },
    })
    await flushPromises()
    await flushPromises()
    await settleQuote()
    expect(wrapper.get('[data-testid="renew-target"]').exists()).toBe(true)
    await payButton(wrapper).trigger('click')
    await flushPromises()
    expect(createOrder).toHaveBeenCalledWith(expect.objectContaining({ plan_id: 1, renew_subscription_id: 101, coupon_ids: [11, 12, 13] }))
  })
})

describe('PaymentView balance payment for subscriptions', () => {
  const HK_METHOD = { currency: 'HKD' }

  async function mountBalance(balance: number, options: Parameters<typeof checkoutInfoWithPlansFixture>[0] = {}) {
    authState.balance = balance
    window.sessionStorage.clear()
    translate.mockClear()
    return mountSubscriptionConfirm({
      method: HK_METHOD,
      plan: { price: 350 },
      ...options,
      checkout: { balance_currency: 'HKD', recharge_fee_rate: 2.5, ...options.checkout },
    })
  }
  type Wrapper = Awaited<ReturnType<typeof mountBalance>>

  const selector = (wrapper: Wrapper) => wrapper.findComponent(PaymentMethodSelector)
  const methods = (wrapper: Wrapper) => selector(wrapper).props('methods') as PaymentMethodOption[]
  const balanceOption = (wrapper: Wrapper) => methods(wrapper).find((m) => m.type === 'balance')
  const submitButton = (wrapper: Wrapper) => wrapper.findAll('button').find((b) => b.classes().includes('w-full') && !b.classes().includes('btn-secondary'))!
  async function choose(wrapper: Wrapper, type: string) {
    selector(wrapper).vm.$emit('select', type)
    await flushPromises()
  }
  async function submit(wrapper: Wrapper) {
    await submitButton(wrapper).trigger('click')
    await flushPromises()
  }
  const completed = { order_id: 900, out_trade_no: 'sub2_bal_900', amount: 350, pay_amount: 350, fee_rate: 0, currency: 'HKD', payment_type: 'balance', status: 'COMPLETED', expires_at: '2099-01-01T00:00:00Z' }
  const keyOfCall = (index: number) => (createOrder.mock.calls[index][1] as { idempotencyKey: string }).idempotencyKey

  afterEach(() => {
    authState.balance = 0
    listAvailableCoupons.mockReset().mockResolvedValue({ items: [], max_coupons_per_order: 3 })
  })

  it('hides the option at zero balance and when the backend sends no balance currency', async () => {
    expect(balanceOption(await mountBalance(0))).toBeUndefined()
    expect(balanceOption(await mountBalance(1000, { checkout: { balance_currency: undefined } }))).toBeUndefined()
  })

  it('offers it without preselecting it', async () => {
    const wrapper = await mountBalance(1000)
    expect(balanceOption(wrapper)).toMatchObject({ available: true, fee_rate: 0 })
    expect(selector(wrapper).props('selected')).toBe('wxpay')
  })

  it('disables the option and explains when the balance is not enough', async () => {
    const wrapper = await mountBalance(100)
    expect(balanceOption(wrapper)).toMatchObject({ available: false })
    expect(wrapper.get('[data-testid="balance-not-enough"]').text()).toContain('payment.balancePay.notEnough')
    expect(translate).toHaveBeenCalledWith('payment.balancePay.notEnough', { balance: formatPaymentAmount(100, 'HKD') })
  })

  it('compares the balance with the price without fee and ignores gateway limits', async () => {
    const wrapper = await mountBalance(350, { method: { ...HK_METHOD, single_min: 10, single_max: 20 } })
    expect(balanceOption(wrapper)).toMatchObject({ available: true })
    await choose(wrapper, 'balance')
    expect(submitButton(wrapper).attributes('disabled')).toBeUndefined()
  })

  it('shows balance before and after, no fee, and the balance submit label', async () => {
    const wrapper = await mountBalance(1000)
    expect(wrapper.text()).toContain('payment.fee')
    await choose(wrapper, 'balance')
    expect(wrapper.text()).not.toContain('payment.fee')
    const info = wrapper.get('[data-testid="balance-summary"]').text()
    expect(info).toContain(formatPaymentAmount(1000, 'HKD'))
    expect(info).toContain(formatPaymentAmount(650, 'HKD'))
    expect(submitButton(wrapper).text()).toBe('payment.balancePay.submit')
    expect(translate).toHaveBeenCalledWith('payment.balancePay.submit', { amount: formatPaymentAmount(350, 'HKD') })
  })

  it('submits with an idempotency key, refreshes and goes to the result page', async () => {
    const wrapper = await mountBalance(1000)
    createOrder.mockResolvedValue(completed)
    await choose(wrapper, 'balance')
    getCheckoutInfo.mockClear()
    await submit(wrapper)

    expect(createOrder).toHaveBeenCalledTimes(1)
    expect(createOrder.mock.calls[0][0]).toMatchObject({ amount: 350, payment_type: 'balance', order_type: 'subscription', plan_id: 7 })
    expect(keyOfCall(0)).toMatch(/\S{16,}/)
    expect(routerPush).toHaveBeenCalledWith({ path: '/payment/result', query: { order_id: '900', out_trade_no: 'sub2_bal_900', payment_type: 'balance' } })
    expect(refreshUser).toHaveBeenCalled()
    expect(fetchActiveSubscriptions).toHaveBeenCalledWith(true)
    expect(getCheckoutInfo).toHaveBeenCalled()
    expect(window.localStorage.getItem(PAYMENT_RECOVERY_STORAGE_KEY)).toBeNull()
    expect(wrapper.findComponent(PaymentStatusPanel).exists()).toBe(false)
  })

  it('ignores a second click while the first is in flight', async () => {
    const wrapper = await mountBalance(1000)
    createOrder.mockReturnValue(new Promise(() => {}))
    await choose(wrapper, 'balance')
    submitButton(wrapper).element.click()
    submitButton(wrapper).element.click()
    await flushPromises()
    expect(createOrder).toHaveBeenCalledTimes(1)
  })

  describe('when the answer is unknown', () => {
    afterEach(() => { vi.useRealTimers() })

    async function mountReadyToPay() {
      const wrapper = await mountBalance(1000)
      await choose(wrapper, 'balance')
      vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
      return wrapper
    }

    async function submitThroughRetries(wrapper: Wrapper) {
      await submit(wrapper)
      for (let i = 0; i < 2; i++) {
        await vi.advanceTimersByTimeAsync(2000)
        await flushPromises()
      }
    }
    const networkError = { status: 0, code: 'ERR_NETWORK', message: 'Network error' }

    it('retries by itself with the same key and finishes without showing an error', async () => {
      const wrapper = await mountReadyToPay()
      createOrder
        .mockRejectedValueOnce(networkError)
        .mockRejectedValueOnce({ status: 409, reason: 'IDEMPOTENCY_IN_PROGRESS', message: 'busy' })
        .mockResolvedValue(completed)
      await submit(wrapper)
      expect(createOrder).toHaveBeenCalledTimes(1)
      expect(submitButton(wrapper).attributes('disabled')).toBeDefined()
      await vi.advanceTimersByTimeAsync(1000)
      expect(createOrder).toHaveBeenCalledTimes(2)
      await vi.advanceTimersByTimeAsync(2000)
      await flushPromises()
      expect(createOrder).toHaveBeenCalledTimes(3)
      expect(new Set([0, 1, 2].map(keyOfCall)).size).toBe(1)
      expect(routerPush).toHaveBeenCalledWith(expect.objectContaining({ path: '/payment/result' }))
      expect(showError).not.toHaveBeenCalled()
    })

    it('gives up after two retries, and a manual retry still uses the same key', async () => {
      const wrapper = await mountReadyToPay()
      createOrder.mockRejectedValue({ status: 503, message: 'unavailable' })
      await submitThroughRetries(wrapper)
      await vi.advanceTimersByTimeAsync(60000)
      expect(createOrder).toHaveBeenCalledTimes(3)
      expect(showError).toHaveBeenCalledWith('payment.balancePay.unknownResult')
      await submitThroughRetries(wrapper)
      expect(createOrder).toHaveBeenCalledTimes(6)
      expect(new Set([0, 1, 2, 3, 4, 5].map(keyOfCall)).size).toBe(1)
    })

    it('does not retry a definite rejection and uses a new key afterwards', async () => {
      const wrapper = await mountReadyToPay()
      createOrder
        .mockRejectedValueOnce({ status: 400, reason: 'BALANCE_PAYMENT_UNSUPPORTED', message: 'no' })
        .mockResolvedValue(completed)
      await submitThroughRetries(wrapper)
      expect(createOrder).toHaveBeenCalledTimes(1)
      await submit(wrapper)
      expect(keyOfCall(1)).not.toBe(keyOfCall(0))
    })

    it('uses a new key for another plan', async () => {
      const wrapper = await mountReadyToPay()
      createOrder.mockRejectedValue(networkError)
      await submitThroughRetries(wrapper)
      const plans = checkoutInfoWithPlansFixture().data.plans
      await wrapper.findAll('button').find((b) => b.text() === 'common.cancel')!.trigger('click')
      await flushPromises()
      wrapper.findComponent(SubscriptionPlanCard).vm.$emit('select', { ...plans[0], id: 8, price: 500 })
      await flushPromises()
      await choose(wrapper, 'balance')
      createOrder.mockResolvedValue(completed)
      await submit(wrapper)
      expect(createOrder.mock.calls[3][0]).toMatchObject({ plan_id: 8 })
      expect(keyOfCall(3)).not.toBe(keyOfCall(0))
    })
  })

  it('refreshes the balance after BALANCE_NOT_ENOUGH', async () => {
    const wrapper = await mountBalance(1000)
    await choose(wrapper, 'balance')
    createOrder.mockRejectedValue({ status: 400, reason: 'BALANCE_NOT_ENOUGH', message: 'no', metadata: { balance: '12', required: '350', currency: 'HKD' } })
    await submit(wrapper)
    expect(refreshUser).toHaveBeenCalled()
    expect(translate).toHaveBeenCalledWith('payment.balancePay.notEnoughDetail', { balance: formatPaymentAmount(12, 'HKD'), required: formatPaymentAmount(350, 'HKD') })
    expect(showError).toHaveBeenCalled()
    expect(routerPush).not.toHaveBeenCalled()
  })

  it('uses the server quote after coupons with payment_type balance', async () => {
    listAvailableCoupons.mockResolvedValue({ items: [{ id: 5, face_usd: 15, expires_at: '2099-01-01T00:00:00Z' }], max_coupons_per_order: 3 })
    quoteSubscription.mockReset().mockImplementation(async ({ payment_type }: { payment_type: string }) => ({
      data: {
        currency: 'HKD', plan_price: 350, original_amount: 350, discount_amount: 117,
        fee_amount: payment_type === 'balance' ? 0 : 5.83, pay_amount: payment_type === 'balance' ? 233 : 238.83,
        coupons_applied: [5], max_coupons: 3, coupon_face_usd: 15,
      },
    }))
    const wrapper = await mountBalance(233)
    await new Promise((r) => setTimeout(r, 250))
    await flushPromises()
    expect(balanceOption(wrapper)).toMatchObject({ available: true })
    await choose(wrapper, 'balance')
    await new Promise((r) => setTimeout(r, 250))
    await flushPromises()
    expect(quoteSubscription).toHaveBeenLastCalledWith({ plan_id: 7, payment_type: 'balance', coupon_ids: [5] })
    expect(wrapper.find('[data-testid="quote-fee"]').exists()).toBe(false)
    createOrder.mockResolvedValue(completed)
    await submit(wrapper)
    expect(createOrder.mock.calls[0][0]).toMatchObject({ payment_type: 'balance', coupon_ids: [5] })
  })

  it('does not leak into the recharge tab and falls back to a gateway on leaving', async () => {
    const wrapper = await mountBalance(1000, { method: { ...HK_METHOD, single_min: 10, single_max: 500 }, checkout: { balance_disabled: false } })
    await choose(wrapper, 'balance')
    await wrapper.findAll('button').find((b) => b.text() === 'common.cancel')!.trigger('click')
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text() === 'payment.tabTopUp')!.trigger('click')
    await flushPromises()
    expect(methods(wrapper).map((m) => m.type)).toEqual(['wxpay'])
    expect(selector(wrapper).props('selected')).toBe('wxpay')
    const input = wrapper.getComponent(AmountInput)
    expect([input.props('min'), input.props('max')]).toEqual([10, 500])
  })

  it('is usable, but not preselected, when there is no gateway method', async () => {
    const empty = await mountBalance(1000, { checkout: { methods: {} } })
    // 该 fixture 会补回 wxpay，直接覆盖整个 methods
    getCheckoutInfo.mockResolvedValue({ data: { ...checkoutInfoWithPlansFixture({ checkout: { balance_currency: 'HKD', recharge_fee_rate: 2.5 }, plan: { price: 350 } }).data, methods: {} } })
    empty.unmount()
    const wrapper = shallowMount(PaymentView, { global: { stubs: { AppLayout: { template: '<div><slot /></div>' }, Teleport: true, Transition: false } } })
    await flushPromises()
    await flushPromises()
    expect(methods(wrapper).map((m) => m.type)).toEqual(['balance'])
    expect(selector(wrapper).props('selected')).toBe('')
    expect(wrapper.text()).not.toContain('payment.fee')
    expect(submitButton(wrapper).attributes('disabled')).toBeDefined()
    await choose(wrapper, 'balance')
    expect(submitButton(wrapper).attributes('disabled')).toBeUndefined()
  })
})
