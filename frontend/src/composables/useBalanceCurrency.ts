import { computed, watch } from 'vue'
import { useAppStore } from '@/stores/app'
import { usePaymentStore } from '@/stores/payment'
import { currencySymbol } from '@/components/payment/currency'
import { FeatureFlags, resolveFeatureFlag } from '@/utils/featureFlags'

export const BALANCE_CURRENCY_STORAGE_KEY = 'payment.balance_currency'

function readRemembered(): string {
  try {
    return window.localStorage.getItem(BALANCE_CURRENCY_STORAGE_KEY) || ''
  } catch {
    return ''
  }
}

function remember(code: string): void {
  try {
    if (code) window.localStorage.setItem(BALANCE_CURRENCY_STORAGE_KEY, code)
    else window.localStorage.removeItem(BALANCE_CURRENCY_STORAGE_KEY)
  } catch {
    // 存储不可用时只是下次加载少了缓存
  }
}

function useStores() {
  try {
    return { app: useAppStore(), payment: usePaymentStore() }
  } catch {
    return null // 没有 Pinia（组件单独挂载）时沿用美元
  }
}

/**
 * 用户余额的展示币种：与网关充值同币种（payment config 的 balance_currency）。
 * 支付功能关闭或后端未返回该字段时沿用 "$"；配置尚未取到且没有历史值时不带符号，避免显示错误币种。
 */
export function useBalanceCurrency() {
  const stores = useStores()
  const paymentEnabled = () => !!stores && resolveFeatureFlag(stores.app.cachedPublicSettings, FeatureFlags.payment)

  if (stores) {
    watch(
      () => stores.app.cachedPublicSettings,
      (settings) => {
        // 未登录时请求会 401 并跳转登录页（支付结果页可匿名访问）
        if (!settings || !paymentEnabled() || !window.localStorage.getItem('auth_token')) return
        void stores.payment.fetchConfig?.()
      },
      { immediate: true },
    )
    watch(
      () => stores.payment.config,
      (config) => {
        if (config) remember(config.balance_currency || '')
      },
      { immediate: true },
    )
  }

  const balanceSymbol = computed(() => {
    if (!stores || !paymentEnabled()) return '$'
    const config = stores.payment.config
    const code = config ? config.balance_currency : readRemembered()
    if (code) return currencySymbol(code)
    return config ? '$' : ''
  })

  function formatBalanceAmount(value: number, digits = 2): string {
    return `${balanceSymbol.value}${value.toFixed(digits)}`
  }

  return { balanceSymbol, formatBalanceAmount }
}
