<template>
  <el-card class="page-card" shadow="never">
    <div class="toolbar">
      <el-select v-model="filters.status" placeholder="全部状态" clearable style="width: 160px">
        <el-option label="草稿" value="draft" />
        <el-option label="已发布" value="published" />
        <el-option label="已结束" value="ended" />
      </el-select>
      <el-button type="primary" :icon="Search" :loading="loading" @click="load">查询</el-button>
      <el-button :icon="RefreshLeft" @click="resetFilters">重置</el-button>
      <div class="toolbar-spacer" />
      <el-button type="primary" :icon="Plus" @click="openCreate">新建活动</el-button>
    </div>

    <el-table v-loading="loading" :data="items" row-key="id" border>
      <el-table-column prop="activity_id" label="活动 ID" min-width="130" />
      <el-table-column prop="name" label="名称" min-width="150" />
      <el-table-column label="条件" width="140">
        <template #default="{ row }">
          {{ row.condition_type === 'login' ? '登录天数' : '等级' }} ≥ {{ row.target }}
        </template>
      </el-table-column>
      <el-table-column label="排期" min-width="240">
        <template #default="{ row }">{{ scheduleText(row) }}</template>
      </el-table-column>
      <el-table-column label="状态" width="100">
        <template #default="{ row }">
          <el-tag :type="statusType(row.status)" effect="light">{{ statusLabel(row.status) }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="奖励" min-width="220">
        <template #default="{ row }">
          <div class="reward-tags">
            <el-tag v-for="(reward, index) in row.rewards" :key="index" size="small" effect="plain">
              {{ rewardText(reward) }}
            </el-tag>
            <span v-if="row.rewards.length === 0" class="muted">无</span>
          </div>
        </template>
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
      :title="editingId ? '编辑活动' : '新建活动'"
      width="840px"
      destroy-on-close
    >
      <el-form ref="formRef" :model="form" :rules="rules" label-width="110px">
        <el-row :gutter="16">
          <el-col :span="12">
            <el-form-item label="活动 ID" prop="activity_id">
              <el-input v-model="form.activity_id" maxlength="64" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="名称" prop="name">
              <el-input v-model="form.name" maxlength="64" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item label="描述">
          <el-input v-model="form.desc" type="textarea" :rows="2" maxlength="500" show-word-limit />
        </el-form-item>
        <el-row :gutter="16">
          <el-col :span="8">
            <el-form-item label="条件类型">
              <el-select v-model="form.condition_type" class="full">
                <el-option label="等级" value="level" />
                <el-option label="登录天数" value="login" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="目标" prop="target">
              <el-input-number v-model="form.target" :min="1" :controls="false" class="full" />
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="状态">
              <el-select v-model="form.status" class="full">
                <el-option label="草稿" value="draft" />
                <el-option label="已发布" value="published" />
                <el-option label="已结束" value="ended" />
              </el-select>
            </el-form-item>
          </el-col>
        </el-row>

        <el-divider content-position="left">活动排期</el-divider>
        <el-form-item label="排期类型">
          <el-select v-model="form.schedule.type" class="schedule-type">
            <el-option label="固定时间" value="fixed" />
            <el-option label="每周区间" value="weekly_range" />
            <el-option label="每周时段" value="weekly_daily" />
            <el-option label="循环轮次" value="cycle" />
          </el-select>
        </el-form-item>

        <template v-if="form.schedule.type === 'fixed'">
          <el-row :gutter="16">
            <el-col :span="12">
              <el-form-item label="开始时间" required>
                <el-date-picker
                  v-model="form.schedule.start_at"
                  type="datetime"
                  value-format="YYYY-MM-DDTHH:mm:ssZ"
                  class="full"
                />
              </el-form-item>
            </el-col>
            <el-col :span="12">
              <el-form-item label="结束时间" required>
                <el-date-picker
                  v-model="form.schedule.end_at"
                  type="datetime"
                  value-format="YYYY-MM-DDTHH:mm:ssZ"
                  class="full"
                />
              </el-form-item>
            </el-col>
          </el-row>
        </template>

        <template v-else-if="form.schedule.type === 'weekly_range'">
          <el-row :gutter="16">
            <el-col :span="8">
              <el-form-item label="开服后">
                <el-input-number
                  v-model="form.schedule.after_open_days"
                  :min="0"
                  :controls="false"
                  class="full"
                />
                <div class="form-tip">天</div>
              </el-form-item>
            </el-col>
            <el-col :span="8">
              <el-form-item label="开始星期">
                <el-select v-model="form.schedule.start_weekday" class="full">
                  <el-option v-for="day in weekdays" :key="day.value" :label="day.label" :value="day.value" />
                </el-select>
              </el-form-item>
            </el-col>
            <el-col :span="8">
              <el-form-item label="结束星期">
                <el-select v-model="form.schedule.end_weekday" class="full">
                  <el-option v-for="day in weekdays" :key="day.value" :label="day.label" :value="day.value" />
                </el-select>
              </el-form-item>
            </el-col>
          </el-row>
        </template>

        <template v-else-if="form.schedule.type === 'weekly_daily'">
          <el-row :gutter="16">
            <el-col :span="12">
              <el-form-item label="开服后">
                <el-input-number
                  v-model="form.schedule.after_open_days"
                  :min="0"
                  :controls="false"
                  class="full"
                />
                <div class="form-tip">天</div>
              </el-form-item>
            </el-col>
            <el-col :span="12">
              <el-form-item label="生效星期">
                <el-select
                  v-model="form.schedule.weekdays"
                  multiple
                  collapse-tags
                  collapse-tags-tooltip
                  class="full"
                >
                  <el-option v-for="day in weekdays" :key="day.value" :label="day.label" :value="day.value" />
                </el-select>
              </el-form-item>
            </el-col>
          </el-row>
          <el-row :gutter="16">
            <el-col :span="12">
              <el-form-item label="开始时间">
                <el-time-picker
                  v-model="form.schedule.start_time"
                  value-format="HH:mm:ss"
                  placeholder="HH:mm:ss"
                  class="full"
                />
              </el-form-item>
            </el-col>
            <el-col :span="12">
              <el-form-item label="结束时间">
                <el-time-picker
                  v-model="form.schedule.end_time"
                  value-format="HH:mm:ss"
                  placeholder="HH:mm:ss"
                  class="full"
                />
              </el-form-item>
            </el-col>
          </el-row>
          <div class="form-tip schedule-tip">每周时段不支持跨午夜，开始时间须早于结束时间。</div>
        </template>

        <template v-else>
          <el-row :gutter="16">
            <el-col :span="8">
              <el-form-item label="开服后">
                <el-input-number
                  v-model="form.schedule.after_open_days"
                  :min="0"
                  :controls="false"
                  class="full"
                />
                <div class="form-tip">天</div>
              </el-form-item>
            </el-col>
            <el-col :span="8">
              <el-form-item label="持续天数">
                <el-input-number
                  v-model="form.schedule.duration_days"
                  :min="1"
                  :controls="false"
                  class="full"
                />
              </el-form-item>
            </el-col>
            <el-col :span="8">
              <el-form-item label="间隔天数">
                <el-input-number
                  v-model="form.schedule.interval_days"
                  :min="0"
                  :controls="false"
                  class="full"
                />
              </el-form-item>
            </el-col>
          </el-row>
        </template>

        <el-divider content-position="left">奖励</el-divider>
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
import { activityApi } from '@/api/config'
import type {
  ActivityConfig,
  ActivityPayload,
  ActivitySchedule,
  ActivityStatus,
} from '@/types/config'
import type { Reward } from '@/types/common'

const weekdays = [
  { label: '周一', value: 1 },
  { label: '周二', value: 2 },
  { label: '周三', value: 3 },
  { label: '周四', value: 4 },
  { label: '周五', value: 5 },
  { label: '周六', value: 6 },
  { label: '周日', value: 7 },
]

const loading = ref(false)
const saving = ref(false)
const items = ref<ActivityConfig[]>([])
const filters = reactive<{ status: string }>({ status: '' })

const dialogVisible = ref(false)
const editingId = ref('')
const formRef = ref<FormInstance>()
const form = reactive<ActivityConfig>(emptyActivity())

const rules: FormRules = {
  activity_id: [{ required: true, message: '请输入活动 ID', trigger: 'blur' }],
  name: [{ required: true, message: '请输入名称', trigger: 'blur' }],
  target: [{ required: true, type: 'number', min: 1, message: '目标须大于 0', trigger: 'change' }],
}

function emptySchedule(): ActivitySchedule {
  return {
    type: 'fixed',
    start_at: '',
    end_at: '',
    after_open_days: 0,
    start_weekday: 1,
    end_weekday: 7,
    weekdays: [1, 2, 3, 4, 5, 6, 7],
    start_time: '00:00:00',
    end_time: '23:59:59',
    duration_days: 1,
    interval_days: 0,
  }
}

function emptyActivity(): ActivityConfig {
  return {
    id: '',
    activity_id: '',
    name: '',
    desc: '',
    schedule: emptySchedule(),
    condition_type: 'level',
    target: 1,
    rewards: [],
    status: 'draft',
    created_at: '',
    updated_at: '',
  }
}

async function load() {
  loading.value = true
  try {
    items.value = await activityApi.list({ status: filters.status || undefined })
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
  Object.assign(form, emptyActivity())
  dialogVisible.value = true
  formRef.value?.clearValidate()
}

function openEdit(row: ActivityConfig) {
  editingId.value = row.id
  Object.assign(form, JSON.parse(JSON.stringify(row)) as ActivityConfig)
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
  const scheduleError = validateSchedule()
  if (scheduleError) {
    ElMessage.warning(scheduleError)
    return
  }
  const payload: ActivityPayload = {
    activity_id: form.activity_id,
    name: form.name,
    desc: form.desc,
    schedule: normalizeSchedule(form.schedule),
    condition_type: form.condition_type,
    target: form.target,
    rewards: form.rewards,
    status: form.status,
  }
  saving.value = true
  try {
    if (editingId.value) {
      await activityApi.update(editingId.value, payload)
      ElMessage.success('活动已更新')
    } else {
      await activityApi.create(payload)
      ElMessage.success('活动已创建')
    }
    dialogVisible.value = false
    await load()
  } catch {
  } finally {
    saving.value = false
  }
}

async function remove(row: ActivityConfig) {
  try {
    await ElMessageBox.confirm(`确定删除活动「${row.name}」吗？`, '提示', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  try {
    await activityApi.remove(row.id)
    ElMessage.success('活动已删除')
    await load()
  } catch {
  }
}

function normalizeSchedule(schedule: ActivitySchedule): ActivitySchedule {
  const next = JSON.parse(JSON.stringify(schedule)) as ActivitySchedule
  if (next.type === 'fixed') {
    next.start_at = next.start_at || ''
    next.end_at = next.end_at || ''
  }
  return next
}

function validateSchedule(): string | null {
  const schedule = form.schedule
  if (schedule.type === 'fixed') {
    if (!schedule.start_at || !schedule.end_at) {
      return '请选择固定活动的开始和结束时间'
    }
    if (!dayjs(schedule.start_at).isBefore(dayjs(schedule.end_at))) {
      return '开始时间必须早于结束时间'
    }
  }
  if (schedule.type === 'weekly_daily') {
    if (!schedule.weekdays.length) {
      return '请选择每周生效的星期'
    }
    if (!schedule.start_time || !schedule.end_time) {
      return '请选择每周时段'
    }
    if (schedule.start_time >= schedule.end_time) {
      return '开始时间必须早于结束时间'
    }
  }
  if (schedule.type === 'cycle' && schedule.duration_days <= 0) {
    return '持续天数必须大于 0'
  }
  return null
}

function statusLabel(status: ActivityStatus) {
  return { draft: '草稿', published: '已发布', ended: '已结束' }[status] ?? status
}

function statusType(status: ActivityStatus) {
  return { draft: 'info', published: 'success', ended: 'warning' }[status] ?? 'info'
}

function scheduleText(row: ActivityConfig) {
  const s = row.schedule
  switch (s.type) {
    case 'fixed':
      return `${formatTime(s.start_at)} ~ ${formatTime(s.end_at)}`
    case 'weekly_range':
      return `开服 ${s.after_open_days} 天后，每周${weekdayLabel(s.start_weekday)}至${weekdayLabel(s.end_weekday)}`
    case 'weekly_daily':
      return `开服 ${s.after_open_days} 天后，${s.weekdays.map(weekdayLabel).join('、')} ${s.start_time}-${s.end_time}`
    case 'cycle':
      return `开服 ${s.after_open_days} 天后，持续 ${s.duration_days} 天，间隔 ${s.interval_days} 天`
    default:
      return '-'
  }
}

function weekdayLabel(value: number) {
  return weekdays.find((day) => day.value === value)?.label ?? `周${value}`
}

function rewardText(reward: Reward) {
  const type = reward.type === 'item' ? '道具' : '货币'
  return `${type} ${reward.id} × ${reward.count}`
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

.schedule-type {
  width: 200px;
}

.schedule-tip {
  margin: -8px 0 12px 110px;
}
</style>
