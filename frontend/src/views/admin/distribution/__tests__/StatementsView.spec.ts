import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import StatementsView from '../StatementsView.vue'

const api = vi.hoisted(() => ({
  listStatements: vi.fn(),
  listDistributors: vi.fn(),
  getStatement: vi.fn(),
  addAdjustment: vi.fn(),
  confirmStatement: vi.fn(),
  confirmBatch: vi.fn(),
  exportStatements: vi.fn(),
  runSettlement: vi.fn(),
}))
const { showError, showSuccess, showWarning } = vi.hoisted(() => ({ showError: vi.fn(), showSuccess: vi.fn(), showWarning: vi.fn() }))

vi.mock('@/api/admin/distributors', () => ({ distributorsAdminAPI: api, default: api }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess, showWarning }) }))
vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) => (params ? `${key}:${JSON.stringify(params)}` : key),
    }),
  }
})

const stubs = {
  AppLayout: { template: '<div><slot /></div>' },
  Pagination: true,
  LoadingSpinner: true,
  Icon: true,
  BaseDialog: { props: ['show', 'title'], template: '<div v-if="show" data-testid="dialog"><slot /><slot name="footer" /></div>' },
  ConfirmDialog: {
    props: ['show', 'title', 'message'],
    emits: ['confirm', 'cancel'],
    template: '<div v-if="show" data-testid="confirm-dialog"><span data-testid="confirm-message">{{ message }}</span><button data-testid="confirm-ok" @click="$emit(\'confirm\')" /></div>',
  },
}

const mk = (id: number, status: string) => ({
  id, distributor_id: 1, distributor_email: `d${id}@x.com`, period: '2026-12', settle_date: '2026-12-31',
  commission_count: 2, commission_usd: 15, adjustment_usd: 0, total_usd: 15, adjustments: [], status,
  paid_at: status === 'paid' ? '2026-12-31T00:00:00Z' : null, balance_record_id: null,
})

