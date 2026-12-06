import { apiGet } from './http'
import type { GameServer } from '@/types/server'

export function listServers(): Promise<GameServer[]> {
  return apiGet<GameServer[]>('/api/v1/admin/servers')
}
