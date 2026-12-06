<template>
  <el-card class="page-card" shadow="never">
    <div class="toolbar">
      <el-input v-model="filters.username" placeholder="操作人" clearable style="width: 150px" />
      <el-select
        v-model="filters.action"
        placeholder="全部动作"
        clearable
        filterable
        allow-create
        default-first-option
        style="width: 190px"
      >
        <el-option v-for="item in actionOptions" :key="item.value" :label="item.label" :value="item.value" />
      </el-select>
      <el-select v-model="filters.success" placeholder="全部结果" clearable style="width: 120px">
        <el-option label="成功" value="true" />
        <el-option label="失败" value="false" />
      </el-select>
      <el-date-picker
        v-model="dateRange"
        type="datetimerange"
        value-format="YYYY-MM-DDTHH:mm:ssZ"
        range-separator="至"
        start-placeholder="开始时间"
        end-placeholder="结束时间"
        style="width: 360px"
      />
      <el-button type="primary" :icon="Search" :loading="loading" @click="search">查询</el-button>
      <el-button :icon="RefreshLeft" @click="resetFilters">重置</el-button>
    </div>

    <el-table v-loading="loading" :data="items" row-key="id" border>
      <el-table-column label="时间" width="170">
        <template #default="{ row }">{{ formatTime(row.created_at) }}</template>
      </el-table-column>
      <el-table-column prop="username" label="操作人" width="120">
        <template #default="{ row }">{{ row.username || '-' }}</template>
      </el-table-column>
      <el-table-column label="动作" min-width="150">
        <template #default="{ row }">
          <el-tag effect="plain">{{ actionLabel(row.action) }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="方法" width="90">
        <template #default="{ row }">
          <el-tag :type="methodType(row.method)" effect="light">{{ row.method }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column prop="path" label="路径" min-width="210" show-overflow-tooltip />
      <el-table-column label="目标" width="150" show-overflow-tooltip>
        <template #default="{ row }">{{ row.target_id || '-' }}</template>
      </el-table-column>
      <el-table-column prop="ip" label="IP" width="140" />
      <el-table-column label="结果" width="90">
        <template #default="{ row }">
          <el-tag :type="row.success ? 'success' : 'danger'" effect="light">
            {{ row.success ? '成功' : '失败' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="状态码" width="90">
        <template #default="{ row }">{{ row.status }}</template>
      </el-table-column>
      <el-table-column label="说明" min-width="180" show-overflow-tooltip>
        <template #default="{ row }">{{ row.message || '-' }}</template>
      </el-table-column>
      <el-table-column label="请求 ID" min-width="190" show-overflow-tooltip>
        <template #default="{ row }"><span class="mono">{{ row.request_id || '-' }}</span></template>
      </el-table-column>
    </el-table>

    <div class="pagination">
      <el-pagination
        v-model:current-page="page"
        v-model:page-size="pageSize"
        :total="total"
        :page-sizes="[20, 50, 100]"
        background
        layout="total, sizes, prev, pager, next"
        @current-change="load"
        @size-change="onSizeChange"
      />
    </div>
  </el-card>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { RefreshLeft, Search } from '@element-plus/icons-vue'
import dayjs from 'dayjs'

import { listOperationLogs } from '@/api/operationLog'
import type { OperationLog } from '@/types/operationLog'

const actionOptions = [
  { label: '登录', value: 'auth.login' },
  { label: '礼包创建', value: 'gift.create' },
  { label: '礼包更新', value: 'gift.update' },
  { label: '礼包删除', value: 'gift.delete' },
  { label: '活动创建', value: 'activity.create' },
  { label: '活动更新', value: 'activity.update' },
  { label: '活动删除', value: 'activity.delete' },
  { label: '版本创建', value: 'version.create' },
  { label: '版本更新', value: 'version.update' },
  { label: '版本删除', value: 'version.delete' },
  { label: '热更创建', value: 'hotupdate.create' },
  { label: '热更更新', value: 'hotupdate.update' },
  { label: '热更删除', value: 'hotupdate.delete' },
]

const loading = ref(false)
const items = ref<OperationLog[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const dateRange = ref<[string, string] | null>(null)
const filters = reactive({ username: '', action: '', success: '' })

async function load() {
  loading.value = true
  try {
    const result = await listOperationLogs({
      page: page.value,
      page_size: pageSize.value,
      username: filters.username.trim() || undefined,
      action: filters.action || undefined,
      success: filters.success ? filters.success === 'true' : undefined,
      from: dateRange.value?.[0],
      to: dateRange.value?.[1],
    })
    items.value = result.items
    total.value = result.total
    page.value = result.page
    pageSize.value = result.page_size
  } catch {
  } finally {
    loading.value = false
  }
}

function search() {
  page.value = 1
  void load()
}

function resetFilters() {
  filters.username = ''
  filters.action = ''
  filters.success = ''
  dateRange.value = null
  page.value = 1
  void load()
}

function onSizeChange() {
  page.value = 1
  void load()
}

function actionLabel(action: string) {
  return actionOptions.find((item) => item.value === action)?.label ?? action
}

function methodType(method: string) {
  switch (method) {
    case 'POST':
      return 'success'
    case 'PUT':
    case 'PATCH':
      return 'warning'
    case 'DELETE':
      return 'danger'
    default:
      return 'info'
  }
}

function formatTime(value?: string | null) {
  return value ? dayjs(value).format('YYYY-MM-DD HH:mm:ss') : '-'
}

onMounted(load)
</script>
