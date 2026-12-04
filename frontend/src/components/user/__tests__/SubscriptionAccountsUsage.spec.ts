import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import SubscriptionAccountsUsage from '../SubscriptionAccountsUsage.vue'
import type { SubscriptionAccountUsage } from '@/types'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) =>
        params ? `${key}(${Object.values(params).join(',')})` : key,
    }),
  }
})

const w = (utilization: number) => ({ utilization, resets_at: null, remaining_seconds: 0 })

const accounts: SubscriptionAccountUsage[] = [
  { index: 1, status: 'exhausted', usage: { five_hour: w(100), seven_day: w(40) } },
  { index: 2, status: 'in_use', usage: { five_hour: w(78), seven_day: w(31) } },
  { index: 3, status: 'exhausted', usage: { five_hour: w(12), seven_day: w(100) } },
  { index: 4, status: 'not_started', usage: { five_hour: w(0), seven_day: w(0) } },
  { index: 5, status: 'not_started', usage: {} },
  { index: 6, status: 'unknown', usage: null },
  { index: 7, status: 'in_use', usage: { seven_day: w(5) } },
]

describe('SubscriptionAccountsUsage', () => {
  it('expands in-use accounts with usage bars and folds the rest by status', async () => {
    const wrapper = mount(SubscriptionAccountsUsage, { props: { accounts } })

    const inUse = wrapper.findAll('[data-testid="account-in-use"]')
    expect(inUse).toHaveLength(2)
    expect(inUse[0].text()).toContain('userSubscriptions.officialUsage.accountLabel(2)')
    expect(inUse[0].text()).toContain('78%')
    expect(inUse[0].findAll('[data-testid="official-usage-bar"]')).toHaveLength(2)
    expect(inUse[1].text()).toContain('userSubscriptions.officialUsage.accountLabel(7)')

    const exhausted = wrapper.get('[data-testid="account-group-exhausted"]')
    expect(exhausted.text()).toContain('userSubscriptions.officialUsage.groupExhausted(2)')
    expect(exhausted.find('[data-testid="account-group-body"]').exists()).toBe(false)

    const notStarted = wrapper.get('[data-testid="account-group-not_started"]')
    expect(notStarted.text()).toContain('userSubscriptions.officialUsage.groupNotStarted(2)')

    const unknown = wrapper.get('[data-testid="account-group-unknown"]')
    expect(unknown.text()).toContain('userSubscriptions.officialUsage.groupUnknown(1)')

    await exhausted.get('button').trigger('click')
    const body = wrapper.get('[data-testid="account-group-exhausted"] [data-testid="account-group-body"]')
    expect(body.text()).toContain('userSubscriptions.officialUsage.accountLabel(1)')
    expect(body.text()).toContain('100%')
    expect(body.text()).toContain('userSubscriptions.officialUsage.accountLabel(3)')
  })

  it('hides empty folded groups', () => {
    const wrapper = mount(SubscriptionAccountsUsage, {
      props: { accounts: [accounts[1], accounts[3]] },
    })
    expect(wrapper.find('[data-testid="account-group-exhausted"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="account-group-unknown"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="account-group-not_started"]').exists()).toBe(true)
  })

  it('shows a hint when no account is currently in use', () => {
    const wrapper = mount(SubscriptionAccountsUsage, { props: { accounts: [accounts[0], accounts[3]] } })
    expect(wrapper.findAll('[data-testid="account-in-use"]')).toHaveLength(0)
    expect(wrapper.text()).toContain('userSubscriptions.officialUsage.noAccountInUse')
  })
})
