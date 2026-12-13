<script setup lang="ts">
import { computed } from 'vue'
import type { Check, Field, StepResult } from './legacy'

const props = defineProps<{ result: StepResult | null }>()

const d = computed<Record<string, any>>(() => props.result?.data ?? {})
const fd = computed<Record<string, any>>(() => props.result?.sides?.front?.data ?? {})
const bd = computed<Record<string, any>>(() => props.result?.sides?.back?.data ?? {})

const sideName = computed(() => (props.result?.sides?.back ? 'front' : ''))
const mainSide = computed(() => {
  if (!props.result) return null
  return props.result.sides?.[sideName.value || 'front']?.data ?? null
})

const qItems = computed(() => {
  const x = fd.value
  if (props.result?.step !== 'quality') return []
  return [
    { k: '分辨率', v: `${x.width}×${x.height}（短边 ${x.minSide}）` },
    { k: '模糊度 Laplacian 方差', v: Number(x.blurVar).toFixed(1) },
    { k: '平均亮度', v: `${Number(x.meanLuma).toFixed(1)} / 255` },
    { k: '反光占比', v: `${(Number(x.glareRatio) * 100).toFixed(2)}%` },
  ]
})

const backQ = computed(() => {
  const x = bd.value
  if (props.result?.step !== 'quality' || !x.width) return null
  return `背面：blur ${Number(x.blurVar).toFixed(0)} / luma ${Number(x.meanLuma).toFixed(0)} / glare ${(Number(x.glareRatio) * 100).toFixed(1)}%${x.pass ? '' : '（不通过）'}`
})

const oItems = computed(() => {
  const x = fd.value
  if (props.result?.step !== 'orient') return []
  const best = Number(x.recLabel) || 0
  const confs: [string, number][] = [
    ['0°', Number(x.conf0)], ['90°', Number(x.conf90)],
    ['180°', Number(x.conf180)], ['270°', Number(x.conf270)],
  ]
  const confStr = confs.map(([a, c]) => a === `${best}°` ? `▶${a} ${c.toFixed(2)}` : `${a} ${c.toFixed(2)}`).join(' / ')
  const by = x.decidedBy === 'doc-ori'
    ? `PP-LCNet doc-ori 模型（p ${Number(x.docOriConf).toFixed(2)}）`
    : '未确定（fail closed，按 0° 继续）'
  return [
    { k: '判定来源', v: by },
    ...(x.decidedBy === 'uncertain'
      ? [{ k: '⚠ 方向不确定', v: '证据不足，按 0° 继续（不做启发式旋转）' }]
      : []),
    { k: 'EXIF 已应用', v: x.exifApplied ? '是' : '否' },
    { k: '判向依据', v: 'PP-LCNet_x1_0_doc_ori 四类方向分类（官方 Top-1 99.06%）' },
    { k: '四向模型置信度（▶ 最优向）', v: confStr },
    { k: '四向概率（▶ 判定）', v: '见下方条带' },
  ]
})

const checks = computed<any[]>(() => d.value.checks ?? [])
const fieldsMerged = computed<Record<string, any>>(() => d.value.merged ?? {})
const cnhFields = computed<Record<string, any>>(() => d.value.cnh ?? {})

const fieldDefs: [string, string][] = [
  ['full_name', '姓名'], ['cpf', 'CPF'], ['sex', '性别'], ['rg', 'RG / 登记号'],
  ['document_number', '证件号'], ['date_of_birth', '出生日期'], ['issue_date', '签发日期'],
  ['expiry_date', '有效期'], ['issuing_place', '签发地'], ['issuing_state', '签发州'],
  ['issuing_authority', '签发机关'],
]

function tagTheme(c: any): 'success' | 'warning' | 'danger' {
  return c.pass ? 'success' : c.warn ? 'warning' : 'danger'
}
const esc = (s: unknown) => String(s ?? '')
</script>

