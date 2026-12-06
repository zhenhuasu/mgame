export interface Admin {
  id: string
  username: string
  role: 'super' | 'admin'
  enabled: boolean
  last_login_at?: string
  created_at: string
  updated_at: string
}

export interface LoginResult {
  token: string
  expires_at: string
  admin: Admin
}
