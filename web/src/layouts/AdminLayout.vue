<template>
  <el-container class="layout">
    <el-aside width="220px" class="aside">
      <div class="logo">
        <div class="logo-mark">MG</div>
        <div>
          <strong>MGAME GM</strong>
          <span>运营管理后台</span>
        </div>
      </div>
      <el-menu :default-active="route.path" router class="menu">
        <el-menu-item index="/gifts">
          <el-icon><Present /></el-icon>
          <span>礼包管理</span>
        </el-menu-item>
        <el-menu-item index="/activities">
          <el-icon><Calendar /></el-icon>
          <span>活动管理</span>
        </el-menu-item>
        <el-menu-item index="/versions">
          <el-icon><Iphone /></el-icon>
          <span>版本管理</span>
        </el-menu-item>
        <el-menu-item index="/hot-updates">
          <el-icon><Refresh /></el-icon>
          <span>热更管理</span>
        </el-menu-item>
        <el-menu-item index="/servers">
          <el-icon><Monitor /></el-icon>
          <span>服务器列表</span>
        </el-menu-item>
        <el-menu-item index="/operation-logs">
          <el-icon><Document /></el-icon>
          <span>操作日志</span>
        </el-menu-item>
      </el-menu>
    </el-aside>

    <el-container>
      <el-header class="header">
        <div class="page-title">{{ route.meta.title }}</div>
        <el-dropdown trigger="click" @command="onCommand">
          <div class="account">
            <el-avatar :size="30">{{ avatarText }}</el-avatar>
            <span>{{ auth.admin?.username ?? '未登录' }}</span>
            <el-tag v-if="auth.admin" size="small" effect="plain">{{ roleLabel }}</el-tag>
            <el-icon><ArrowDown /></el-icon>
          </div>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="logout" divided>退出登录</el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </el-header>
      <el-main class="main">
        <router-view />
      </el-main>
    </el-container>
  </el-container>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessageBox } from 'element-plus'

import { useAuthStore } from '@/stores/auth'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()

const avatarText = computed(() => (auth.admin?.username ?? '?').slice(0, 1).toUpperCase())
const roleLabel = computed(() => (auth.admin?.role === 'super' ? '超级管理员' : '管理员'))

async function onCommand(command: string) {
  if (command !== 'logout') {
    return
  }
  try {
    await ElMessageBox.confirm('确定退出登录吗？', '提示', {
      type: 'warning',
      confirmButtonText: '退出',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  auth.logout()
  await router.replace('/login')
}
</script>

<style scoped>
.layout {
  min-height: 100%;
}

.aside {
  display: flex;
  flex-direction: column;
  background: #1f2d3d;
}

.logo {
  display: flex;
  gap: 12px;
  align-items: center;
  height: 64px;
  padding: 0 18px;
  color: #fff;
  border-bottom: 1px solid rgba(255, 255, 255, 0.08);
}

.logo-mark {
  display: grid;
  width: 36px;
  height: 36px;
  font-size: 13px;
  font-weight: 700;
  place-items: center;
  background: #409eff;
  border-radius: 9px;
}

.logo strong {
  display: block;
  font-size: 15px;
}

.logo span {
  display: block;
  margin-top: 2px;
  font-size: 11px;
  color: #a8abb2;
}

.menu {
  flex: 1;
  border-right: 0;
  background: transparent;
}

.menu :deep(.el-menu-item) {
  color: #c0c4cc;
}

.menu :deep(.el-menu-item:hover) {
  color: #fff;
  background: rgba(255, 255, 255, 0.06);
}

.menu :deep(.el-menu-item.is-active) {
  color: #fff;
  background: #409eff;
}

.header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  background: #fff;
  border-bottom: 1px solid #ebeef5;
}

.page-title {
  font-size: 18px;
  font-weight: 600;
}

.account {
  display: flex;
  gap: 8px;
  align-items: center;
  cursor: pointer;
}

.main {
  padding: 20px;
  background: #f5f7fa;
}
</style>
