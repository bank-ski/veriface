<script setup lang="ts">
import type { StepMeta } from '../api'

const props = defineProps<{ steps: StepMeta[]; doneCount: number; viewing: number }>()
const emit = defineEmits<{ (e: 'select', i: number): void }>()
</script>

<template>
  <div class="timeline card">
    <template v-if="steps.length">
      <div v-for="(s, i) in steps" :key="s.key" class="step"
        :class="{ done: i < doneCount, current: i === viewing, viewable: i < doneCount }"
        @click="i < doneCount && emit('select', i)">
        <span class="no">{{ i + 1 }}</span>
        <div class="tx">
          <div class="t">{{ s.title }}</div>
          <div class="d">{{ s.desc }}</div>
        </div>
      </div>
    </template>
    <div v-else class="empty">上传证件开始</div>
  </div>
</template>

<style scoped>
.card {
  position: sticky;
  top: 14px;
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--td-radius-large);
  padding: 8px;
}

.step {
  display: flex;
  gap: 10px;
  padding: 8px 10px;
  border-radius: var(--td-radius-medium);
  opacity: 0.45;
}

.step.viewable { cursor: pointer; opacity: 0.85; }
.step.viewable:hover { background: var(--td-bg-color-secondarycontainer); }
.step.done { opacity: 1; }
.step.done .no {
  background: var(--td-success-color);
  color: #fff;
  border-color: transparent;
}
.step.current {
  opacity: 1;
  background: var(--td-bg-color-secondarycontainer);
  outline: 1px solid var(--td-brand-color);
}
.step.current .no {
  background: var(--td-brand-color);
  color: #fff;
  border-color: transparent;
}

.no {
  width: 22px;
  height: 22px;
  border-radius: 50%;
  background: var(--td-bg-color-secondarycontainer);
  border: 1px solid var(--td-component-stroke);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 12px;
  color: var(--td-text-color-placeholder);
  flex: none;
}

.t { font-weight: 600; font-size: 13.5px; }

.d {
  color: var(--td-text-color-placeholder);
  font-size: 12px;
  margin-top: 1px;
  line-height: 1.5;
}

.empty {
  color: var(--td-text-color-placeholder);
  text-align: center;
  padding: 40px 0;
  font-size: 13px;
}
</style>
