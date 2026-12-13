<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { browseDir, nextStep, openSample, type StepMeta, type StepResult, type TreeNode } from './api'
import FileTree from './components/FileTree.vue'
import StepTimeline from './components/StepTimeline.vue'
import Viewer from './components/Viewer.vue'
import DataPanel from './components/DataPanel.vue'

// 门屏：先填样本目录，加载成功才进入工作台（目录是 ocr-lab 所在主机的本地路径）。
const dirInput = ref('')
const root = ref<TreeNode | null>(null)
const loading = ref(false)
const gateError = ref('')

const sessionId = ref('')
const steps = ref<StepMeta[]>([])
const results = ref<StepResult[]>([])
const viewing = ref(-1)
const originals = ref<Record<string, string>>({})
const busy = ref(false)
const frontPath = ref('')
const backPath = ref('')

const current = computed(() => (viewing.value >= 0 ? results.value[viewing.value] : null))
const finished = computed(() => results.value.length > 0 && results.value[results.value.length - 1].done)
const sampleLabel = computed(() => {
  if (!frontPath.value) return ''
  const name = frontPath.value.split('/').pop() || ''
  return backPath.value ? `${name} ＋ 反面（自动配对）` : name
})

async function onLoad() {
  const path = dirInput.value.trim()
  if (!path) {
    gateError.value = '请输入样本目录地址'
    return
  }
  loading.value = true
  gateError.value = ''
  try {
    const r = await browseDir(path)
    root.value = r.root
    localStorage.setItem('ocr-lab-dir', path)
  } catch (e) {
    gateError.value = (e as Error).message
  } finally {
    loading.value = false
  }
}

function resetSession() {
  sessionId.value = ''
  steps.value = []
  results.value = []
  viewing.value = -1
  originals.value = {}
  frontPath.value = ''
  backPath.value = ''
}

function onChangeDir() {
  resetSession()
  root.value = null // 回到门屏，保留输入内容便于修改
}

async function onPick(node: TreeNode) {
  if (busy.value) return
  busy.value = true
  resetSession()
  try {
    const r = await openSample(node.path)
    sessionId.value = r.id
    steps.value = r.steps
    results.value = [r.result]
    originals.value = r.originals
    frontPath.value = r.frontPath || node.path
    backPath.value = r.backPath || ''
    viewing.value = 0
  } catch (e) {
    MessagePlugin.error('打开失败：' + (e as Error).message)
  } finally {
    busy.value = false
  }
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

function view(i: number) {
  if (i < results.value.length) viewing.value = i
}

onMounted(() => {
  // 上次目录预填；?dir= 参数直接自动加载（重启实验台后可一键恢复）。
  const fromQuery = new URLSearchParams(location.search).get('dir')
  const saved = fromQuery || localStorage.getItem('ocr-lab-dir') || ''
  if (saved) {
    dirInput.value = saved
    if (fromQuery) onLoad()
  }
})
</script>

<template>
  <!-- 门屏：只做一件事——填目录、加载 -->
  <div v-if="!root" class="gate">
    <div class="gate-card">
      <div class="gate-title">ocr-lab</div>
      <div class="gate-sub">证件识别流水线实验台 · 输入样本目录地址（ocr-lab 所在主机的本地路径）</div>
      <div class="gate-form">
        <t-input v-model="dirInput" placeholder="例如 /Users/you/samples（含 CIN/RG/CNH 子目录或散图）"
          clearable size="large" :status="gateError ? 'error' : undefined" @enter="onLoad" @clear="gateError = ''" />
        <t-button size="large" theme="primary" :loading="loading" @click="onLoad">加 载</t-button>
      </div>
      <div v-if="gateError" class="gate-error">{{ gateError }}</div>
      <div class="gate-tip">点击目录中的正面图会自动配对同目录的反面图</div>
    </div>
  </div>

  <!-- 工作台：左侧文件树，右侧流水线步骤与节点结果 -->
  <div v-else class="ocr-lab">
    <header class="lab-header">
      <span class="title">ocr-lab</span>
      <span class="dir mono" :title="root.path">{{ root.path }}</span>
      <span class="spacer" />
      <t-button variant="outline" size="small" @click="onChangeDir">更换目录</t-button>
    </header>

    <main class="lab-main">
      <aside class="tree-pane card">
        <FileTree :node="root" :depth="0" :busy="busy" :active-front="frontPath" :active-back="backPath"
          @pick="onPick" />
      </aside>

      <section class="workbench">
        <StepTimeline :steps="steps" :done-count="results.length" :viewing="viewing" @select="view" />
        <div class="detail">
          <Viewer :result="current" :originals="originals" :has-session="!!sessionId" :finished="finished" :busy="busy"
            :sample-label="sampleLabel" :sample-title="frontPath" @next="onNext" />
          <DataPanel :result="current" />
        </div>
      </section>
    </main>
  </div>
</template>

<style scoped>
.gate {
  min-height: 100vh;
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--td-bg-color-page);
  padding: 20px;
}

.gate-card {
  width: min(620px, 100%);
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--td-radius-large);
  padding: 34px 34px 26px;
}

.gate-title {
  font-size: 22px;
  font-weight: 700;
}

.gate-sub {
  color: var(--td-text-color-placeholder);
  font-size: 13px;
  margin: 6px 0 22px;
}

.gate-form {
  display: flex;
  gap: 10px;
}

.gate-form .t-input { flex: 1; }

.gate-error {
  margin-top: 10px;
  color: var(--td-error-color);
  font-size: 12.5px;
  word-break: break-all;
}

.gate-tip {
  margin-top: 18px;
  color: var(--td-text-color-placeholder);
  font-size: 12px;
}

.ocr-lab {
  min-height: 100vh;
  background: var(--td-bg-color-page);
  color: var(--td-text-color-primary);
}

.lab-header {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 12px 20px;
  border-bottom: 1px solid var(--td-component-stroke);
}

.lab-header .title {
  font-size: 16px;
  font-weight: 600;
}

.lab-header .dir {
  color: var(--td-text-color-placeholder);
  font-size: 12px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lab-header .spacer { flex: 1; }

.lab-main {
  display: grid;
  grid-template-columns: 300px minmax(0, 1fr);
  gap: 14px;
  padding: 14px 20px;
  align-items: start;
}

.card {
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--td-radius-large);
}

.tree-pane {
  position: sticky;
  top: 14px;
  max-height: calc(100vh - 28px);
  overflow-y: auto;
  padding: 8px 6px;
}

.workbench {
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-width: 0;
}

.detail {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 340px;
  gap: 14px;
  align-items: start;
}

.mono { font-family: ui-monospace, Menlo, monospace; }

@media (max-width: 1280px) {
  .detail { grid-template-columns: 1fr; }
}

@media (max-width: 900px) {
  .lab-main { grid-template-columns: 1fr; }
  .tree-pane { position: static; max-height: 40vh; }
}
</style>
