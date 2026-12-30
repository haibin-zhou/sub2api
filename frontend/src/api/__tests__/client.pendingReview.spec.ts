import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AxiosError, type InternalAxiosRequestConfig } from 'axios'
import { apiClient } from '@/api/client'

const fail = (status: number, data: unknown) => async (config: InternalAxiosRequestConfig) => {
  throw new AxiosError('failed', 'ERR_BAD_REQUEST', config, {}, { status, statusText: '', headers: {}, config, data })
}

describe('USER_PENDING_REVIEW interceptor', () => {
  const listener = vi.fn()
  beforeEach(() => {
    listener.mockReset()
    window.addEventListener('user-pending-review', listener)
    localStorage.setItem('auth_token', 'token')
  })
  afterEach(() => {
    window.removeEventListener('user-pending-review', listener)
    localStorage.clear()
  })

  it.each([
    [{ code: 'USER_PENDING_REVIEW', message: 'm' }],
    [{ code: 403, reason: 'USER_PENDING_REVIEW', message: 'm' }]
  ])('raises the event and keeps the session (%o)', async (body) => {
    await expect(apiClient.get('/keys', { adapter: fail(403, body) })).rejects.toMatchObject({ status: 403 })
    expect(listener).toHaveBeenCalledTimes(1)
    expect(localStorage.getItem('auth_token')).toBe('token')
  })

  it('ignores other 403s and admin edits of another pending user', async () => {
    await expect(apiClient.get('/keys', { adapter: fail(403, { code: 'FORBIDDEN' }) })).rejects.toBeTruthy()
    await expect(
      apiClient.put('/admin/users/3', {}, { adapter: fail(403, { code: 403, reason: 'USER_PENDING_REVIEW' }) })
    ).rejects.toBeTruthy()
    expect(listener).not.toHaveBeenCalled()
  })
})
