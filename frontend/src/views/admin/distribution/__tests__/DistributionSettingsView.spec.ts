import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import DistributionSettingsView from '../DistributionSettingsView.vue'

const { getSettings, saveSettings, getPlans, showError, showSuccess } = vi.hoisted(() => ({
  getSettings: vi.fn(),
  saveSettings: vi.fn(),
  getPlans: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
}))

vi.mock('@/api/admin/distributors', () => ({
  distributorsAdminAPI: { getSettings, saveSettings },
  default: { getSettings, saveSettings },
}))
vi.mock('@/api/admin/payment', () => ({ adminPaymentAPI: { getPlans }, default: { getPlans } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess }) }))
vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) => (params ? `${key}:${JSON.stringify(params)}` : key),
    }),
  }
})

const stubs = { AppLayout: { template: '<div><slot /></div>' }, LoadingSpinner: true, Icon: true }

const settings = {
  enabled: true, default_low_usd: 5, default_high_usd: 10, eligible_days: 30,
  plan_tiers: { '2': 'low' }, holidays: ['2026-10-01'], extra_workdays: ['2026-10-10'],
}

describe('DistributionSettingsView', () => {
  beforeEach(() => {
    for (const m of [getSettings, saveSettings, getPlans, showError, showSuccess]) m.mockReset()
    getSettings.mockResolvedValue(settings)
    getPlans.mockResolvedValue({ data: [
      { id: 2, name: 'Pro', for_sale: true },
      { id: 3, name: 'Max', for_sale: true },
      { id: 4, name: 'Ultra', for_sale: true },
    ] })
    saveSettings.mockImplementation(async (b) => ({ ...settings, ...b }))
  })

  it('loads values into the form, one dates-per-line', async () => {
    const w = mount(DistributionSettingsView, { global: { stubs } })
    await flushPromises()
    expect((w.get('[data-testid="holidays"]').element as HTMLTextAreaElement).value).toBe('2026-10-01')
    expect((w.get('[data-testid="extra-workdays"]').element as HTMLTextAreaElement).value).toBe('2026-10-10')
    expect(w.findAll('[data-testid="plan-tier-row"]')).toHaveLength(3)
    expect((w.get('[data-testid="tier-2-low"]').element as HTMLInputElement).checked).toBe(true)
    expect((w.get('[data-testid="tier-3-none"]').element as HTMLInputElement).checked).toBe(true)
  })

  it('blocks saving on an invalid date', async () => {
    const w = mount(DistributionSettingsView, { global: { stubs } })
    await flushPromises()
    await w.get('[data-testid="holidays"]').setValue('2026-10-01\n2026-13-40')
    await w.get('[data-testid="save-btn"]').trigger('click')
    await flushPromises()
    expect(saveSettings).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalled()
    expect(showError.mock.calls[0][0]).toContain('2026-13-40')
  })

  it('saves plan_tiers with only low/high plans', async () => {
    const w = mount(DistributionSettingsView, { global: { stubs } })
    await flushPromises()
    await w.get('[data-testid="tier-3-high"]').setValue(true)
    await w.get('[data-testid="tier-2-none"]').setValue(true)
    await w.get('[data-testid="extra-workdays"]').setValue('2026-10-10\n\n2026-10-11 \n')
    await w.get('[data-testid="save-btn"]').trigger('click')
    await flushPromises()
    expect(saveSettings).toHaveBeenCalledTimes(1)
    const body = saveSettings.mock.calls[0][0]
    expect(body.plan_tiers).toEqual({ '3': 'high' })
    expect(body.extra_workdays).toEqual(['2026-10-10', '2026-10-11'])
    expect(body.holidays).toEqual(['2026-10-01'])
    expect(body).toMatchObject({ enabled: true, default_low_usd: 5, default_high_usd: 10, eligible_days: 30 })
    expect(showSuccess).toHaveBeenCalled()
  })

  it('F1: settings load failure shows error and disables save', async () => {
    getSettings.mockRejectedValue(new Error('boom'))
    const w = mount(DistributionSettingsView, { global: { stubs } })
    await flushPromises()
    expect(showError).toHaveBeenCalled()
    expect(w.find('[data-testid="settings-error"]').exists()).toBe(true)
    expect((w.get('[data-testid="save-btn"]').element as HTMLButtonElement).disabled).toBe(true)
    await w.get('[data-testid="save-btn"]').trigger('click')
    await flushPromises()
    expect(saveSettings).not.toHaveBeenCalled()
  })

  it('F1: plans load failure keeps settings editable and omits plan_tiers on save', async () => {
    getPlans.mockRejectedValue(new Error('plans down'))
    const w = mount(DistributionSettingsView, { global: { stubs } })
    await flushPromises()
    expect(w.find('[data-testid="plans-error"]').exists()).toBe(true)
    expect((w.get('[data-testid="default-low"]').element as HTMLInputElement).value).toBe('5')
    expect((w.get('[data-testid="save-btn"]').element as HTMLButtonElement).disabled).toBe(false)
    await w.get('[data-testid="save-btn"]').trigger('click')
    await flushPromises()
    expect(saveSettings).toHaveBeenCalledTimes(1)
    expect('plan_tiers' in saveSettings.mock.calls[0][0]).toBe(false)
  })

  it('F1: empty numeric input is a validation error, not 0', async () => {
    const w = mount(DistributionSettingsView, { global: { stubs } })
    await flushPromises()
    await w.get('[data-testid="default-low"]').setValue('')
    await w.get('[data-testid="save-btn"]').trigger('click')
    await flushPromises()
    expect(saveSettings).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith('admin.distribution.settings.invalidAmount')
  })

  it('F1: eligible_days must be at least 1 (empty or 0 rejected)', async () => {
    const w = mount(DistributionSettingsView, { global: { stubs } })
    await flushPromises()
    expect(w.get('[data-testid="eligible-days"]').attributes('min')).toBe('1')
    for (const v of ['0', '']) {
      showError.mockReset()
      await w.get('[data-testid="eligible-days"]').setValue(v)
      await w.get('[data-testid="save-btn"]').trigger('click')
      await flushPromises()
      expect(saveSettings).not.toHaveBeenCalled()
      expect(showError).toHaveBeenCalledWith('admin.distribution.settings.invalidDays')
    }
  })

  it('loads, validates and saves the default renewal rule', async () => {
    getSettings.mockResolvedValue({
      ...settings, renewal: { mode: 'percent', low_usd: null, high_usd: null, percent: 10 }, hkd_per_usd: 7.82,
    })
    const w = mount(DistributionSettingsView, { global: { stubs } })
    await flushPromises()
    expect((w.get('[data-testid="renewal-percent"]').element as HTMLInputElement).value).toBe('10')
    expect(w.get('[data-testid="renewal-hint"]').text()).toContain('7.82')
    expect(w.findAll('[data-testid="renewal-mode"] option')).toHaveLength(3)
    await w.get('[data-testid="renewal-percent"]').setValue('101')
    await w.get('[data-testid="save-btn"]').trigger('click')
    expect(saveSettings).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith('distribution.renewal.invalid')
    await w.get('[data-testid="renewal-mode"]').setValue('fixed')
    await w.get('[data-testid="renewal-low"]').setValue('3')
    await w.get('[data-testid="renewal-high"]').setValue('6')
    await w.get('[data-testid="save-btn"]').trigger('click')
    await flushPromises()
    expect(saveSettings.mock.calls[0][0].renewal).toEqual({ mode: 'fixed', low_usd: 3, high_usd: 6, percent: null })
  })
})