<template>
  <div class="panel card">
    <div class="panel-title">{{ result ? result.title + ' · 数据' : '数据面板' }}</div>

    <div v-if="!result" class="empty">等待选择图片</div>

    <template v-else-if="result.step === 'quality'">
      <div class="kv">
        <div v-for="it in qItems" :key="it.k" class="row">
          <span class="k">{{ it.k }}</span><span class="v">{{ it.v }}</span>
        </div>
        <div class="row">
          <span class="k">结论</span>
          <span class="v"><t-tag :theme="fd.pass ? 'success' : 'danger'" size="small">{{ fd.pass ? 'PASS 通过' : 'FAIL 不通过' }}</t-tag></span>
        </div>
      </div>
      <div v-if="(fd.fails || []).length" class="note err">❌ {{ (fd.fails || []).join('　❌ ') }}</div>
      <div v-if="(fd.warns || []).length" class="note">⚠️ {{ (fd.warns || []).join('　⚠️ ') }}</div>
      <div v-if="backQ" class="note">{{ backQ }}</div>
    </template>

    <template v-else-if="result.step === 'orient'">
      <div class="note">🎯 {{ fd.target }}</div>
      <div class="kv">
        <div v-for="it in oItems" :key="it.k" class="row">
          <span class="k">{{ it.k }}</span><span class="v">{{ it.v }}</span>
        </div>
        <div class="row">
          <span class="k">判定结果</span>
          <span class="v">{{ fd.recLabel }}° → <b :class="fd.rotated ? 'ok' : ''">{{ fd.rotated ? `已顺时针旋转 ${fd.recLabel}° 矫正` : '已正向，无需旋转' }}</b></span>
        </div>
      </div>
      <div class="note">{{ fd.decision }}</div>
      <div class="note">{{ fd.limitation }}</div>
    </template>

    <template v-else-if="result.step === 'det'">
      <div class="kv">
        <div class="row"><span class="k">正面文本框</span><span class="v">{{ fd.count }} 个（四边形 DB 后处理）</span></div>
        <div v-if="bd.count !== undefined" class="row"><span class="k">背面文本框</span><span class="v">{{ bd.count }} 个</span></div>
      </div>
      <div class="note">蓝框 = 检测到的文本行。下一步逐行透视拉正后送 rec。</div>
    </template>

    <template v-else-if="result.step === 'rec'">
      <div class="kv">
        <div class="row"><span class="k">正面识别行</span><span class="v">{{ fd.count }} / {{ fd.det }} 检测框</span></div>
        <div v-if="bd.count !== undefined" class="row"><span class="k">背面识别行</span><span class="v">{{ bd.count }} / {{ bd.det }} 检测框</span></div>
      </div>
      <div class="note">行裁切条带：四边形透视拉正后的行图 + 识别文本 + 置信度。</div>
    </template>

    <template v-else-if="result.step === 'order'">
      <div class="seq">
        <div v-for="(s, i) in (fd.sequence || [])" :key="i"><b>{{ i + 1 }}.</b> {{ s }}</div>
      </div>
    </template>

    <template v-else-if="result.step === 'fields'">
      <div class="typebar">
        <t-tag theme="primary" variant="light">{{ d.documentType }}</t-tag>
        <span class="type-note">{{ d.typeDetection }}</span>
      </div>
      <div v-if="d.mrz" class="fieldcard mrzcard">
        <div class="fl">
          <span>MRZ 机读区</span>
          <span class="src">{{ d.mrz.valid ? `校验通过 ${d.mrz.checksPassed} 项` : '未通过校验' }}</span>
        </div>
        <div class="fv mono">
          {{ d.mrz.documentNumber }} · {{ d.mrz.dateOfBirth || '—' }} · 有效期 {{ d.mrz.expiryDate || '—' }} · {{ d.mrz.sex || '—' }} · {{ d.mrz.nationality || '—' }}
        </div>
        <div class="note" style="margin:4px 0 0">ICAO 9303 校验位通过时，出生/有效期以 MRZ 为权威值</div>
      </div>
      <div v-for="f in fieldDefs" :key="f[0]">
        <div v-if="fieldsMerged[f[0]] !== undefined && fieldsMerged[f[0]] !== ''" class="fieldcard">
          <div class="fl"><span>{{ f[1] }}</span><span class="src">merged</span></div>
          <div class="fv">{{ esc(fieldsMerged[f[0]]) }}</div>
        </div>
      </div>
      <div v-for="f in fieldDefs" :key="'cnh-' + f[0]">
        <div v-if="cnhFields[f[0]] !== undefined && cnhFields[f[0]] !== ''" class="fieldcard">
          <div class="fl"><span>{{ f[1] }}</span><span class="src">cnh</span></div>
          <div class="fv">{{ esc(cnhFields[f[0]]) }}</div>
        </div>
      </div>
      <div class="note">紫 = 锚点行，绿 = 值行。按关键词与邻近文字框补齐缺失字段，并按巴西证件规则校验。</div>
    </template>

    <template v-else-if="result.step === 'validate'">
      <div class="typebar">
        <t-tag :theme="d.verdict === 'pass' ? 'success' : 'danger'" variant="light">{{ d.verdict }}</t-tag>
        <span class="type-note">{{ d.detail }}</span>
      </div>
      <div class="check" v-for="c in checks" :key="c.key">
        <t-tag :theme="tagTheme(c)" size="small">{{ c.pass ? 'PASS' : c.warn ? 'WARN' : 'FAIL' }}</t-tag>
        <div>
          <b>{{ c.label }}</b>
          <div class="cd">{{ c.detail }}</div>
        </div>
      </div>
    </template>

    <div v-else-if="result.step === 'forgery'" class="note">{{ d.detail }}</div>
  </div>
