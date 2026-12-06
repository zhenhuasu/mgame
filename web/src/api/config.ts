import { apiDelete, apiGet, apiPost, apiPut } from './http'
import type {
  ActivityConfig,
  ActivityPayload,
  ClientVersion,
  GiftPack,
  GiftPayload,
  HotUpdate,
  HotUpdatePayload,
  VersionPayload,
} from '@/types/config'

export interface PlatformQuery {
  platform?: string
  channel?: string
}

export const giftApi = {
  list(params?: { status?: string }) {
    return apiGet<GiftPack[]>('/api/v1/admin/gifts', params)
  },
  create(payload: GiftPayload) {
    return apiPost<GiftPack>('/api/v1/admin/gifts', payload)
  },
  update(id: string, payload: GiftPayload) {
    return apiPut<GiftPack>(`/api/v1/admin/gifts/${encodeURIComponent(id)}`, payload)
  },
  remove(id: string) {
    return apiDelete(`/api/v1/admin/gifts/${encodeURIComponent(id)}`)
  },
}

export const activityApi = {
  list(params?: { status?: string }) {
    return apiGet<ActivityConfig[]>('/api/v1/admin/activities', params)
  },
  create(payload: ActivityPayload) {
    return apiPost<ActivityConfig>('/api/v1/admin/activities', payload)
  },
  update(id: string, payload: ActivityPayload) {
    return apiPut<ActivityConfig>(
      `/api/v1/admin/activities/${encodeURIComponent(id)}`,
      payload,
    )
  },
  remove(id: string) {
    return apiDelete(`/api/v1/admin/activities/${encodeURIComponent(id)}`)
  },
}

export const versionApi = {
  list(params?: PlatformQuery) {
    return apiGet<ClientVersion[]>('/api/v1/admin/versions', params)
  },
  create(payload: VersionPayload) {
    return apiPost<ClientVersion>('/api/v1/admin/versions', payload)
  },
  update(id: string, payload: VersionPayload) {
    return apiPut<ClientVersion>(
      `/api/v1/admin/versions/${encodeURIComponent(id)}`,
      payload,
    )
  },
  remove(id: string) {
    return apiDelete(`/api/v1/admin/versions/${encodeURIComponent(id)}`)
  },
}

export const hotUpdateApi = {
  list(params?: PlatformQuery) {
    return apiGet<HotUpdate[]>('/api/v1/admin/hot-updates', params)
  },
  create(payload: HotUpdatePayload) {
    return apiPost<HotUpdate>('/api/v1/admin/hot-updates', payload)
  },
  update(id: string, payload: HotUpdatePayload) {
    return apiPut<HotUpdate>(
      `/api/v1/admin/hot-updates/${encodeURIComponent(id)}`,
      payload,
    )
  },
  remove(id: string) {
    return apiDelete(`/api/v1/admin/hot-updates/${encodeURIComponent(id)}`)
  },
}
