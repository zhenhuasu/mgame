import { defineStore } from 'pinia'

import { login as loginApi, me as meApi } from '@/api/admin'
import { TOKEN_KEY } from '@/api/http'
import type { Admin } from '@/types/admin'

interface AuthState {
  token: string
  admin: Admin | null
  initialized: boolean
}

export const useAuthStore = defineStore('auth', {
  state: (): AuthState => ({
    token: localStorage.getItem(TOKEN_KEY) ?? '',
    admin: null,
    initialized: false,
  }),
  getters: {
    isLoggedIn: (state) => Boolean(state.token),
  },
  actions: {
    async login(username: string, password: string) {
      const result = await loginApi(username, password)
      this.token = result.token
      this.admin = result.admin
      this.initialized = true
      localStorage.setItem(TOKEN_KEY, result.token)
    },
    async ensureLoaded() {
      if (!this.token) {
        this.initialized = true
        return
      }
      if (this.admin) {
        this.initialized = true
        return
      }
      try {
        this.admin = await meApi()
      } catch (error) {
        this.clear()
        throw error
      } finally {
        this.initialized = true
      }
    },
    clear() {
      this.token = ''
      this.admin = null
      this.initialized = true
      localStorage.removeItem(TOKEN_KEY)
    },
    logout() {
      this.clear()
    },
  },
})
