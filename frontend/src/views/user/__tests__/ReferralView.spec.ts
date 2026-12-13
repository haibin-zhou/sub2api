import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import ReferralView from '../ReferralView.vue'

const { getOverview, listInvitees, listCoupons, showError, copyToClipboard } = vi.hoisted(() => ({
  getOverview: vi.fn(),
  listInvitees: vi.fn(),
  listCoupons: vi.fn(),
  showError: vi.fn(),
  copyToClipboard: vi.fn().mockResolvedValue(true),
}))

vi.mock('@/api/referral', () => ({
  referralAPI: { getOverview, listInvitees, listCoupons },
  default: { getOverview, listInvitees, listCoupons },
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess: vi.fn() }) }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard }) }))
vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) => (params ? `${key}:${JSON.stringify(params)}` : key),
    }),
  }
})

const stubs = { AppLayout: { template: '<div><slot /></div>' }, Pagination: true, LoadingSpinner: true, Icon: true }
const page = (items: unknown[]) => ({ items, total: items.length, page: 1, page_size: 20, pages: 1 })

const eligible = {
  enabled: true, eligible: true, ineligible_reason: '', aff_code: 'AB12CD', invite_link_path: '/register?aff=AB12CD',
  invited_count: 4, rewards_pending: 1, rewards_issued: 2, coupons_available: 1,
  coupon_face_usd: 5, coupon_valid_days: 60, eligible_days: 30, max_coupons_per_order: 3,
}

describe('ReferralView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    listInvitees.mockResolvedValue(page([
      { email: 'a***@e***.com', registered_at: '2026-12-01T08:00:00Z', reward_status: 'pending', eligible_at: '2026-12-31T08:00:00Z', issued_at: null },
      { email: 'b***@g***.com', registered_at: '2026-11-20T08:00:00Z', reward_status: 'issued', eligible_at: '2026-12-20T08:00:00Z', issued_at: '2026-12-20T08:10:00Z' },
      { email: 'c***@g***.com', registered_at: '2026-11-10T08:00:00Z', reward_status: 'void', eligible_at: null, issued_at: null },
      { email: 'd***@g***.com', registered_at: '2026-11-01T08:00:00Z', reward_status: 'none', eligible_at: null, issued_at: null },
    ]))
    listCoupons.mockResolvedValue(page([
      { id: 12, face_usd: 5, status: 'used', expires_at: '2027-02-01T00:00:00Z', used_at: '2026-12-20T10:00:00Z', discount_amount: 39.1, discount_currency: 'HKD', created_at: '2026-12-03T00:00:00Z' },
      { id: 11, face_usd: 5, status: 'available', expires_at: '2027-01-30T00:00:00Z', used_at: null, discount_amount: null, discount_currency: null, created_at: '2026-12-01T00:00:00Z' },
    ]))
  })

  it('renders rules, invite code/link, stats, invitees and coupons for eligible users', async () => {
    getOverview.mockResolvedValue(eligible)
    const w = mount(ReferralView, { global: { stubs } })
    await flushPromises()
    const rules = w.get('[data-testid="rules"]').text()
    expect(rules).toContain('referral.rules')
    expect(rules).toContain('"eligibleDays":30')
    expect(rules).toContain('"validDays":60')
    expect(rules).toContain('"max":3')
    expect(rules).toContain('"face":5')
    expect(w.get('[data-testid="invite-code"]').text()).toBe('AB12CD')
    expect(w.get('[data-testid="invite-link"]').text()).toMatch(/\/register\?aff=AB12CD$/)
    expect(w.get('[data-testid="stat-invited"]').text()).toContain('4')
    expect(w.get('[data-testid="stat-pending"]').text()).toContain('1')
    expect(w.get('[data-testid="stat-issued"]').text()).toContain('2')
    expect(w.get('[data-testid="stat-available"]').text()).toContain('1')

    const rows = w.findAll('[data-testid="invitee-row"]')
    expect(rows).toHaveLength(4)
    expect(rows[0].text()).toContain('a***@e***.com')
    expect(rows[0].text()).toContain('referral.invitees.pendingUntil')
    expect(rows[0].text()).toContain('2026-12-31')
    expect(rows[1].text()).toContain('referral.invitees.status.issued')
    expect(rows[2].text()).toContain('referral.invitees.status.void')
    expect(rows[3].text()).toContain('referral.invitees.status.none')

    const coupons = w.findAll('[data-testid="coupon-row"]')
    expect(coupons).toHaveLength(2)
    expect(coupons[0].text()).toContain('referral.coupons.status.used')
    expect(coupons[0].text()).toContain('HK$39.10')
    expect(coupons[0].text()).toContain('2026-12-20')
    expect(coupons[1].text()).toContain('referral.coupons.status.available')
    expect(coupons[1].text()).toContain('2027-01-30')
  })

  it('copies the invite link and code', async () => {
    getOverview.mockResolvedValue(eligible)
    const w = mount(ReferralView, { global: { stubs } })
    await flushPromises()
    await w.get('[data-testid="copy-link"]').trigger('click')
    expect(copyToClipboard).toHaveBeenCalledWith(expect.stringMatching(/\/register\?aff=AB12CD$/), 'referral.linkCopied')
    await w.get('[data-testid="copy-code"]').trigger('click')
    expect(copyToClipboard).toHaveBeenCalledWith('AB12CD', 'referral.codeCopied')
  })

  it.each([
    ['not_subscribed', true],
    ['distributor', true],
    ['disabled', false],
  ])('ineligible (%s) shows the reason message and does not load invitees', async (reason, enabled) => {
    getOverview.mockResolvedValue({ ...eligible, enabled, eligible: false, ineligible_reason: reason, aff_code: undefined, invite_link_path: undefined, invited_count: 0 })
    const w = mount(ReferralView, { global: { stubs } })
    await flushPromises()
    expect(w.get('[data-testid="ineligible"]').text()).toContain(`referral.ineligible.${reason}`)
    expect(w.find('[data-testid="invite-code"]').exists()).toBe(false)
    expect(listInvitees).not.toHaveBeenCalled()
  })

  it('ineligible users still see coupons they already own', async () => {
    getOverview.mockResolvedValue({ ...eligible, eligible: false, ineligible_reason: 'distributor', aff_code: undefined, coupons_available: 1 })
    const w = mount(ReferralView, { global: { stubs } })
    await flushPromises()
    expect(w.findAll('[data-testid="coupon-row"]')).toHaveLength(2)
  })
})
