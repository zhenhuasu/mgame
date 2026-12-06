<template>
  <div class="reward-editor">
    <div v-for="(reward, index) in modelValue" :key="index" class="reward-row">
      <el-select
        :model-value="reward.type"
        class="reward-type"
        @update:model-value="(value: Reward['type']) => update(index, { type: value })"
      >
        <el-option label="道具" value="item" />
        <el-option label="货币" value="currency" />
      </el-select>
      <el-input-number
        :model-value="reward.id"
        :min="0"
        :controls="false"
        class="reward-id"
        placeholder="ID"
        @update:model-value="(value?: number) => update(index, { id: value ?? 0 })"
      />
      <el-input-number
        :model-value="reward.count"
        :min="1"
        :controls="false"
        class="reward-count"
        placeholder="数量"
        @update:model-value="(value?: number) => update(index, { count: value ?? 1 })"
      />
      <el-button type="danger" plain :icon="Delete" @click="remove(index)" />
    </div>
    <el-button type="primary" plain :icon="Plus" @click="add">添加奖励</el-button>
  </div>
</template>

<script setup lang="ts">
import { Delete, Plus } from '@element-plus/icons-vue'

import type { Reward } from '@/types/common'

const props = defineProps<{
  modelValue: Reward[]
}>()

const emit = defineEmits<{
  'update:modelValue': [value: Reward[]]
}>()

function add() {
  emit('update:modelValue', [...props.modelValue, { type: 'item', id: 0, count: 1 }])
}

function remove(index: number) {
  emit(
    'update:modelValue',
    props.modelValue.filter((_, i) => i !== index),
  )
}

function update(index: number, patch: Partial<Reward>) {
  emit(
    'update:modelValue',
    props.modelValue.map((reward, i) => (i === index ? { ...reward, ...patch } : reward)),
  )
}
</script>

<style scoped>
.reward-editor {
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-items: flex-start;
}

.reward-row {
  display: flex;
  gap: 8px;
  align-items: center;
}

.reward-type {
  width: 100px;
}

.reward-id {
  width: 150px;
}

.reward-count {
  width: 130px;
}
</style>
