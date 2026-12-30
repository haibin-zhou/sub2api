/** 微信二维码：仅接受位图 data URL，客户端压缩到后端限制以内。 */
export const QR_MAX_BYTES = 300 * 1024
export const QR_MAX_SIDE = 600
export const QR_MAX_INPUT_BYTES = 10 * 1024 * 1024
export const QR_ACCEPT_TYPES = ['image/png', 'image/jpeg', 'image/webp']

const SAFE_QR = /^data:image\/(png|jpeg|webp);base64,[A-Za-z0-9+/]+={0,2}$/

export function isSafeQrDataUrl(value: unknown): value is string {
  return typeof value === 'string' && SAFE_QR.test(value)
}

export function dataUrlByteLength(dataUrl: string): number {
  const base64 = dataUrl.slice(dataUrl.indexOf(',') + 1)
  const padding = base64.endsWith('==') ? 2 : base64.endsWith('=') ? 1 : 0
  return Math.floor((base64.length * 3) / 4) - padding
}

export type QrRenderer = (maxSide: number, type: 'image/png' | 'image/jpeg', quality?: number) => string

/** 依次缩小尺寸与质量，返回第一个满足大小限制的结果；都不满足返回空串。 */
export function encodeWithinLimit(render: QrRenderer): string {
  for (const side of [QR_MAX_SIDE, 480, 360]) {
    const attempts: [type: 'image/png' | 'image/jpeg', quality?: number][] = [
      ['image/png'],
      ['image/jpeg', 0.92],
      ['image/jpeg', 0.8]
    ]
    for (const [type, quality] of attempts) {
      const url = render(side, type, quality)
      if (isSafeQrDataUrl(url) && dataUrlByteLength(url) <= QR_MAX_BYTES) return url
    }
  }
  return ''
}

function loadImage(file: File): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onerror = () => reject(new Error('read failed'))
    reader.onload = () => {
      const img = new Image()
      img.onload = () => resolve(img)
      img.onerror = () => reject(new Error('decode failed'))
      img.src = String(reader.result)
    }
    reader.readAsDataURL(file)
  })
}

export async function compressQrImage(file: File): Promise<string> {
  const img = await loadImage(file)
  return encodeWithinLimit((maxSide, type, quality) => {
    const scale = Math.min(1, maxSide / Math.max(img.naturalWidth, img.naturalHeight))
    const canvas = document.createElement('canvas')
    canvas.width = Math.max(1, Math.round(img.naturalWidth * scale))
    canvas.height = Math.max(1, Math.round(img.naturalHeight * scale))
    const ctx = canvas.getContext('2d')
    if (!ctx) return ''
    // 透明底转成白底，避免二维码变黑
    ctx.fillStyle = '#ffffff'
    ctx.fillRect(0, 0, canvas.width, canvas.height)
    ctx.drawImage(img, 0, 0, canvas.width, canvas.height)
    return canvas.toDataURL(type, quality)
  })
}
