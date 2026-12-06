<template>
  <el-card class="page-card" shadow="never">
    <el-alert
      title="服务器列表来自 etcd 中的 gate 注册信息，仅供查看，不支持在后台修改。"
      type="info"
      :closable="false"
      show-icon
      class="notice"
    />

    <div class="toolbar">
      <el-input v-model="filters.serverId" placeholder="服务器 ID" clearable style="width: 170px" />
      <el-input v-model="filters.name" placeholder="服务器名称" clearable style="width: 170px" />
      <el-input v-model="filters.status" placeholder="状态" clearable style="width: 130px" />
      <el-button type="primary" :icon="Search" :loading="loading" @click="load">刷新</el-button>
      <el-button :icon="RefreshLeft" @click="resetFilters">重置</el-button>
    </div>

    <el-table v-loading="loading" :data="filtered" row-key="server_id" border>
      <el-table-column type="expand">
        <template #default="{ row }">
          <div class="gate-wrap">
            <el-table :data="row.gates" size="small" border>
              <el-table-column prop="id" label="Gate ID" min-width="170" />
              <el-table-column prop="addr" label="注册地址" min-width="170" />
              <el-table-column label="客户端地址" min-width="260">
                <template #default="{ row: gate }">
                  <span class="mono">{{ gate.url }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="protocol" label="协议" width="90" />
              <el-table-column prop="path" label="路径" width="120">
                <template #default="{ row: gate }">{{ gate.path || '-' }}</template>
              </el-table-column>
            </el-table>
            <el-empty v-if="row.gates.length === 0" description="暂无 gate 实例" :image-size="60" />
          </div>
        </template>
      </el-table-column>
      <el-table-column prop="server_id" label="服务器 ID" min-width="150" />
      <el-table-column prop="name" label="名称" min-width="150" />
      <el-table-column label="状态" width="110">
        <template #default="{ row }">
          <el-tag :type="statusType(row.status)" effect="light">{{ row.status || '-' }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="推荐" width="80">
        <template #default="{ row }">
          <el-tag v-if="row.recommended" type="success" effect="light">推荐</el-tag>
          <span v-else class="muted">-</span>
        </template>
      </el-table-column>
      <el-table-column label="开服时间" width="170">
        <template #default="{ row }">{{ formatTime(row.open_at) }}</template>
      </el-table-column>
      <el-table-column label="Gate 数量" width="100">
        <template #default="{ row }">{{ row.gates.length }}</template>
      </el-table-column>
    </el-table>
  </el-card>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { RefreshLeft, Search } from '@element-plus/icons-vue'
import dayjs from 'dayjs'

import { listServers } from '@/api/server'
import type { GameServer } from '@/types/server'

const loading = ref(false)
const items = ref<GameServer[]>([])
const filters = reactive({ serverId: '', name: '', status: '' })

const filtered = computed(() => {
  const serverId = filters.serverId.trim().toLowerCase()
  const name = filters.name.trim().toLowerCase()
  const status = filters.status.trim().toLowerCase()
  return items.value.filter((server) => {
    if (serverId && !server.server_id.toLowerCase().includes(serverId)) {
      return false
    }
    if (name && !server.name.toLowerCase().includes(name)) {
      return false
    }
    if (status && !server.status.toLowerCase().includes(status)) {
      return false
    }
    return true
  })
})

async function load() {
  loading.value = true
  try {
    items.value = await listServers()
  } catch {
  } finally {
    loading.value = false
  }
}

function resetFilters() {
  filters.serverId = ''
  filters.name = ''
  filters.status = ''
}

function statusType(status: string) {
  const value = status.toLowerCase()
  if (['online', 'open', 'normal', 'running'].includes(value)) {
    return 'success'
  }
  if (['maintenance', 'maintain', 'busy'].includes(value)) {
    return 'warning'
  }
  if (['offline', 'closed', 'stop', 'stopped'].includes(value)) {
    return 'info'
  }
  return 'info'
}

function formatTime(value?: string | null) {
  return value ? dayjs(value).format('YYYY-MM-DD HH:mm:ss') : '-'
}

onMounted(load)
</script>

<style scoped>
.notice {
  margin-bottom: 16px;
}

.gate-wrap {
  padding: 8px 48px 16px;
}

.muted {
  color: #909399;
}
</style>
