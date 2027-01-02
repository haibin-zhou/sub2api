import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { flushPromises } from '@vue/test-utils'
import { BALANCE_CURRENCY_STORAGE_KEY, useBalanceCurrency } from '../useBalanceCurrency'
import { useAppStore } from '@/stores/app'
import type { PublicSettings } from '@/types'

const getConfig = vi.hoisted(() => vi.fn())
vi.mock('@/api/payment', () => ({ paymentAPI: { getConfig } }))

function settings(payment_enabled: boolean) {
  useAppStore().cachedPublicSettings = { payment_enabled } as PublicSettings
}

describe('useBalanceCurrency', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    localStorage.clear()
    localStorage.setItem('auth_token', 'token')
    getConfig.mockReset()
  })

  it('keeps $ and makes no request when payment is disabled', async () => {
    settings(false)
    localStorage.setItem(BALANCE_CURRENCY_STORAGE_KEY, 'HKD')
    const { formatBalanceAmount } = useBalanceCurrency()
    await flushPromises()
    expect(formatBalanceAmount(12)).toBe('$12.00')
    expect(getConfig).not.toHaveBeenCalled()
  })

  it('shows no symbol while loading with nothing remembered, then the configured one', async () => {
    settings(true)
    let resolve!: (value: unknown) => void
    getConfig.mockReturnValue(new Promise((r) => { resolve = r }))
    const { formatBalanceAmount } = useBalanceCurrency()
    expect(formatBalanceAmount(12.5)).toBe('12.50')
    resolve({ data: { balance_currency: 'HKD' } })
    await flushPromises()
    expect(formatBalanceAmount(12.5)).toBe('HK$12.50')
    expect(formatBalanceAmount(0.12345678, 8)).toBe('HK$0.12345678')
    expect(localStorage.getItem(BALANCE_CURRENCY_STORAGE_KEY)).toBe('HKD')
  })

  it('uses the remembered currency before the config arrives', () => {
    settings(true)
    localStorage.setItem(BALANCE_CURRENCY_STORAGE_KEY, 'HKD')
    getConfig.mockReturnValue(new Promise(() => {}))
    expect(useBalanceCurrency().balanceSymbol.value).toBe('HK$')
  })

  it('falls back to $ when an old backend sends no balance_currency', async () => {
    settings(true)
    localStorage.setItem(BALANCE_CURRENCY_STORAGE_KEY, 'HKD')
    getConfig.mockResolvedValue({ data: {} })
    const { balanceSymbol } = useBalanceCurrency()
    await flushPromises()
    expect(balanceSymbol.value).toBe('$')
    expect(localStorage.getItem(BALANCE_CURRENCY_STORAGE_KEY)).toBeNull()
  })

  it('does not request the config without a signed-in user', async () => {
    settings(true)
    localStorage.removeItem('auth_token')
    const { balanceSymbol } = useBalanceCurrency()
    await flushPromises()
    expect(balanceSymbol.value).toBe('')
    expect(getConfig).not.toHaveBeenCalled()
  })
})
