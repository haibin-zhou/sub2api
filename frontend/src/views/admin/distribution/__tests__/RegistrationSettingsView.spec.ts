import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import RegistrationSettingsView from '../RegistrationSettingsView.vue'

const { getSettings, updateSettings } = vi.hoisted(() => ({ getSettings: vi.fn(), updateSettings: vi.fn() }))
vi.mock('@/api/admin/sales', () => ({ salesAdminAPI: { getSettings, updateSettings } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({ t: (key: string) => key })
}))

const settings = {
  review_enabled: false, invite_required: false, auto_approve: false, remind_minutes: 30,
  admin_emails: [] as string[], contact_wechat: '', contact_wechat_qr: ''
}

async function render() {
  const w = mount(RegistrationSettingsView, {
    global: { stubs: { AppLayout: { template: '<div><slot /></div>' }, LoadingSpinner: true } }
  })
  await flushPromises()
  return w
}

describe('RegistrationSettingsView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getSettings.mockResolvedValue({ ...settings })
    updateSettings.mockImplementation(async (v) => v)
  })

  it('requires an admin email before enabling review', async () => {
    const w = await render()
    await w.get('[data-testid="setting-review_enabled"]').trigger('click')
    await w.get('form').trigger('submit')
    expect(updateSettings).not.toHaveBeenCalled()
    expect(w.get('[data-testid="settings-invalid"]').text()).toBe('sales.settings.emailRequired')
    await w.get('[data-testid="setting-emails"]').setValue('ops@example.com\nboss@example.com')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(updateSettings).toHaveBeenCalledWith(
      expect.objectContaining({ review_enabled: true, admin_emails: ['ops@example.com', 'boss@example.com'] })
    )
  })

  it('rejects an out-of-range reminder delay', async () => {
    const w = await render()
    await w.get('[data-testid="setting-remind"]').setValue('2')
    await w.get('form').trigger('submit')
    expect(updateSettings).not.toHaveBeenCalled()
  })

  it('cannot save over settings that failed to load', async () => {
    getSettings.mockRejectedValue(new Error('x'))
    const w = await render()
    expect(w.find('[data-testid="settings-error"]').exists()).toBe(true)
    expect(w.find('form').exists()).toBe(false)
  })
})
