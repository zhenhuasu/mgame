import type { Reward } from './common'

export type GiftStatus = 'draft' | 'published' | 'disabled'
export type ActivityStatus = 'draft' | 'published' | 'ended'

export interface GiftPack {
  id: string
  code: string
  name: string
  rewards: Reward[]
  total: number
  per_role_limit: number
  start_at?: string | null
  end_at?: string | null
  status: GiftStatus
  updated_by?: string
  created_at: string
  updated_at: string
}

export interface ActivitySchedule {
  type: 'fixed' | 'weekly_range' | 'weekly_daily' | 'cycle'
  start_at: string
  end_at: string
  after_open_days: number
  start_weekday: number
  end_weekday: number
  weekdays: number[]
  start_time: string
  end_time: string
  duration_days: number
  interval_days: number
}

export type GiftPayload = Omit<GiftPack, 'id' | 'created_at' | 'updated_at' | 'updated_by'>

export interface ActivityConfig {
  id: string
  activity_id: string
  name: string
  desc: string
  schedule: ActivitySchedule
  condition_type: 'level' | 'login'
  target: number
  rewards: Reward[]
  status: ActivityStatus
  updated_by?: string
  created_at: string
  updated_at: string
}

export type ActivityPayload = Omit<
  ActivityConfig,
  'id' | 'created_at' | 'updated_at' | 'updated_by'
>

export interface ClientVersion {
  id: string
  platform: string
  channel: string
  version: string
  min_version: string
  force_update: boolean
  download_url: string
  notes: string
  enabled: boolean
  published_at: string
  updated_by?: string
  created_at: string
  updated_at: string
}

export type VersionPayload = Omit<
  ClientVersion,
  'id' | 'created_at' | 'updated_at' | 'updated_by'
>

export interface HotUpdate {
  id: string
  platform: string
  channel: string
  version: string
  min_version: string
  url: string
  md5: string
  size: number
  force_update: boolean
  notes: string
  enabled: boolean
  updated_by?: string
  created_at: string
  updated_at: string
}

export type HotUpdatePayload = Omit<
  HotUpdate,
  'id' | 'created_at' | 'updated_at' | 'updated_by'
>
