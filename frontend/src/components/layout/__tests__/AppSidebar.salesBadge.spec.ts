import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount, RouterLinkStub } from '@vue/test-utils'
import { reactive } from 'vue'
import AppSidebar from '../AppSidebar.vue'

const auth = reactive({ isAdmin: false, isOperator: false, isSimpleMode: false, user: null as null | { id: number } })
const app = reactive({ sidebarScrollTop: 0, publicSettingsLoaded: true, cachedPublicSettings: {} })
const distributor = reactive({ isDistributor: false, isSalesManager: false, load: vi.fn(), reset: vi.fn() })
const badge = reactive({ distributorPending: 0, adminPending: 0, loadDistributor: vi.fn(), loadAdmin: vi.fn() })

vi.mock('@/stores/app', () => ({ useAppStore: () => app }))
vi.mock('@/stores/salesBadge', () => ({ useSalesBadgeStore: () => badge }))
vi.mock('@/stores', () => ({
  useAppStore: () => app,
  useAuthStore: () => auth,
  useOnboardingStore: () => ({}),
  useDistributorStore: () => distributor,
  useReferralStore: () => ({ visible: false, load: vi.fn(), reset: vi.fn() }),
  useAdminSettingsStore: () => ({ customMenuItems: [], fetch: vi.fn() })
}))
vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/admin/distribution/reviews' }),
  useRouter: () => ({})
}))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/composables/useBatchImageAccess', () => ({
  useBatchImageAccess: () => ({ canUseBatchImage: { value: false }, refreshBatchImageAccess: vi.fn() })
}))
vi.mock('@/components/common/VersionBadge.vue', () => ({ default: { template: '<span />' } }))

enableAutoUnmount(afterEach)
const render = () => mount(AppSidebar, { global: { stubs: { RouterLink: RouterLinkStub } } })

describe('AppSidebar pending review badges', () => {
  beforeEach(() => {
    Object.assign(auth, { isAdmin: false, isOperator: false })
    Object.assign(distributor, { isDistributor: false, isSalesManager: false })
    Object.assign(badge, { distributorPending: 0, adminPending: 0 })
    badge.loadAdmin.mockReset()
    badge.loadDistributor.mockReset()
    vi.stubGlobal('matchMedia', () => ({ matches: false }))
  })
  afterEach(() => vi.unstubAllGlobals())

  it('shows the admin count on registration review', () => {
    auth.isAdmin = true
    badge.adminPending = 3
    const wrapper = render()
    expect(badge.loadAdmin).toHaveBeenCalled()
    expect(wrapper.get('[data-testid="nav-badge"]').text()).toBe('3')
  })

  it('shows the team count on the distributor center for a sales manager', () => {
    Object.assign(distributor, { isDistributor: true, isSalesManager: true })
    badge.distributorPending = 120
    const wrapper = render()
    expect(badge.loadDistributor).toHaveBeenCalled()
    expect(badge.loadAdmin).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="nav-badge"]').text()).toBe('99+')
  })

  it('requests nothing for operators', () => {
    auth.isOperator = true
    const wrapper = render()
    expect(badge.loadAdmin).not.toHaveBeenCalled()
    expect(badge.loadDistributor).not.toHaveBeenCalled()
    expect(wrapper.text()).not.toContain('nav.registrationReviews')
  })
})
