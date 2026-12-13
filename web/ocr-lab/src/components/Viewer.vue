<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { SideOut, StepResult } from '../api'

const props = defineProps<{
  result: StepResult | null
  originals: Record<string, string>
  hasSession: boolean
  finished: boolean
  busy: boolean
  sampleLabel?: string
  sampleTitle?: string
}>()
const emit = defineEmits<{ (e: 'next'): void }>()

const which = ref(0)
watch(() => props.result?.index, () => { which.value = 0 })

const sideEntries = computed(() => {
  const result = props.result
  if (!result) return []
  return (['front', 'back'] as const)
    .map(k => {
      const side: SideOut | undefined = result.step === 'forgery'
        ? { image: props.originals[k] ?? '' }
        : result.sides[k]
      return { key: k, label: k === 'front' ? '正面' : '背面', side }
    })
    .filter(e => e.side && e.side.image)
})

const legendSteps = new Set(['quality', 'det', 'rec', 'order', 'fields', 'validate'])
const nextLabel = computed(() => (props.finished ? '流水线完成 ✓' : '执行下一步 ▸'))
const hasImage2 = computed(() => !!sideEntries.value.some(e => e.side?.image2))
const cropTitle = computed(() =>
  props.result?.step === 'orient' ? '四个候选方向与模型概率' : '行裁切',
)
</script>

<template>
  <div class="viewer card">
    <div class="tools">
      <t-button theme="primary" :disabled="!hasSession || finished || busy" :loading="busy && hasSession" @click="emit('next')">{{ nextLabel }}</t-button>
      <span v-if="sampleLabel" class="sample" :title="sampleTitle">{{ sampleLabel }}</span>
      <div v-if="hasImage2" class="tabs">
        <t-radio-group v-model="which" variant="default-filled" size="small">
          <t-radio-button :value="0">归一前</t-radio-button>
          <t-radio-button :value="1">归一后</t-radio-button>
        </t-radio-group>
      </div>
      <span v-if="result" class="meta">{{ result.title }} · {{ result.durationMs }} ms · {{ result.index + 1 }}/{{ result.total }}</span>
    </div>

    <div v-if="!hasSession" class="dropzone">在左侧文件树中点击证件图片开始（正面图会自动配对同目录的反面）</div>

    <div v-if="result" class="imgs" :class="{ dual: sideEntries.length > 1 }">
      <figure v-for="e in sideEntries" :key="e.key" class="fig">
        <img class="main" :src="(which === 1 && e.side?.image2) ? e.side!.image2! : e.side!.image" :alt="e.label">
        <figcaption>{{ e.label }}</figcaption>
      </figure>
    </div>

    <div v-if="result && legendSteps.has(result.step)" class="legend">
      <span><i style="background:#4f8ef7" />检测框</span>
      <span><i style="background:#34c07a" />识别/值行</span>
      <span><i style="background:#a78bfa" />关键词锚点</span>
      <span><i style="background:#ef5350" />glare / 校验失败</span>
    </div>

    <template v-for="e in sideEntries" :key="'crops-' + e.key">
      <div v-if="e.side?.crops?.length" class="crops" :class="{ probe: result!.step === 'orient' }">
        <div class="crop-label">{{ e.label }}{{ cropTitle }}</div>
        <div class="crop-scroll">
          <div v-for="c in e.side!.crops" :key="e.key + '-' + c.idx" class="crop">
            <img :src="c.image" :alt="`行 ${c.idx}`">
            <div class="tx" :title="c.text">{{ c.text }}</div>
            <div class="cf">conf {{ c.conf.toFixed(2) }}</div>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.card {
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--td-radius-large);
  overflow: hidden;
}

.tools {
  display: flex;
  gap: 8px;
  align-items: center;
  flex-wrap: wrap;
  padding: 12px 12px 0;
}

.tabs { margin-left: 8px; }

.meta {
  color: var(--td-text-color-placeholder);
  font-size: 12px;
  margin-left: auto;
}

.sample {
  color: var(--td-text-color-secondary);
  font-size: 12.5px;
  font-family: ui-monospace, Menlo, monospace;
  max-width: 40%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dropzone {
  border: 1.5px dashed var(--td-component-stroke);
  border-radius: var(--td-radius-medium);
  text-align: center;
  padding: 52px 12px;
  color: var(--td-text-color-placeholder);
  margin: 12px;
}

.imgs {
  display: grid;
  grid-template-columns: 1fr;
  gap: 10px;
  padding: 12px;
}

.imgs.dual { grid-template-columns: 1fr 1fr; }

.fig { margin: 0; }

.fig .main {
  width: 100%;
  border-radius: var(--td-radius-medium);
  display: block;
  background: #fff;
}

.fig figcaption {
  text-align: center;
  color: var(--td-text-color-placeholder);
  font-size: 12px;
  margin-top: 4px;
}

.legend {
  display: flex;
  gap: 14px;
  color: var(--td-text-color-placeholder);
  font-size: 11.5px;
  padding: 0 14px 8px;
  flex-wrap: wrap;
}

.legend i {
  display: inline-block;
  width: 9px;
  height: 9px;
  border-radius: 2px;
  margin-right: 4px;
  vertical-align: -1px;
}

.crops {
  border-top: 1px dashed var(--td-component-stroke);
  padding: 8px 12px 10px;
}

.crop-label {
  color: var(--td-text-color-placeholder);
  font-size: 12px;
  margin-bottom: 6px;
}

.crop-scroll { display: flex; gap: 8px; overflow-x: auto; }

.crop { flex: none; width: 150px; }

.crop img {
  width: 100%;
  height: 40px;
  object-fit: cover;
  border-radius: 4px;
  background: #fff;
  display: block;
}

/* 方向探针：0/180 为横行图、90/270 为竖行图，完整展示不裁切。 */
.crops.probe .crop { width: 120px; }
.crops.probe .crop img {
  height: auto;
  max-height: 110px;
  object-fit: contain;
}

.crop .tx {
  font-family: ui-monospace, Menlo, monospace;
  font-size: 11.5px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  margin-top: 4px;
}

.crop .cf { color: var(--td-text-color-placeholder); font-size: 11px; }
</style>
