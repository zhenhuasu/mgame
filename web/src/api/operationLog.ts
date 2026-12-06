import { apiGet } from './http'
import type { OperationLogPage, OperationLogQuery } from '@/types/operationLog'

export function listOperationLogs(query: OperationLogQuery): Promise<OperationLogPage> {
  return apiGet<OperationLogPage>('/api/v1/admin/operation-logs', query)
}