describe('StatementsView', () => {
  beforeEach(() => {
    Object.values(api).forEach((m) => m.mockReset())
    for (const m of [showError, showSuccess, showWarning]) m.mockReset()
    api.listDistributors.mockResolvedValue({ items: [], total: 0 })
    api.listStatements.mockResolvedValue({ items: [mk(1, 'unpaid'), mk(2, 'paid'), mk(3, 'unpaid')], total: 3, page: 1, page_size: 20, pages: 1 })
  })

  it('only unpaid rows are confirmable', async () => {
    const w = mount(StatementsView, { global: { stubs } })
    await flushPromises()
    const rows = w.findAll('[data-testid="statement-row"]')
    expect(rows).toHaveLength(3)
    expect(rows[0].find('[data-testid="confirm-btn"]').exists()).toBe(true)
    expect(rows[1].find('[data-testid="confirm-btn"]').exists()).toBe(false)
    expect(rows[1].find('[data-testid="select-row"]').exists()).toBe(false)
    expect(rows[0].text()).toContain('$15.00')
  })

  it('confirm dialog states the amount and email, and confirms on OK', async () => {
    api.confirmStatement.mockResolvedValue(mk(1, 'paid'))
    const w = mount(StatementsView, { global: { stubs } })
    await flushPromises()
    await w.findAll('[data-testid="confirm-btn"]')[0].trigger('click')
    const msg = w.get('[data-testid="confirm-message"]').text()
    expect(msg).toContain('d1@x.com')
    expect(msg).toContain('$15.00')
    await w.get('[data-testid="confirm-ok"]').trigger('click')
    await flushPromises()
    expect(api.confirmStatement).toHaveBeenCalledWith(1)
    expect(showSuccess).toHaveBeenCalled()
  })

  it('batch confirm sends selected ids and summarises failures', async () => {
    api.confirmBatch.mockResolvedValue({
      results: [
        { id: 1, success: true, total_usd: 15 },
        { id: 3, success: false, reason: 'DISTRIBUTOR_STATEMENT_NOT_UNPAID', message: 'x' },
      ],
      succeeded: 1,
      failed: 1,
    })
    const w = mount(StatementsView, { global: { stubs } })
    await flushPromises()
    const boxes = w.findAll('[data-testid="select-row"]')
    expect(boxes).toHaveLength(2)
    await boxes[0].setValue(true)
    await boxes[1].setValue(true)
    await w.get('[data-testid="batch-confirm-btn"]').trigger('click')
    await w.get('[data-testid="confirm-ok"]').trigger('click')
    await flushPromises()
    expect(api.confirmBatch).toHaveBeenCalledWith([1, 3])
    expect(w.get('[data-testid="batch-result"]').text()).toContain('"succeeded":1')
    expect(w.get('[data-testid="batch-result"]').text()).toContain('"failed":1')
    expect(w.findAll('[data-testid="batch-failure"]')).toHaveLength(1)
    expect(w.get('[data-testid="batch-failure"]').text()).toContain('admin.distribution.errors.DISTRIBUTOR_STATEMENT_NOT_UNPAID')
  })

  it('adjustment requires a reason, accepts negative amounts', async () => {
    api.addAdjustment.mockResolvedValue({ ...mk(1, 'unpaid'), adjustment_usd: -1, total_usd: 14 })
    const w = mount(StatementsView, { global: { stubs } })
    await flushPromises()
    await w.findAll('[data-testid="adjust-btn"]')[0].trigger('click')
    await w.get('[data-testid="adjust-amount"]').setValue('-1')
    await w.get('[data-testid="adjust-submit"]').trigger('click')
    expect(api.addAdjustment).not.toHaveBeenCalled()
    await w.get('[data-testid="adjust-reason"]').setValue('扣款')
    await w.get('[data-testid="adjust-submit"]').trigger('click')
    await flushPromises()
    expect(api.addAdjustment).toHaveBeenCalledWith(1, -1, '扣款')
  })

  it('expanding a row loads detail items and adjustments', async () => {
    api.getStatement.mockResolvedValue({
      ...mk(1, 'unpaid'),
      adjustments: [{ amount_usd: -1, reason: '手续费', by: 1, at: '2026-12-02T00:00:00Z' }],
      items: [{ id: 11, invitee_email: 'i@x.com', plan_name: 'Pro', tier: 'low', amount_usd: 5, status: 'billed', kind: 'renewal', order_completed_at: '2026-11-01T00:00:00Z', eligible_at: '2026-12-01T00:00:00Z' }],
    })
    const w = mount(StatementsView, { global: { stubs } })
    await flushPromises()
    await w.findAll('[data-testid="expand-btn"]')[0].trigger('click')
    await flushPromises()
    expect(api.getStatement).toHaveBeenCalledWith(1)
    const detail = w.get('[data-testid="statement-detail"]')
    expect(detail.text()).toContain('i@x.com')
    expect(detail.text()).toContain('手续费')
    expect(w.get('[data-testid="commission-kind"]').text()).toBe('distribution.kind.renewal')
  })

  it('F2: manual settlement date is empty by default (today Beijing) and asks for confirmation', async () => {
    api.runSettlement.mockResolvedValue({ period: '2026-12', settle_date: '2026-12-13', statements: 2, billed: 4, voided: 1, partial_failure: true, error: 'boom' })
    const w = mount(StatementsView, { global: { stubs } })
    await flushPromises()
    expect((w.get('[data-testid="settle-date"]').element as HTMLInputElement).value).toBe('')
    await w.get('[data-testid="run-settlement-btn"]').trigger('click')
    await flushPromises()
    expect(api.runSettlement).not.toHaveBeenCalled()
    expect(w.get('[data-testid="confirm-message"]').text()).toContain('admin.distribution.statements.todayBeijing')
    await w.get('[data-testid="confirm-ok"]').trigger('click')
    await flushPromises()
    expect(api.runSettlement).toHaveBeenCalledTimes(1)
    expect(api.runSettlement.mock.calls[0][0]).toBeUndefined()
    expect(showWarning).toHaveBeenCalledTimes(1)
    expect(showWarning.mock.calls[0][0]).toContain('boom')
    expect(showWarning.mock.calls[0][0]).toContain('"billed":4')
  })

  it('F2: manual settlement with an explicit date names it in the confirmation', async () => {
    api.runSettlement.mockResolvedValue({ period: '2026-12', settle_date: '2026-12-10', statements: 0, billed: 0, voided: 0, partial_failure: false })
    const w = mount(StatementsView, { global: { stubs } })
    await flushPromises()
    await w.get('[data-testid="settle-date"]').setValue('2026-12-10')
    await w.get('[data-testid="run-settlement-btn"]').trigger('click')
    expect(w.get('[data-testid="confirm-message"]').text()).toContain('2026-12-10')
    expect(api.runSettlement).not.toHaveBeenCalled()
    await w.get('[data-testid="confirm-ok"]').trigger('click')
    await flushPromises()
    expect(api.runSettlement).toHaveBeenCalledWith('2026-12-10')
    expect(showSuccess).toHaveBeenCalled()
  })

  it('F3: batch confirm lists failed statements with mapped reasons in a result dialog', async () => {
    api.confirmBatch.mockResolvedValue({
      results: [
        { id: 1, success: false, reason: 'DISTRIBUTOR_STATEMENT_EMPTY', message: 'empty' },
        { id: 3, success: false, reason: 'SOMETHING_ELSE', message: 'raw backend msg' },
      ],
      succeeded: 0,
      failed: 2,
    })
    const w = mount(StatementsView, { global: { stubs } })
    await flushPromises()
    for (const b of w.findAll('[data-testid="select-row"]')) await b.setValue(true)
    await w.get('[data-testid="batch-confirm-btn"]').trigger('click')
    await w.get('[data-testid="confirm-ok"]').trigger('click')
    await flushPromises()
    const rows = w.findAll('[data-testid="batch-failure"]')
    expect(rows).toHaveLength(2)
    expect(rows[0].text()).toContain('d1@x.com')
    expect(rows[0].text()).toContain('admin.distribution.errors.DISTRIBUTOR_STATEMENT_EMPTY')
    expect(rows[1].text()).toContain('d3@x.com')
    expect(rows[1].text()).toContain('raw backend msg')
  })

  it('F3: single confirm disables the row button in flight and reports the credited total', async () => {
    let resolve!: (v: unknown) => void
    api.confirmStatement.mockReturnValue(new Promise((r) => { resolve = r }))
    const w = mount(StatementsView, { global: { stubs } })
    await flushPromises()
    await w.findAll('[data-testid="confirm-btn"]')[0].trigger('click')
    await w.get('[data-testid="confirm-ok"]').trigger('click')
    await flushPromises()
    expect((w.findAll('[data-testid="confirm-btn"]')[0].element as HTMLButtonElement).disabled).toBe(true)
    resolve({ ...mk(1, 'paid'), adjustment_usd: -1, total_usd: 14 })
    await flushPromises()
    expect(showSuccess).toHaveBeenCalledTimes(1)
    expect(showSuccess.mock.calls[0][0]).toContain('$14.00')
  })

  it('F3: single confirm failure maps the error code', async () => {
    api.confirmStatement.mockRejectedValue({ status: 409, reason: 'DISTRIBUTOR_USER_DELETED', message: 'gone' })
    const w = mount(StatementsView, { global: { stubs } })
    await flushPromises()
    await w.findAll('[data-testid="confirm-btn"]')[0].trigger('click')
    await w.get('[data-testid="confirm-ok"]').trigger('click')
    await flushPromises()
    expect(showError).toHaveBeenCalledWith('admin.distribution.errors.DISTRIBUTOR_USER_DELETED')
  })
})