</template>

<style scoped>
.card {
  position: sticky;
  top: 14px;
  max-height: calc(100vh - 28px);
  overflow-y: auto;
  background: var(--td-bg-color-container);
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--td-radius-large);
  padding: 14px 16px;
}

.panel-title {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--td-text-color-placeholder);
  text-transform: uppercase;
  letter-spacing: 0.4px;
  margin-bottom: 10px;
}

.empty { color: var(--td-text-color-placeholder); text-align: center; padding: 40px 0; font-size: 13px; }

.kv { display: grid; gap: 5px; font-size: 13px; }
.row { display: grid; grid-template-columns: auto 1fr; gap: 12px; }
.k { color: var(--td-text-color-placeholder); }
.v {
  font-family: ui-monospace, Menlo, monospace;
  font-size: 12.5px;
  word-break: break-all;
}

.ok { color: var(--td-success-color); }

.note {
  margin-top: 10px;
  padding: 8px 10px;
  border-radius: var(--td-radius-medium);
  background: var(--td-bg-color-secondarycontainer);
  color: var(--td-text-color-placeholder);
  font-size: 12px;
}

.note.err { color: var(--td-error-color); }

.seq {
  font-family: ui-monospace, Menlo, monospace;
  font-size: 12.5px;
  line-height: 1.8;
}

.seq b { color: var(--td-brand-color); }

.typebar { display: flex; align-items: center; gap: 8px; margin-bottom: 10px; flex-wrap: wrap; }
.type-note { color: var(--td-text-color-placeholder); font-size: 12px; }

.fieldcard {
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--td-radius-medium);
  padding: 8px 10px;
  margin-bottom: 8px;
  background: var(--td-bg-color-secondarycontainer);
}

.fl {
  color: var(--td-text-color-placeholder);
  font-size: 12px;
  display: flex;
  justify-content: space-between;
  gap: 8px;
}

.src { font-size: 11px; }

.fv { font-family: ui-monospace, Menlo, monospace; font-size: 14px; margin-top: 2px; word-break: break-all; }

.check {
  display: flex;
  gap: 8px;
  align-items: baseline;
  padding: 6px 0;
  border-bottom: 1px dashed var(--td-component-stroke);
  font-size: 13px;
}

.check:last-child { border-bottom: 0; }

.cd { color: var(--td-text-color-placeholder); font-size: 12px; }
</style>
