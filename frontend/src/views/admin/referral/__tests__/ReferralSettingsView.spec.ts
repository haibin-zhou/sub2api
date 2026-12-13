import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ReferralSettingsView from '../ReferralSettingsView.vue'
import { stubs } from './adminReferralMocks'

const { getSettings, saveSettings, showError, showSuccess } = vi.hoisted(() => ({
  getSettings: vi.fn(), saveSettings: vi.fn(), showError: vi.fn(), showSuccess: vi.fn(),
}))

vi.mock('@/api/admin/referral', () => ({
  referralAdminAPI: { getSettings, saveSettings },
  default: { getSettings, saveSettings },
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess }) }))
vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})

const settings = {
  enabled: true, coupon_face_usd: 5, coupon_valid_days: 60, eligible_days: 30,
  max_coupons_per_order: 3, hkd_per_usd: 7.82, enabled_since: '2026-12-13T04:00:00Z',
}

async function mountLoaded() {
  const w = mount(ReferralSettingsView, { global: { stubs } })
  await flushPromises()
  return w
}

describe('admin ReferralSettingsView', () => {
  beforeEach(() => {
    for (const m of [getSettings, saveSettings, showError, showSuccess]) m.mockReset()
    getSettings.mockResolvedValue(settings)
    saveSettings.mockImplementation(async (b) => ({ ...settings, ...b }))
  })

  it('loads values and shows enabled_since read-only', async () => {
    const w = await mountLoaded()
    expect((w.get('[data-testid="face"]').element as HTMLInputElement).value).toBe('5')
    expect((w.get('[data-testid="hkd-rate"]').element as HTMLInputElement).value).toBe('7.82')
    expect((w.get('[data-testid="enabled"]').element as HTMLInputElement).checked).toBe(true)
    expect(w.get('[data-testid="enabled-since"]').text()).toContain('2026-12-13')
    expect(w.find('input[data-testid="enabled-since"]').exists()).toBe(false)
  })

  it('sends only changed fields', async () => {
    const w = await mountLoaded()
    await w.get('[data-testid="max-per-order"]').setValue('2')
    await w.get('[data-testid="enabled"]').setValue(false)
    await w.get('[data-testid="save-btn"]').trigger('click')
    await flushPromises()
    expect(saveSettings).toHaveBeenCalledWith({ max_coupons_per_order: 2, enabled: false })
    expect(showSuccess).toHaveBeenCalled()
  })

  it('does not call the API when nothing changed', async () => {
    const w = await mountLoaded()
    await w.get('[data-testid="save-btn"]').trigger('click')
    await flushPromises()
    expect(saveSettings).not.toHaveBeenCalled()
  })

  it.each([
    ['face', '0', 'face'],
    ['face', '100.01', 'face'],
    ['valid-days', '0', 'validDays'],
    ['valid-days', '366', 'validDays'],
    ['valid-days', '1.5', 'validDays'],
    ['eligible-days', '', 'eligibleDays'],
    ['max-per-order', '11', 'max'],
    ['max-per-order', '0', 'max'],
    ['hkd-rate', '0', 'rate'],
    ['hkd-rate', '101', 'rate'],
  ])('rejects %s=%s', async (field, value, key) => {
    const w = await mountLoaded()
    await w.get(`[data-testid="${field}"]`).setValue(value)
    await w.get('[data-testid="save-btn"]').trigger('click')
    await flushPromises()
    expect(saveSettings).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith(`admin.referral.settings.invalid.${key}`)
  })

  it('accepts range boundaries', async () => {
    const w = await mountLoaded()
    await w.get('[data-testid="face"]').setValue('100')
    await w.get('[data-testid="valid-days"]').setValue('365')
    await w.get('[data-testid="eligible-days"]').setValue('1')
    await w.get('[data-testid="max-per-order"]').setValue('10')
    await w.get('[data-testid="hkd-rate"]').setValue('100')
    await w.get('[data-testid="save-btn"]').trigger('click')
    await flushPromises()
    expect(saveSettings).toHaveBeenCalledWith({ coupon_face_usd: 100, coupon_valid_days: 365, eligible_days: 1, max_coupons_per_order: 10, hkd_per_usd: 100 })
  })

  it('disables save until settings are loaded', async () => {
    getSettings.mockRejectedValue({ message: 'boom' })
    const w = await mountLoaded()
    expect(w.get('[data-testid="settings-error"]').text()).toContain('boom')
    expect((w.get('[data-testid="save-btn"]').element as HTMLButtonElement).disabled).toBe(true)
  })
})
