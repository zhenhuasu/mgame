import { apiGet, apiPost } from './http'
import type { Admin, LoginResult } from '@/types/admin'

export function login(username: string, password: string): Promise<LoginResult> {
  return apiPost<LoginResult>('/api/v1/admin/login', { username, password })
}

export function me(): Promise<Admin> {
  return apiGet<Admin>('/api/v1/admin/me')
}
