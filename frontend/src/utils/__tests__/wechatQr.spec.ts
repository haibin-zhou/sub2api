import { describe, expect, it, vi } from 'vitest'
import { dataUrlByteLength, encodeWithinLimit, isSafeQrDataUrl, QR_MAX_BYTES } from '../wechatQr'
import { sanitizeReturnPath } from '../pendingReview'

const url = (bytes: number) => `data:image/png;base64,${'A'.repeat(Math.ceil(bytes / 3) * 4)}`

describe('wechatQr', () => {
  it('accepts only bitmap data URLs', () => {
    expect(isSafeQrDataUrl(url(3))).toBe(true)
    expect(isSafeQrDataUrl('data:image/svg+xml;base64,AAAA')).toBe(false)
    expect(isSafeQrDataUrl('https://example.com/a.png')).toBe(false)
    expect(isSafeQrDataUrl('data:image/png;base64,AAAA" onerror="x')).toBe(false)
  })

  it('shrinks until the decoded size is within the limit', () => {
    expect(dataUrlByteLength('data:image/png;base64,QUI=')).toBe(2)
    const render = vi.fn((side: number) => url(side > 400 ? QR_MAX_BYTES + 3 : 1000))
    expect(encodeWithinLimit(render)).toBe(url(1000))
    expect(render.mock.calls[0][0]).toBe(600)
    expect(encodeWithinLimit(() => url(QR_MAX_BYTES + 3))).toBe('')
  })
})

describe('sanitizeReturnPath', () => {
  it('keeps only meaningful in-site paths', () => {
    expect(sanitizeReturnPath('/purchase?plan=1')).toBe('/purchase?plan=1')
    for (const bad of ['//evil.com', '/\\evil.com', 'https://evil.com', '/dashboard', '/pending-review', undefined]) {
      expect(sanitizeReturnPath(bad)).toBe('')
    }
  })
})
