export interface ApiResponse<T> {
  code: number
  message: string
  request_id: string
  data?: T
}

export interface Reward {
  type: 'item' | 'currency'
  id: number
  count: number
}

export interface PageResult<T> {
  items: T[]
  total: number
  page: number
  page_size: number
}
