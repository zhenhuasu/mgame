import type { PageResult } from './common'

export interface OperationLog {
  id: string
  admin_id?: string
  username?: string
  action: string
  method: string
  path: string
  route?: string
  target_id?: string
  ip: string
  request_id?: string
  status: number
  success: boolean
  message?: string
  created_at: string
}

export type OperationLogPage = PageResult<OperationLog>

export interface OperationLogQuery {
  page: number
  page_size: number
  username?: string
  action?: string
  from?: string
  to?: string
  success?: boolean
}
