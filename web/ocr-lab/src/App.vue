<script setup lang="ts">
import { computed, ref } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { nextStep, uploadImages, type StepMeta, type StepResult } from './api'
import StepTimeline from './components/StepTimeline.vue'
import Viewer from './components/Viewer.vue'
import DataPanel from './components/DataPanel.vue'

const sessionId = ref('')
const steps = ref<StepMeta[]>([])
const results = ref<StepResult[]>([])
const viewing = ref(-1)
const originals = ref<Record<string, string>>({})
const fileInput = ref<HTMLInputElement>()
const busy = ref(false)

const current = computed(() => (viewing.value >= 0 ? results.value[viewing.value] : null))
const finished = computed(() => results.value.length > 0 && results.value[results.value.length - 1].done)

async function onUpload(files: FileList | null) {
  if (!files || !files.length) return
  busy.value = true
  try {
    const r = await uploadImages(files[0], files[1] || null)
    sessionId.value = r.id
    steps.value = r.steps
    results.value = [r.result]
    originals.value = r.originals
    viewing.value = 0
  } catch (e) {
    MessagePlugin.error('上传失败：' + (e as Error).message)
  } finally {
    busy.value = false
  }
}

function pickFile() {
  fileInput.value?.click()
}

function onFileChange() {
  onUpload(fileInput.value?.files ?? null)
  if (fileInput.value) fileInput.value.value = ''
}

async function onNext() {
  if (!sessionId.value) return
  busy.value = true
  try {
    const r = await nextStep(sessionId.value)
    results.value.push(r)
    viewing.value = r.index
  } catch (e) {
    MessagePlugin.error('下一步失败：' + (e as Error).message)
  } finally {
    busy.value = false
  }
}

function onRestart() {
  sessionId.value = ''
  steps.value = []
  results.value = []
  viewing.value = -1
  originals.value = {}
}

function view(i: number) {
  if (i < results.value.length) viewing.value = i
}
</script>

<template>
  <div class="ocr-lab">
    <header class="lab-header">
      <span class="title">ocr-lab</span>
      <span class="sub">KYC 证件识别流水线 · 生产级规则（idswyft BR 版式） · 逐步查看处理结果</span>
      <span class="spacer" />
      <t-button variant="outline" size="small" :disabled="!sessionId" @click="onRestart">重新开始</t-button>
    </header>

    <input id="file" ref="fileInput" type="file" accept="image/jpeg,image/png" multiple hidden @change="onFileChange">

    <main class="lab-main">
      <StepTimeline :steps="steps" :done-count="results.length" :viewing="viewing" @select="view" />

      <Viewer :result="current" :originals="originals" :has-session="!!sessionId" :finished="finished" :busy="busy"
        @upload="pickFile" @next="onNext" />

      <DataPanel :result="current" />
    </main>
  </div>
</template>

<style scoped>
.ocr-lab {
  min-height: 100vh;
  background: var(--td-bg-color-page);
  color: var(--td-text-color-primary);
}

.lab-header {
  display: flex;
  align-items: baseline;
  gap: 14px;
  padding: 12px 20px;
  border-bottom: 1px solid var(--td-component-stroke);
  flex-wrap: wrap;
}

.lab-header .title {
  font-size: 16px;
  font-weight: 600;
}

.lab-header .sub {
  color: var(--td-text-color-placeholder);
  font-size: 12.5px;
}

.lab-header .spacer { flex: 1; }

.lab-main {
  display: grid;
  grid-template-columns: 264px minmax(0, 1fr) 336px;
  gap: 14px;
  padding: 14px 20px;
  align-items: start;
}

@media (max-width: 1080px) {
  .lab-main { grid-template-columns: 1fr; }
}
</style>
