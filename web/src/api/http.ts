import axios, { type AxiosError, type AxiosRequestConfig } from 'axios'
import { ElMessage } from 'element-plus'

import type { ApiResponse } from '@/types/common'

export const TOKEN_KEY = 'mgame_gm_token'

let unauthorizedHandler: (() => void) | undefined

export function setUnauthorizedHandler(handler: () => void) {
  unauthorizedHandler = handler
}

const http = axios.create({
  baseURL: import.meta.env.VITE_API_BASE_URL ?? '',
  timeout: 15000,
})

http.interceptors.request.use((config) => {
  const token = localStorage.getItem(TOKEN_KEY)
  if (token) {
    config.headers.Authorization = `Bearer ${token}`
  }
  return config
})

http.interceptors.response.use(
  (response) => response,
  (error: AxiosError<ApiResponse<unknown>>) => {
    const status = error.response?.status
    const isLogin = error.config?.url?.includes('/admin/login')
    let message = error.response?.data?.message || error.message || '请求失败'
    if (status === 401 && !isLogin) {
      message = '登录已过期，请重新登录'
      unauthorizedHandler?.()
    }
    ElMessage.error(message)
    return Promise.reject(new Error(message))
  },
)

async function request<T>(config: AxiosRequestConfig): Promise<T> {
  const response = await http.request<ApiResponse<T>>(config)
  if (response.status === 204) {
    return undefined as T
  }
  const body = response.data
  if (body.code !== 0) {
    ElMessage.error(body.message || '请求失败')
    throw new Error(body.message || '请求失败')
  }
  return body.data as T
}

export function apiGet<T>(url: string, params?: object): Promise<T> {
  return request<T>({ method: 'GET', url, params })
}

export function apiPost<T>(url: string, data?: object): Promise<T> {
  return request<T>({ method: 'POST', url, data })
}

export function apiPut<T>(url: string, data?: object): Promise<T> {
  return request<T>({ method: 'PUT', url, data })
}

export function apiDelete(url: string): Promise<void> {
  return request<void>({ method: 'DELETE', url })
}
