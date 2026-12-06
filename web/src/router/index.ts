import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'

import { useAuthStore } from '@/stores/auth'

const routes: RouteRecordRaw[] = [
  {
    path: '/login',
    name: 'login',
    component: () => import('@/views/LoginView.vue'),
    meta: { public: true, title: '登录' },
  },
  {
    path: '/',
    component: () => import('@/layouts/AdminLayout.vue'),
    redirect: '/gifts',
    children: [
      {
        path: 'gifts',
        name: 'gifts',
        component: () => import('@/views/GiftView.vue'),
        meta: { title: '礼包管理' },
      },
      {
        path: 'activities',
        name: 'activities',
        component: () => import('@/views/ActivityView.vue'),
        meta: { title: '活动管理' },
      },
      {
        path: 'versions',
        name: 'versions',
        component: () => import('@/views/VersionView.vue'),
        meta: { title: '版本管理' },
      },
      {
        path: 'hot-updates',
        name: 'hot-updates',
        component: () => import('@/views/HotUpdateView.vue'),
        meta: { title: '热更管理' },
      },
      {
        path: 'servers',
        name: 'servers',
        component: () => import('@/views/ServerView.vue'),
        meta: { title: '服务器列表' },
      },
      {
        path: 'operation-logs',
        name: 'operation-logs',
        component: () => import('@/views/OperationLogView.vue'),
        meta: { title: '操作日志' },
      },
    ],
  },
  { path: '/:pathMatch(.*)*', redirect: '/gifts' },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
})

router.beforeEach(async (to) => {
  const auth = useAuthStore()
  if (to.meta.public) {
    if (auth.isLoggedIn) {
      try {
        await auth.ensureLoaded()
        return { path: '/gifts' }
      } catch {
        return true
      }
    }
    return true
  }
  try {
    await auth.ensureLoaded()
  } catch {
    return { path: '/login', query: { redirect: to.fullPath } }
  }
  if (!auth.isLoggedIn) {
    return { path: '/login', query: { redirect: to.fullPath } }
  }
  return true
})

router.afterEach((to) => {
  document.title = to.meta.title ? `${to.meta.title} - MGAME GM` : 'MGAME GM'
})

export default router
