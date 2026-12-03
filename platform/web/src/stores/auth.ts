import { defineStore } from 'pinia'
import http from '@/api/http'
import type { UserPrincipal } from '@/types'

interface PublicMapConfig {
  provider: string
  tianditu_token: string
}

export const useAuthStore = defineStore('auth', {
  state: () => ({
    token: localStorage.getItem('yulang_token') || '',
    user: null as UserPrincipal | null,
    mapConfig: {
      provider: 'tianditu',
      tianditu_token: '',
    } as PublicMapConfig,
    autoOnboard: true,
    mqttEnabled: false,
  }),
  getters: {
    isLoggedIn: (s) => Boolean(s.token),
    hasPerm: (s) => (perm: string) => {
      if (!s.user) return false
      if (s.user.is_super_admin) return true
      return s.user.permissions.includes(perm)
    },
  },
  actions: {
    async fetchPublicConfig() {
      const data: any = await http.get('/config/public')
      if (data?.map) {
        this.mapConfig = data.map
      }
      this.autoOnboard = Boolean(data?.auto_onboard)
      this.mqttEnabled = Boolean(data?.mqtt_enabled)
    },
    async login(username: string, password: string) {
      const data: any = await http.post('/auth/login', { username, password })
      this.token = data.token
      this.user = data.user
      localStorage.setItem('yulang_token', data.token)
      await this.fetchPublicConfig()
    },
    async fetchMe() {
      if (!this.token) return
      this.user = (await http.get('/auth/me')) as UserPrincipal
      await this.fetchPublicConfig()
    },
    logout() {
      this.token = ''
      this.user = null
      localStorage.removeItem('yulang_token')
    },
  },
})
