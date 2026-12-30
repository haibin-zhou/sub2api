/** 待审核用户的路由辅助。 */
export const PENDING_REVIEW_PATH = '/pending-review'
export const PENDING_REVIEW_EVENT = 'user-pending-review'
export const PENDING_REVIEW_CODE = 'USER_PENDING_REVIEW'
export const APPROVED_DEFAULT_PATH = '/purchase?tab=subscription'

// 这些页面是登录/注册的默认落点，不代表用户原本想去的地方
const IGNORED_PATHS = ['/', '/dashboard', '/login', '/register', '/email-verify', PENDING_REVIEW_PATH]

/** 只接受站内相对路径；其余返回空串。 */
export function sanitizeReturnPath(raw: unknown): string {
  const value = Array.isArray(raw) ? raw[0] : raw
  if (typeof value !== 'string') return ''
  if (!value.startsWith('/') || value.startsWith('//') || value.startsWith('/\\')) return ''
  const path = value.split(/[?#]/)[0]
  return IGNORED_PATHS.includes(path) ? '' : value
}

export function pendingReviewLocation(from?: string): { path: string; query?: { redirect: string } } {
  const redirect = sanitizeReturnPath(from)
  return redirect ? { path: PENDING_REVIEW_PATH, query: { redirect } } : { path: PENDING_REVIEW_PATH }
}
