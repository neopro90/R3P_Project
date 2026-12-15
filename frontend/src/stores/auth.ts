import { defineStore } from 'pinia'
import { ref } from 'vue'
import { ApiError, apiRequest } from '@/services/api'

interface SessionStatus {
  authenticated: boolean
}

export const useAuthStore = defineStore('auth', () => {
  const authenticated = ref(false)
  const checking = ref(true)
  const error = ref<string | null>(null)
  const notice = ref<string | null>(null)

  async function checkSession() {
    checking.value = true
    try {
      const session = await apiRequest<SessionStatus>('/auth/session')
      authenticated.value = session.authenticated
      error.value = null
    } catch (cause) {
      authenticated.value = false
      error.value = cause instanceof ApiError && cause.status === 401
        ? null
        : cause instanceof Error ? cause.message : 'Không thể kiểm tra phiên đăng nhập của router.'
    } finally {
      checking.value = false
    }
  }

  async function login(credentials: string | { username?: string; password?: string }) {
    error.value = null
    notice.value = null
    const payload = typeof credentials === 'string'
      ? { token: credentials }
      : credentials
    try {
      await apiRequest<SessionStatus>('/auth/session', {
        method: 'POST',
        body: JSON.stringify(payload),
      })
      authenticated.value = true
    } catch (cause) {
      error.value = cause instanceof Error ? cause.message : 'Đăng nhập thất bại.'
      throw cause
    }
  }

  async function logout() {
    error.value = null
    try {
      await apiRequest<SessionStatus>('/auth/session', { method: 'DELETE' })
    } catch (cause) {
      error.value = cause instanceof Error ? cause.message : 'Đăng xuất thất bại.'
      throw cause
    } finally {
      authenticated.value = false
    }
  }

  function clearSession() {
    authenticated.value = false
  }

  return { authenticated, checking, error, notice, checkSession, login, logout, clearSession }
})
