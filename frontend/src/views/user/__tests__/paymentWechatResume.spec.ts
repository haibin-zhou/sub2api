import { describe, expect, it } from 'vitest'
import { parseWechatResumeRoute, saveWechatResumeCoupons, stripWechatResumeQuery, takeWechatResumeCoupons } from '../paymentWechatResume'

describe('parseWechatResumeRoute', () => {
  it('prefers the opaque resume token over legacy openid query params', () => {
    expect(parseWechatResumeRoute({
      wechat_resume: '1',
      wechat_resume_token: 'resume-token-123',
      openid: 'openid-123',
      payment_type: 'wxpay',
      amount: '12.5',
      order_type: 'subscription',
      plan_id: '7',
    }, [], 88)).toEqual({
      wechatResumeToken: 'resume-token-123',
      paymentType: 'wxpay',
      orderType: 'subscription',
      orderAmount: 0,
      planId: 7,
    })
  })

  it('falls back to legacy openid-based resume when opaque token is absent', () => {
    expect(parseWechatResumeRoute({
      wechat_resume: '1',
      openid: 'openid-123',
      payment_type: 'wxpay',
      amount: '12.5',
      order_type: 'balance',
    }, [], 88)).toEqual({
      openid: 'openid-123',
      paymentType: 'wxpay',
      orderType: 'balance',
      orderAmount: 12.5,
      planId: undefined,
    })
  })
})

describe('stripWechatResumeQuery', () => {
  it('removes both opaque-token and legacy resume params from the route query', () => {
    expect(stripWechatResumeQuery({
      foo: 'bar',
      wechat_resume: '1',
      wechat_resume_token: 'resume-token-123',
      openid: 'openid-123',
      payment_type: 'wxpay',
      amount: '12.5',
      order_type: 'subscription',
      plan_id: '7',
      state: 'state-123',
      scope: 'snsapi_base',
    })).toEqual({
      foo: 'bar',
    })
  })
})

describe('wechat resume coupon handoff', () => {
  it('stores coupon ids for a plan and hands them back once', () => {
    const storage = window.sessionStorage
    storage.clear()
    saveWechatResumeCoupons(storage, 7, [12, 11])
    expect(takeWechatResumeCoupons(storage, 8)).toEqual([])
    saveWechatResumeCoupons(storage, 7, [12, 11])
    expect(takeWechatResumeCoupons(storage, 7)).toEqual([11, 12])
    expect(takeWechatResumeCoupons(storage, 7)).toEqual([])
  })

  it('clears the handoff when no coupons are selected and ignores corrupt data', () => {
    const storage = window.sessionStorage
    saveWechatResumeCoupons(storage, 7, [11])
    saveWechatResumeCoupons(storage, 7, [])
    expect(takeWechatResumeCoupons(storage, 7)).toEqual([])
    storage.setItem('payment_wechat_resume_coupons', '{bad')
    expect(takeWechatResumeCoupons(storage, 7)).toEqual([])
  })
})
