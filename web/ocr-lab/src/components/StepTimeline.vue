<script setup lang="ts">
import type { StepMeta } from '../api'

const props = defineProps<{ steps: StepMeta[]; doneCount: number; viewing: number }>()
const emit = defineEmits<{ (e: 'select', i: number): void }>()

// 只允许回看已执行的步骤；未执行的不响应。
function onChange(cur: string | number) {
  const i = Number(cur)
  if (!Number.isNaN(i) && i >= 0 && i < props.doneCount) emit('select', i)
}
</script>

<template>
  <div class="timeline card">
    <t-steps v-if="steps.length" :current="viewing" separator="line" @change="onChange">
      <t-step-item v-for="s in steps" :key="s.key" :title="s.title" :content="s.desc" />
    </t-steps>
    <div v-else class="empty">在左侧文件树中点击图片开始</div>
  </div>
</template>

<style scoped>
.card {
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--td-radius-large);
  padding: 14px 18px 10px;
}

.empty {
  color: var(--td-text-color-placeholder);
  text-align: center;
  padding: 18px 0;
  font-size: 13px;
}
</style>
