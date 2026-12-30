import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { reactive } from 'vue'
import PendingReviewView from '../PendingReviewView.vue'

const { getReview, resubmit, replace, push, copy, showSuccess, refreshUser, logout } = vi.hoisted(() => ({
  getReview: vi.fn(),
  resubmit: vi.fn(),
  replace: vi.fn(),
  push: vi.fn(),
  copy: vi.fn(),
  showSuccess: vi.fn(),
  refreshUser: vi.fn(),
  logout: vi.fn()
}))
const auth = reactive({ user: { email: 'new@example.com', status: 'pending_review' }, refreshUser, logout })
const route = { query: {} as Record<string, string> }

vi.mock('@/api/sales', () => ({
  salesAPI: { getRegistrationReview: getReview, resubmitRegistrationReview: resubmit }
}))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess, showError: vi.fn() }) }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: copy }) }))
vi.mock('vue-router', () => ({ useRoute: () => route, useRouter: () => ({ replace, push }) }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({ t: (key: string) => key })
}))

const pending = {
  status: 'pending',
  submitted_at: '2026-12-30T00:00:00Z',
  reject_reason: '',
  wechat: 'fake_wx',
  contact: { name: 'Sales A', wechat: 'sales_wx', wechat_qr: 'data:image/png;base64,AAAA' }
}

const wrappers: { unmount: () => void }[] = []
async function render() {
  const w = mount(PendingReviewView, {
    global: { stubs: { AuthLayout: { template: '<div><slot /><slot name="footer" /></div>' }, LoadingSpinner: true } }
  })
  wrappers.push(w)
  await flushPromises()
  return w
}

describe('PendingReviewView', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.clearAllMocks()
    auth.user = { email: 'new@example.com', status: 'pending_review' }
    route.query = {}
    getReview.mockResolvedValue(pending)
    refreshUser.mockResolvedValue({})
  })

  afterEach(() => {
    wrappers.splice(0).forEach((w) => w.unmount())
    vi.useRealTimers()
  })

  it('shows the contact and copies the WeChat ID', async () => {
    const w = await render()
    expect(w.text()).toContain('Sales A')
    expect(w.get('[data-testid="contact-qr"]').attributes('src')).toBe('data:image/png;base64,AAAA')
    await w.get('[data-testid="copy-wechat"]').trigger('click')
    expect(copy).toHaveBeenCalledWith('sales_wx')
    expect(w.get('[data-testid="view-plans"]').attributes('href')).toBe('/home#pricing')
  })

  it.each(['https://evil.example.com/a.png', 'data:image/svg+xml;base64,AAAA', 'javascript:alert(1)'])(
    'does not render an unsafe QR value %s',
    async (value) => {
      getReview.mockResolvedValue({ ...pending, contact: { ...pending.contact, wechat_qr: value } })
      const w = await render()
      expect(w.find('[data-testid="contact-qr"]').exists()).toBe(false)
    }
  )

  it('polls every 30 seconds and stops after leaving the page', async () => {
    const w = await render()
    expect(getReview).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(30_000)
    expect(getReview).toHaveBeenCalledTimes(2)
    w.unmount()
    await vi.advanceTimersByTimeAsync(90_000)
    expect(getReview).toHaveBeenCalledTimes(2)
  })

  it.each([
    [undefined, '/purchase?tab=subscription'],
    ['/purchase?tab=subscription&plan=2', '/purchase?tab=subscription&plan=2'],
    ['//evil.example.com', '/purchase?tab=subscription']
  ])('after approval with redirect %s goes to %s', async (redirect, target) => {
    route.query = redirect ? { redirect } : {}
    await render()
    refreshUser.mockImplementation(async () => {
      auth.user = { ...auth.user, status: 'active' }
    })
    await vi.advanceTimersByTimeAsync(30_000)
    await flushPromises()
    expect(replace).toHaveBeenCalledTimes(1)
    expect(replace).toHaveBeenCalledWith(target)
    await vi.advanceTimersByTimeAsync(60_000)
    expect(getReview).toHaveBeenCalledTimes(2)
  })

  it('shows the reason and resubmits without polling overwriting the input', async () => {
    getReview.mockResolvedValue({ ...pending, status: 'rejected', reject_reason: '<i>bad</i>' })
    resubmit.mockResolvedValue(pending)
    const w = await render()
    expect(w.get('[data-testid="reject-reason"]').text()).toContain('<i>bad</i>')
    expect(w.find('i').exists()).toBe(false)
    await w.get('#resubmit-wechat').setValue('new_wx')
    await vi.advanceTimersByTimeAsync(30_000)
    expect((w.get('#resubmit-wechat').element as HTMLInputElement).value).toBe('new_wx')
    await w.get('#resubmit-code').setValue('CODE1')
    await w.get('[data-testid="resubmit-form"]').trigger('submit')
    await flushPromises()
    expect(resubmit).toHaveBeenCalledWith({ wechat: 'new_wx', invite_code: 'CODE1' })
    expect(w.find('[data-testid="resubmit-form"]').exists()).toBe(false)
  })

  it('logs out to the login page', async () => {
    const w = await render()
    await w.get('[data-testid="pending-logout"]').trigger('click')
    await flushPromises()
    expect(logout).toHaveBeenCalled()
    expect(push).toHaveBeenCalledWith('/login')
  })
})
