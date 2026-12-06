<template>
  <el-card class="page-card" shadow="never">
    <div class="toolbar">
      <el-input v-model="filters.platform" placeholder="平台，如 android" clearable style="width: 180px" />
      <el-input v-model="filters.channel" placeholder="渠道，如 default" clearable style="width: 180px" />
      <el-button type="primary" :icon="Search" :loading="loading" @click="load">查询</el-button>
      <el-button :icon="RefreshLeft" @click="resetFilters">重置</el-button>
      <div class="toolbar-spacer" />
      <el-button type="primary" :icon="Plus" @click="openCreate">新建版本</el-button>
    </div>

    <el-table v-loading="loading" :data="items" row-key="id" border>
      <el-table-column prop="platform" label="平台" width="110">
        <template #default="{ row }"><el-tag effect="plain">{{ row.platform }}</el-tag></template>
      </el-table-column>
      <el-table-column prop="channel" label="渠道" width="110" />
      <el-table-column prop="version" label="当前版本" width="130" />
      <el-table-column prop="min_version" label="最低版本" width="130" />
      <el-table-column label="强制更新" width="100">
        <template #default="{ row }">
          <el-tag :type="row.force_update ? 'danger' : 'info'" effect="light">
            {{ row.force_update ? '是' : '否' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="启用" width="80">
        <template #default="{ row }">
          <el-tag :type="row.enabled ? 'success' : 'info'" effect="light">
            {{ row.enabled ? '启用' : '停用' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="下载地址" min-width="240" show-overflow-tooltip>
        <template #default="{ row }">
          <el-link v-if="row.download_url" :href="row.download_url" target="_blank" type="primary">
            {{ row.download_url }}
          </el-link>
          <span v-else class="muted">-</span>
        </template>
      </el-table-column>
      <el-table-column label="发布时间" width="170">
        <template #default="{ row }">{{ formatTime(row.published_at) }}</template>
      </el-table-column>
      <el-table-column prop="updated_by" label="更新人" width="110" />
      <el-table-column label="更新时间" width="170">
        <template #default="{ row }">{{ formatTime(row.updated_at) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="150" fixed="right">
        <template #default="{ row }">
          <el-button link type="primary" @click="openEdit(row)">编辑</el-button>
          <el-button link type="danger" @click="remove(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-dialog
      v-model="dialogVisible"
      :title="editingId ? '编辑版本' : '新建版本'"
      width="760px"
      destroy-on-close
    >
      <el-form ref="formRef" :model="form" :rules="rules" label-width="110px">
        <el-row :gutter="16">
          <el-col :span="12">
            <el-form-item label="平台" prop="platform">
              <el-input v-model="form.platform" placeholder="android / ios / pc" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="渠道" prop="channel">
              <el-input v-model="form.channel" placeholder="default" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-row :gutter="16">
          <el-col :span="12">
            <el-form-item label="当前版本" prop="version">
              <el-input v-model="form.version" placeholder="1.0.1" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="最低版本">
              <el-input v-model="form.min_version" placeholder="可选" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item label="下载地址">
          <el-input v-model="form.download_url" placeholder="https://..." />
        </el-form-item>
        <el-row :gutter="16">
          <el-col :span="12">
            <el-form-item label="发布时间">
              <el-date-picker
                v-model="form.published_at"
                type="datetime"
                value-format="YYYY-MM-DDTHH:mm:ssZ"
                class="full"
              />
            </el-form-item>
          </el-col>
          <el-col :span="6">
            <el-form-item label="强制更新">
              <el-switch v-model="form.force_update" />
            </el-form-item>
          </el-col>
          <el-col :span="6">
            <el-form-item label="启用">
              <el-switch v-model="form.enabled" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item label="更新说明">
          <el-input v-model="form.notes" type="textarea" :rows="3" maxlength="1000" show-word-limit />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submit">保存</el-button>
      </template>
    </el-dialog>
  </el-card>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox, type FormInstance, type FormRules } from 'element-plus'
import { Plus, RefreshLeft, Search } from '@element-plus/icons-vue'
import dayjs from 'dayjs'

import { versionApi } from '@/api/config'
import type { ClientVersion, VersionPayload } from '@/types/config'

const loading = ref(false)
const saving = ref(false)
const items = ref<ClientVersion[]>([])
const filters = reactive({ platform: '', channel: '' })

const dialogVisible = ref(false)
const editingId = ref('')
const formRef = ref<FormInstance>()
const form = reactive<ClientVersion>(emptyVersion())

const rules: FormRules = {
  platform: [{ required: true, message: '请输入平台', trigger: 'blur' }],
  channel: [{ required: true, message: '请输入渠道', trigger: 'blur' }],
  version: [{ required: true, message: '请输入版本号', trigger: 'blur' }],
}

function emptyVersion(): ClientVersion {
  return {
    id: '',
    platform: '',
    channel: '',
    version: '',
    min_version: '',
    force_update: false,
    download_url: '',
    notes: '',
    enabled: true,
    published_at: dayjs().format('YYYY-MM-DDTHH:mm:ssZ'),
    created_at: '',
    updated_at: '',
  }
}

async function load() {
  loading.value = true
  try {
    items.value = await versionApi.list({
      platform: filters.platform.trim() || undefined,
      channel: filters.channel.trim() || undefined,
    })
  } catch {
  } finally {
    loading.value = false
  }
}

function resetFilters() {
  filters.platform = ''
  filters.channel = ''
  void load()
}

function openCreate() {
  editingId.value = ''
  Object.assign(form, emptyVersion())
  dialogVisible.value = true
  formRef.value?.clearValidate()
}

function openEdit(row: ClientVersion) {
  editingId.value = row.id
  Object.assign(form, JSON.parse(JSON.stringify(row)) as ClientVersion)
  if (!form.published_at) {
    form.published_at = dayjs().format('YYYY-MM-DDTHH:mm:ssZ')
  }
  dialogVisible.value = true
  formRef.value?.clearValidate()
}

async function submit() {
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) {
    return
  }
  const payload: VersionPayload = {
    platform: form.platform,
    channel: form.channel,
    version: form.version,
    min_version: form.min_version,
    force_update: form.force_update,
    download_url: form.download_url,
    notes: form.notes,
    enabled: form.enabled,
    published_at: form.published_at || dayjs().format('YYYY-MM-DDTHH:mm:ssZ'),
  }
  saving.value = true
  try {
    if (editingId.value) {
      await versionApi.update(editingId.value, payload)
      ElMessage.success('版本已更新')
    } else {
      await versionApi.create(payload)
      ElMessage.success('版本已创建')
    }
    dialogVisible.value = false
    await load()
  } catch {
  } finally {
    saving.value = false
  }
}

async function remove(row: ClientVersion) {
  try {
    await ElMessageBox.confirm(
      `确定删除 ${row.platform}/${row.channel} 版本「${row.version}」吗？`,
      '提示',
      { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' },
    )
  } catch {
    return
  }
  try {
    await versionApi.remove(row.id)
    ElMessage.success('版本已删除')
    await load()
  } catch {
  }
}

function formatTime(value?: string | null) {
  return value ? dayjs(value).format('YYYY-MM-DD HH:mm:ss') : '-'
}

onMounted(load)
</script>

<style scoped>
.muted {
  color: #909399;
}

.full {
  width: 100%;
}
</style>
