import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'

type NavigationGuard = (
  to: Record<string, any>,
  from: Record<string, any>,
  next: ReturnType<typeof vi.fn>
) => Promise<void>

const routerHarness = vi.hoisted(() => ({
  guard: null as NavigationGuard | null,
  replace: vi.fn(),
  currentRoute: { value: { path: '/', fullPath: '/', matched: [] as unknown[], meta: {} as Record<string, unknown> } },
}))

const authStore = vi.hoisted(() => ({
  checkAuth: vi.fn(),
  isAuthenticated: true,
  isAdmin: false,
  isSimpleMode: false,
  isOperator: false,
  hasPendingAuthSession: false,
  user: { status: 'pending_review' } as { status: string },
  markPendingReview: vi.fn(),
}))

const appStore = vi.hoisted(() => ({
  siteName: 'Sub2API',
  backendModeEnabled: false,
  publicSettingsLoaded: false,
  cachedPublicSettings: null as null | {
    payment_enabled?: boolean
    risk_control_enabled?: boolean
    subscription_enabled?: boolean
    custom_menu_items?: []
  },
  fetchPublicSettings: vi.fn(),
}))

vi.mock('vue-router', () => ({
  createWebHistory: vi.fn(() => ({})),
  createRouter: vi.fn(() => ({
    beforeEach: vi.fn((guard: NavigationGuard) => {
      routerHarness.guard = guard
    }),
    afterEach: vi.fn(),
    onError: vi.fn(),
    replace: routerHarness.replace,
    currentRoute: routerHarness.currentRoute,
  })),
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => authStore,
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => appStore,
}))

vi.mock('@/stores/adminSettings', () => ({
  useAdminSettingsStore: () => ({ customMenuItems: [] }),
}))

vi.mock('@/stores/adminCompliance', () => ({
  useAdminComplianceStore: () => ({
    initialized: true,
    fetchStatus: vi.fn(),
    requireAcknowledgement: vi.fn(),
  }),
}))

vi.mock('@/composables/useNavigationLoading', () => ({
  useNavigationLoadingState: () => ({
    startNavigation: vi.fn(),
    endNavigation: vi.fn(),
    isLoading: { value: false },
  }),
}))

vi.mock('@/composables/useRoutePrefetch', () => ({
  useRoutePrefetch: () => ({
    triggerPrefetch: vi.fn(),
    cancelPendingPrefetch: vi.fn(),
    resetPrefetchState: vi.fn(),
  }),
}))

async function run(path: string, meta: Record<string, unknown> = {}, fullPath = path) {
  const next = vi.fn()
  await routerHarness.guard!({ path, fullPath, name: 'x', params: {}, meta }, {}, next)
  expect(next).toHaveBeenCalledTimes(1)
  return next.mock.calls[0][0]
}

describe('pending review guard', () => {
  beforeAll(async () => {
    await import('@/router')
  })

  beforeEach(() => {
    authStore.isAuthenticated = true
    authStore.isAdmin = false
    authStore.user = { status: 'pending_review' }
    appStore.backendModeEnabled = false
    routerHarness.replace.mockReset()
    authStore.markPendingReview.mockReset()
  })

  it.each([false, true])('sends every protected page to the pending page (backend mode %s)', async (backend) => {
    appStore.backendModeEnabled = backend
    expect(await run('/keys')).toEqual({ path: '/pending-review', query: { redirect: '/keys' } })
    expect(await run('/dashboard')).toEqual({ path: '/pending-review' })
    expect(await run('/purchase', { requiresPayment: true }, '/purchase?tab=subscription')).toEqual({
      path: '/pending-review',
      query: { redirect: '/purchase?tab=subscription' }
    })
    // 目标页自身直接放行，不循环
    expect(await run('/pending-review')).toBeUndefined()
  })

  it('keeps public pages reachable', async () => {
    expect(await run('/home', { requiresAuth: false })).toBeUndefined()
  })

  it('sends approved users away from the pending page', async () => {
    authStore.user = { status: 'active' }
    expect(await run('/pending-review')).toBe('/dashboard')
    authStore.isAdmin = true
    expect(await run('/pending-review')).toBe('/admin/dashboard')
  })

  it('asks anonymous visitors to log in', async () => {
    authStore.isAuthenticated = false
    expect(await run('/pending-review')).toEqual({ path: '/login', query: { redirect: '/pending-review' } })
  })

  it('redirects a stale session on the API event, but leaves public pages alone', () => {
    routerHarness.currentRoute.value = { path: '/home', fullPath: '/home', matched: [{}], meta: { requiresAuth: false } }
    window.dispatchEvent(new CustomEvent('user-pending-review'))
    expect(authStore.markPendingReview).toHaveBeenCalledTimes(1)
    expect(routerHarness.replace).not.toHaveBeenCalled()

    routerHarness.currentRoute.value = { path: '/keys', fullPath: '/keys', matched: [{}], meta: {} }
    window.dispatchEvent(new CustomEvent('user-pending-review'))
    expect(routerHarness.replace).toHaveBeenCalledWith({ path: '/pending-review', query: { redirect: '/keys' } })

    routerHarness.replace.mockReset()
    routerHarness.currentRoute.value = { path: '/pending-review', fullPath: '/pending-review', matched: [{}], meta: {} }
    window.dispatchEvent(new CustomEvent('user-pending-review'))
    expect(routerHarness.replace).not.toHaveBeenCalled()
  })
})
