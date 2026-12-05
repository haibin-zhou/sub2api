import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import GoreachSubscriptionPitch from '../GoreachSubscriptionPitch.vue'
import { GOREACH_ADVANTAGES, GOREACH_COMPARE_ROWS } from '@/components/home/goreachContent'

describe('GoreachSubscriptionPitch', () => {
  it('intro 区展示价值主张与全部核心卖点', () => {
    const w = mount(GoreachSubscriptionPitch, { props: { section: 'intro' } })
    expect(w.find('[data-testid="goreach-pitch-intro"]').exists()).toBe(true)
    expect(w.text()).toContain('一人一号')
    for (const a of GOREACH_ADVANTAGES) expect(w.text()).toContain(a.title)
  })

  it('details 区展示对比表、开通提示与退款规则，且不引用首页延伸阅读', () => {
    const w = mount(GoreachSubscriptionPitch, { props: { section: 'details' } })
    expect(w.findAll('tbody tr')).toHaveLength(GOREACH_COMPARE_ROWS.length)
    expect(w.text()).toContain('一周以上')
    expect(w.text()).toContain('25%')
    expect(w.text()).not.toContain('延伸阅读')
  })

  it('confirm 区在付款前列出权益与须知', () => {
    const w = mount(GoreachSubscriptionPitch, { props: { section: 'confirm' } })
    expect(w.text()).toContain('订阅后你将获得')
    expect(w.findAll('li')).toHaveLength(GOREACH_ADVANTAGES.length)
    expect(w.text()).toContain('25%')
  })
})
