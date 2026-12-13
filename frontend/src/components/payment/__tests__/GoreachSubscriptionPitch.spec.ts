import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import GoreachSubscriptionPitch from '../GoreachSubscriptionPitch.vue'
import {
  GOREACH_ADVANTAGES,
  GOREACH_AFTER_SALES,
  GOREACH_COMPARE_ROWS,
  GOREACH_FAQS,
  GOREACH_HOW_STEPS,
  GOREACH_INTRO,
} from '@/components/home/goreachContent'

describe('GoreachSubscriptionPitch', () => {
  it('intro 区展示价值主张与全部核心卖点', () => {
    const w = mount(GoreachSubscriptionPitch, { props: { section: 'intro' } })
    expect(w.find('[data-testid="goreach-pitch-intro"]').exists()).toBe(true)
    expect(w.text()).toContain(GOREACH_INTRO.title)
    expect(w.text()).toContain(GOREACH_INTRO.sub)
    for (const a of GOREACH_ADVANTAGES) expect(w.text()).toContain(a.title)
  })

  it('details 区展示质保服务与售后规则（分担比例、公式、二选一、示例、例外、脚注）', () => {
    const w = mount(GoreachSubscriptionPitch, { props: { section: 'details' } })
    const svc = w.get('[data-testid="goreach-pitch-service"]')
    expect(svc.text()).toContain('质保服务与售后规则')
    expect(svc.text()).toContain('分担比例')
    for (const line of GOREACH_AFTER_SALES.share.lines) expect(svc.text()).toContain(line)
    expect(svc.text()).toContain(GOREACH_AFTER_SALES.refund.formula)
    expect(svc.text()).toContain(GOREACH_AFTER_SALES.reseat.formula)
    expect(svc.text()).toContain('退款与补席二选一，每笔订单仅限补席一次。')
    expect(svc.text()).toContain(GOREACH_AFTER_SALES.example.refund)
    expect(svc.text()).toContain(GOREACH_AFTER_SALES.example.reseat)
    for (const item of GOREACH_AFTER_SALES.exclusions.items) expect(svc.text()).toContain(item)
    for (const f of GOREACH_AFTER_SALES.footnotes) expect(svc.text()).toContain(f)
  })

  it('details 区展示政策风险、对比表、使用方式与常见问题', () => {
    const w = mount(GoreachSubscriptionPitch, { props: { section: 'details' } })
    expect(w.text()).toContain('上游政策风险')
    expect(w.findAll('table tbody tr')).toHaveLength(GOREACH_COMPARE_ROWS.length)
    for (const s of GOREACH_HOW_STEPS) expect(w.text()).toContain(s.title)
    expect(w.findAll('details')).toHaveLength(GOREACH_FAQS.length)
    expect(w.text()).not.toContain('25%')
  })

  it('confirm 区在付款前列出权益与新的售后须知', () => {
    const w = mount(GoreachSubscriptionPitch, { props: { section: 'confirm' } })
    expect(w.text()).toContain('订阅后你将获得')
    expect(w.findAll('li')).toHaveLength(GOREACH_ADVANTAGES.length)
    expect(w.text()).toContain('质保服务与售后规则')
    expect(w.text()).not.toContain('25%')
  })
})
