<template>
  <el-card class="page-card" shadow="never">
    <div class="toolbar">
      <el-select v-model="filters.status" placeholder="全部状态" clearable style="width: 160px">
        <el-option label="草稿" value="draft" />
        <el-option label="已发布" value="published" />
        <el-option label="已禁用" value="disabled" />
      </el-select>
      <el-button type="primary" :icon="Search" :loading="loading" @click="load">查询</el-button>
      <el-button :icon="RefreshLeft" @click="resetFilters">重置</el-button>
      <div class="toolbar-spacer" />
      <el-button type="primary" :icon="Plus" @click="openCreate">新建礼包</el-button>
    </div>

    <el-table v-loading="loading" :data="items" row-key="id" border>
      <el-table-column prop="code" label="礼包码" min-width="130" />
      <el-table-column prop="name" label="名称" min-width="150" />
      <el-table-column label="状态" width="100">
        <template #default="{ row }">
          <el-tag :type="statusType(row.status)" effect="light">{{ statusLabel(row.status) }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="奖励" min-width="240">
        <template #default="{ row }">
          <div class="reward-tags">
            <el-tag v-for="(reward, index) in row.rewards" :key="index" size="small" effect="plain">
              {{ rewardText(reward) }}
            </el-tag>
            <span v-if="row.rewards.length === 0" class="muted">无</span>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="总量" width="110">
        <template #default="{ row }">{{ row.total === 0 ? '不限' : row.total }}</template>
      </el-table-column>
      <el-table-column prop="per_role_limit" label="每角色" width="90" />
      <el-table-column label="有效期" min-width="210">
        <template #default="{ row }">{{ timeRange(row.start_at, row.end_at) }}</template>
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
      :title="editingId ? '编辑礼包' : '新建礼包'"
      width="760px"
      destroy-on-close
    >
      <el-form ref="formRef" :model="form" :rules="rules" label-width="110px">
        <el-row :gutter="16">
          <el-col :span="12">
            <el-form-item label="礼包码" prop="code">
              <el-input v-model="form.code" maxlength="64" placeholder="全局唯一" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="名称" prop="name">
              <el-input v-model="form.name" maxlength="64" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-row :gutter="16">
          <el-col :span="8">
            <el-form-item label="总量">
              <el-input-number v-model="form.total" :min="0" :controls="false" class="full" />
              <div class="form-tip">0 表示不限量</div>
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="每角色上限">
              <el-input-number
                v-model="form.per_role_limit"
                :min="0"
                :controls="false"
                class="full"
              />
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="状态">
              <el-select v-model="form.status" class="full">
                <el-option label="草稿" value="draft" />
                <el-option label="已发布" value="published" />
                <el-option label="已禁用" value="disabled" />
              </el-select>
            </el-form-item>
          </el-col>
        </el-row>
        <el-row :gutter="16">
          <el-col :span="12">
            <el-form-item label="开始时间">
              <el-date-picker
                v-model="form.start_at"
                type="datetime"
                value-format="YYYY-MM-DDTHH:mm:ssZ"
                placeholder="可选"
                class="full"
              />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="结束时间">
              <el-date-picker
                v-model="form.end_at"
                type="datetime"
                value-format="YYYY-MM-DDTHH:mm:ssZ"
                placeholder="可选"
                class="full"
              />
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item label="奖励">
          <RewardEditor v-model="form.rewards" />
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

import RewardEditor from '@/components/RewardEditor.vue'
import { giftApi } from '@/api/config'
import type { GiftPack, GiftPayload, GiftStatus } from '@/types/config'
import type { Reward } from '@/types/common'

const loading = ref(false)
const saving = ref(false)
const items = ref<GiftPack[]>([])
const filters = reactive<{ status: string }>({ status: '' })

const dialogVisible = ref(false)
const editingId = ref('')
const formRef = ref<FormInstance>()
const form = reactive<GiftPack>(emptyGift())

const rules: FormRules = {
  code: [{ required: true, message: '请输入礼包码', trigger: 'blur' }],
  name: [{ required: true, message: '请输入名称', trigger: 'blur' }],
}

function emptyGift(): GiftPack {
  return {
    id: '',
    code: '',
    name: '',
    rewards: [],
    total: 0,
    per_role_limit: 0,
    start_at: null,
    end_at: null,
    status: 'draft',
    created_at: '',
    updated_at: '',
  }
}

async function load() {
  loading.value = true
  try {
    items.value = await giftApi.list({ status: filters.status || undefined })
  } catch {
  } finally {
    loading.value = false
  }
}

function resetFilters() {
  filters.status = ''
  void load()
}

function openCreate() {
  editingId.value = ''
  Object.assign(form, emptyGift())
  dialogVisible.value = true
  formRef.value?.clearValidate()
}

function openEdit(row: GiftPack) {
  editingId.value = row.id
  Object.assign(form, JSON.parse(JSON.stringify(row)) as GiftPack)
  dialogVisible.value = true
  formRef.value?.clearValidate()
}

async function submit() {
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) {
    return
  }
  if (form.rewards.some((r) => r.id <= 0 || r.count <= 0)) {
    ElMessage.warning('奖励 ID 和数量必须大于 0')
    return
  }
  const payload: GiftPayload = {
    code: form.code,
    name: form.name,
    rewards: form.rewards,
    total: form.total,
    per_role_limit: form.per_role_limit,
    start_at: form.start_at || null,
    end_at: form.end_at || null,
    status: form.status,
  }
  saving.value = true
  try {
    if (editingId.value) {
      await giftApi.update(editingId.value, payload)
      ElMessage.success('礼包已更新')
    } else {
      await giftApi.create(payload)
      ElMessage.success('礼包已创建')
    }
    dialogVisible.value = false
    await load()
  } catch {
  } finally {
    saving.value = false
  }
}

async function remove(row: GiftPack) {
  try {
    await ElMessageBox.confirm(`确定删除礼包「${row.name}」吗？`, '提示', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  try {
    await giftApi.remove(row.id)
    ElMessage.success('礼包已删除')
    await load()
  } catch {
  }
}

function statusLabel(status: GiftStatus) {
  return { draft: '草稿', published: '已发布', disabled: '已禁用' }[status] ?? status
}

function statusType(status: GiftStatus) {
  return { draft: 'info', published: 'success', disabled: 'danger' }[status] ?? 'info'
}

function rewardText(reward: Reward) {
  const type = reward.type === 'item' ? '道具' : '货币'
  return `${type} ${reward.id} × ${reward.count}`
}

function timeRange(start?: string | null, end?: string | null) {
  if (!start && !end) {
    return '不限'
  }
  return `${start ? formatTime(start) : '不限'} ~ ${end ? formatTime(end) : '不限'}`
}

function formatTime(value?: string | null) {
  return value ? dayjs(value).format('YYYY-MM-DD HH:mm:ss') : '-'
}

onMounted(load)
</script>

<style scoped>
.reward-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.muted {
  color: #909399;
}

.full {
  width: 100%;
}
</style>
