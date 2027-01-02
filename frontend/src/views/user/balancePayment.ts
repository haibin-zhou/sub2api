// 余额支付的幂等键：结果未知（断网、超时、5xx）时重试沿用同一个键，服务端只扣一次款。
export const BALANCE_PAYMENT_METHOD = 'balance'

const ATTEMPT_STORAGE_KEY = 'payment.balance.attempt'

interface BalanceAttempt {
  fingerprint: string
  key: string
}

// 409 表示同一个键的请求仍在处理或处于退避期，并不代表没扣款
const INDEFINITE_REASONS = new Set(['IDEMPOTENCY_IN_PROGRESS', 'IDEMPOTENCY_RETRY_BACKOFF'])

let memoryAttempt: BalanceAttempt | null = null

function readAttempt(): BalanceAttempt | null {
  try {
    return JSON.parse(window.sessionStorage.getItem(ATTEMPT_STORAGE_KEY) || 'null') ?? memoryAttempt
  } catch {
    return memoryAttempt
  }
}

function newKey(): string {
  const random = globalThis.crypto?.randomUUID?.()
    ?? `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}-${Math.random().toString(36).slice(2)}`
  return `balance-pay-${random}`
}

/** 同一套参数返回上次的键；套餐、券或续费席位变化则换新键 */
export function balanceIdempotencyKey(fingerprint: string): string {
  const previous = readAttempt()
  if (previous?.fingerprint === fingerprint) return previous.key
  memoryAttempt = { fingerprint, key: newKey() }
  try {
    window.sessionStorage.setItem(ATTEMPT_STORAGE_KEY, JSON.stringify(memoryAttempt))
  } catch {
    // 仅内存保存
  }
  return memoryAttempt.key
}

export function clearBalanceAttempt(): void {
  memoryAttempt = null
  try {
    window.sessionStorage.removeItem(ATTEMPT_STORAGE_KEY)
  } catch {
    // ignore
  }
}

/** 服务端给出了明确的 4xx 结论（没有扣款，可以换新键） */
export function isDefiniteRejection(err: unknown): boolean {
  const { status, reason } = (err ?? {}) as { status?: number; reason?: string }
  if (!status || status < 400 || status >= 500 || status === 408 || status === 429) return false
  return !reason || !INDEFINITE_REASONS.has(reason)
}

const RETRY_DELAYS_MS = [1000, 2000]

/**
 * 结果未知时用同一个键自动再问两次：请求很可能已扣款成功，只是回应丢了。
 * 不能留给用户刷新后重来，那时券已被占用、参数变化会换新键，可能买成两单。
 */
export async function submitUntilAnswered<T>(send: () => Promise<T>): Promise<T> {
  for (const delay of RETRY_DELAYS_MS) {
    try {
      return await send()
    } catch (err: unknown) {
      if (isDefiniteRejection(err)) throw err
      await new Promise((resolve) => setTimeout(resolve, delay))
    }
  }
  return send()
}
