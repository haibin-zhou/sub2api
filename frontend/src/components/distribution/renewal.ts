import type { RenewalMode, RenewalRule } from '@/api/distributor'

/** 续订返佣表单状态；`default` = 跟随默认（提交时为 null）。 */
export interface RenewalForm {
  mode: RenewalMode | 'default'
  low: string
  high: string
  percent: string
}

export type RenewalError = 'invalid' | 'exceeded'

export const RENEWAL_MAX_USD = 1000
export const RENEWAL_MAX_PERCENT = 100

export function toRenewalForm(
  rule: RenewalRule | null | undefined,
  fallback: RenewalForm['mode'] = 'none'
): RenewalForm {
  return {
    mode: rule?.mode ?? fallback,
    low: String(rule?.low_usd ?? ''),
    high: String(rule?.high_usd ?? ''),
    percent: String(rule?.percent ?? '')
  }
}

/**
 * 校验表单并生成接口对象。`cap` 为上级规则：仅方式相同时限制数值上限。
 */
export function parseRenewal(
  form: RenewalForm,
  cap?: RenewalRule | null
): { rule: RenewalRule | null; error?: undefined } | { rule?: undefined; error: RenewalError } {
  if (form.mode === 'default') return { rule: null }
  const rule: RenewalRule = { mode: form.mode, low_usd: null, high_usd: null, percent: null }
  if (form.mode === 'none') return { rule }
  const same = cap?.mode === form.mode ? cap : null
  const fields =
    form.mode === 'fixed'
      ? ([
          ['low_usd', form.low, RENEWAL_MAX_USD, same?.low_usd],
          ['high_usd', form.high, RENEWAL_MAX_USD, same?.high_usd]
        ] as const)
      : ([['percent', form.percent, RENEWAL_MAX_PERCENT, same?.percent]] as const)
  for (const [key, raw, max, limit] of fields) {
    const text = raw.trim()
    if (!/^\d+(\.\d{1,2})?$/.test(text) || Number(text) > max) return { error: 'invalid' }
    if (limit != null && Number(text) > limit) return { error: 'exceeded' }
    rule[key] = Number(text)
  }
  return { rule }
}

export function sameRenewal(a: RenewalRule | null | undefined, b: RenewalRule | null | undefined): boolean {
  const key = (r: RenewalRule | null | undefined) => {
    if (r?.mode === 'fixed') return `fixed:${r.low_usd}:${r.high_usd}`
    if (r?.mode === 'percent') return `percent:${r.percent}`
    return 'none'
  }
  return key(a) === key(b)
}

/** 规则的一行摘要。`compact` 用于窄列表：固定金额省略「低档 / 高档」。 */
export function formatRenewal(
  t: (key: string, params?: Record<string, unknown>) => string,
  rule: RenewalRule | null | undefined,
  compact = false
): string {
  if (rule?.mode === 'percent') return t('distribution.renewal.summary.percent', { percent: rule.percent ?? 0 })
  if (rule?.mode === 'fixed') {
    const key = compact ? 'fixedCompact' : 'fixed'
    return t(`distribution.renewal.summary.${key}`, { low: `$${rule.low_usd ?? 0}`, high: `$${rule.high_usd ?? 0}` })
  }
  return t('distribution.renewal.summary.none')
}
