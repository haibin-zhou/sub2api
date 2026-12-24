import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import RenewalRuleField from '../RenewalRuleField.vue'
import CommissionKindTag from '../CommissionKindTag.vue'
import { formatRenewal, parseRenewal, sameRenewal, toRenewalForm } from '../renewal'

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) => (params ? `${key}:${JSON.stringify(params)}` : key),
    }),
  }
})

const t = (key: string, params?: Record<string, unknown>) => (params ? `${key}:${JSON.stringify(params)}` : key)
const percent = (v: number) => ({ mode: 'percent' as const, low_usd: null, high_usd: null, percent: v })
const fixed = (low: number, high: number) => ({ mode: 'fixed' as const, low_usd: low, high_usd: high, percent: null })
const form = (patch: object) => ({ ...toRenewalForm(null), ...patch })

describe('renewal helpers', () => {
  it('maps follow-default to null and drops fields of other modes', () => {
    expect(parseRenewal(form({ mode: 'default' }))).toEqual({ rule: null })
    expect(parseRenewal(form({ mode: 'fixed', low: '3', high: '6', percent: '9' }))).toEqual({ rule: fixed(3, 6) })
    expect(parseRenewal(form({ mode: 'percent', low: '3', percent: '10.55' }))).toEqual({ rule: percent(10.55) })
  })

  it('checks range and decimals', () => {
    for (const bad of ['', '-1', '1.234', '100.01']) {
      expect(parseRenewal(form({ mode: 'percent', percent: bad })).error).toBe('invalid')
    }
    expect(parseRenewal(form({ mode: 'fixed', low: '1000', high: '1000.01' })).error).toBe('invalid')
    expect(parseRenewal(form({ mode: 'fixed', low: '1', high: '' })).error).toBe('invalid')
  })

  it('caps only when the mode matches', () => {
    expect(parseRenewal(form({ mode: 'percent', percent: '11' }), percent(10)).error).toBe('exceeded')
    expect(parseRenewal(form({ mode: 'fixed', low: '3', high: '7' }), fixed(3, 6)).error).toBe('exceeded')
    expect(parseRenewal(form({ mode: 'percent', percent: '50' }), fixed(3, 6)).error).toBeUndefined()
  })

  it('compares rules and formats them', () => {
    expect(sameRenewal(undefined, { mode: 'none', low_usd: null, high_usd: null, percent: null })).toBe(true)
    expect(sameRenewal(percent(10), percent(9))).toBe(false)
    expect(formatRenewal(t, percent(10))).toBe('distribution.renewal.summary.percent:{"percent":10}')
    expect(formatRenewal(t, fixed(3, 6))).toBe('distribution.renewal.summary.fixed:{"low":"$3","high":"$6"}')
    expect(formatRenewal(t, fixed(3, 6), true)).toContain('fixedCompact')
    expect(formatRenewal(t, null)).toBe('distribution.renewal.summary.none')
  })
})

describe('RenewalRuleField', () => {
  const mountField = (props: Record<string, unknown>) =>
    mount(RenewalRuleField, { props: { modelValue: toRenewalForm(null), label: 'L', ...props } })
  const options = (w: ReturnType<typeof mountField>) => w.findAll('option').map((o) => o.attributes('value'))

  it('offers follow-default only when allowed', () => {
    expect(options(mountField({}))).toEqual(['none', 'fixed', 'percent'])
    expect(options(mountField({ allowDefault: true }))).toEqual(['default', 'none', 'fixed', 'percent'])
  })

  it('shows the inputs of the chosen mode and emits changes', async () => {
    const w = mountField({})
    await w.get('[data-testid="renewal-mode"]').setValue('percent')
    expect(w.emitted('update:modelValue')![0][0]).toMatchObject({ mode: 'percent' })
    await w.setProps({ modelValue: form({ mode: 'percent' }), hkdPerUsd: 7.82 })
    expect(w.find('[data-testid="renewal-low"]').exists()).toBe(false)
    expect(w.get('[data-testid="renewal-hint"]').text()).toContain('"rate":7.82')
    await w.get('[data-testid="renewal-percent"]').setValue('6')
    expect(w.emitted('update:modelValue')![1][0]).toMatchObject({ percent: '6' })
  })

  it('shows the cap for the same mode and a notice for a different one', async () => {
    const w = mountField({ modelValue: form({ mode: 'fixed' }), cap: fixed(3, 6) })
    expect(w.get('[data-testid="renewal-high"]').attributes('max')).toBe('6')
    expect(w.text()).toContain('amountMax.high:{"max":"$6.00"}')
    expect(w.find('[data-testid="renewal-mismatch"]').exists()).toBe(false)
    await w.setProps({ modelValue: form({ mode: 'percent' }) })
    expect(w.find('[data-testid="renewal-mismatch"]').exists()).toBe(true)
  })

  it('disables every control and gives the reason', () => {
    const w = mountField({ modelValue: form({ mode: 'fixed' }), disabledReason: 'why' })
    for (const id of ['mode', 'low', 'high']) {
      expect(w.get(`[data-testid="renewal-${id}"]`).attributes('disabled')).toBeDefined()
    }
    expect(w.get('[data-testid="renewal-disabled"]').text()).toBe('why')
  })
})

describe('CommissionKindTag', () => {
  it('labels first and renewal, hides when unknown', () => {
    expect(mount(CommissionKindTag, { props: { kind: 'first' } }).text()).toBe('distribution.kind.first')
    expect(mount(CommissionKindTag, { props: { kind: 'renewal' } }).text()).toBe('distribution.kind.renewal')
    expect(mount(CommissionKindTag).find('[data-testid="commission-kind"]').exists()).toBe(false)
  })
})
