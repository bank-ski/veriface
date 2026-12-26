<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { mapCameraError, requestLivenessCamera, type CameraErrorInfo } from '../lib/camera'
import { getLocale, t } from '../lib/locale'
import { opposite } from '../lib/turnCapture'
import type { LivenessMetadata } from '../lib/types'
import { useActiveLiveness } from '../lib/useActiveLiveness'
import { playVoicePrompt, preloadVoicePrompts, stopVoicePrompt } from '../lib/voicePrompts'

const props = withDefaults(defineProps<{
  initialStream?: Promise<MediaStream> | null
  isProcessing?: boolean
}>(), {
  initialStream: null,
  isProcessing: false,
})

const emit = defineEmits<{
  complete: [blob: Blob, metadata: LivenessMetadata]
  cancel: []
  fallback: []
}>()

const STREAM_READY_TIMEOUT_MS = 8000
const locale = getLocale()
const videoDims = { w: 480, h: 640 } as const
const faceOval = {
  cx: videoDims.w / 2,
  cy: videoDims.h * 0.42,
  rx: videoDims.w * 0.27,
  ry: videoDims.h * 0.265,
}
const frameStyle = {
  position: 'relative',
  width: '100%',
  maxWidth: '340px',
  margin: '0 auto',
  background: 'var(--paper)',
  border: '0',
  borderRadius: '24px',
  overflow: 'hidden',
  fontFamily: 'var(--sans)',
  color: 'var(--ink)',
} as const
const videoStyle = {
  display: 'block',
  width: '100%',
  height: '100%',
  objectFit: 'cover',
  transform: 'scaleX(-1)',
} as const
const previewStyle = {
  position: 'relative',
  width: '100%',
  aspectRatio: `${videoDims.w}/${videoDims.h}`,
} as const

const videoEl = ref<HTMLVideoElement | null>(null)
const canvasEl = ref<HTMLCanvasElement | null>(null)
const cameraRequested = ref(props.initialStream != null)
const streamReady = ref(false)
const cameraError = ref<CameraErrorInfo | null>(null)

let stream: MediaStream | null = null
let requestId = 0
let readyTimer: ReturnType<typeof setTimeout> | undefined
let removePlayingListener: (() => void) | null = null

function stopStream() {
  requestId += 1
  removePlayingListener?.()
  removePlayingListener = null
  if (stream) {
    stream.getTracks().forEach(track => track.stop())
    stream = null
  }
  if (readyTimer !== undefined) {
    clearTimeout(readyTimer)
    readyTimer = undefined
  }
}

function failPlayback(key: string, id: number) {
  if (id !== requestId) return
  stopStream()
  cameraError.value = { key, allowFallback: false }
}

async function attachStream(promise: Promise<MediaStream>, id: number) {
  try {
    const mediaStream = await promise
    if (id !== requestId) {
      mediaStream.getTracks().forEach(track => track.stop())
      return
    }
    stream = mediaStream
    await nextTick()
    const video = videoEl.value
    if (!video) {
      mediaStream.getTracks().forEach(track => track.stop())
      stream = null
      cameraError.value = { key: 'liveness.errVideoStart', allowFallback: false }
      return
    }
    video.srcObject = mediaStream
    const onPlaying = () => {
      if (id !== requestId) return
      if (readyTimer !== undefined) {
        clearTimeout(readyTimer)
        readyTimer = undefined
      }
      streamReady.value = true
    }
    video.addEventListener('playing', onPlaying, { once: true })
    removePlayingListener = () => video.removeEventListener('playing', onPlaying)
    readyTimer = setTimeout(() => failPlayback('liveness.errTimeout', id), STREAM_READY_TIMEOUT_MS)
    video.play().catch(() => failPlayback('liveness.errVideoStart', id))
  } catch (err) {
    if (id !== requestId) return
    stopStream()
    const info = mapCameraError(err)
    console.error('Camera access failed:', err)
    if (info.allowFallback) emit('fallback')
    else cameraError.value = info
  }
}

function startCameraPromise(promise: Promise<MediaStream>) {
  stopStream()
  const id = requestId
  cameraError.value = null
  cameraRequested.value = true
  streamReady.value = false
  void attachStream(promise, id)
}

function requestCamera() {
  // 必须在用户点击事件中同步调用 getUserMedia，保留 iOS 手势上下文。
  startCameraPromise(requestLivenessCamera(navigator.mediaDevices, window.isSecureContext))
}

function handleComplete(blob: Blob, metadata: LivenessMetadata) {
  stopStream()
  emit('complete', blob, metadata)
}

const { phase, step, firstDirection, feedback, error, retry } = useActiveLiveness({
  video: videoEl,
  canvas: canvasEl,
  enabled: streamReady,
  onComplete: handleComplete,
})

const turnDirection = computed(() => (step.value === 1 ? firstDirection.value : opposite(firstDirection.value)))
const steps = computed(() => [
  'stepAlign',
  firstDirection.value === 'left' ? 'stepLeft' : 'stepRight',
  'stepCenter',
  firstDirection.value === 'left' ? 'stepRight' : 'stepLeft',
  'stepCenter',
])
const progress = computed(() => step.value / steps.value.length)
const borderState = computed(() => {
  if (phase.value === 'failed') return 'fail'
  if (phase.value === 'completed') return 'success'
  return phase.value === 'turn' || phase.value === 'return_center' ? 'active' : 'idle'
})
const showScanLine = computed(() => phase.value !== 'completed' && phase.value !== 'failed')
const challengeActive = computed(() => phase.value === 'turn' || phase.value === 'return_center')
const ovalStroke = computed(() => {
  if (borderState.value === 'fail') return '#ff3b5c'
  if (borderState.value === 'success') return '#00d4b4'
  return '#c4a5ff'
})
const instructionText = computed(() => {
  if (phase.value === 'ready') return t('liveness.instructionReady')
  if (phase.value === 'turn') {
    return turnDirection.value === 'left' ? t('liveness.instructionTurnLeft') : t('liveness.instructionTurnRight')
  }
  if (phase.value === 'return_center') return t('liveness.instructionReturn')
  if (phase.value === 'capturing') return t('liveness.instructionCapturing')
  if (phase.value === 'completed') return t('liveness.instructionCaptured')
  return t('liveness.instructionFailed')
})
const instructionColor = computed(() => {
  if (phase.value === 'completed') return '#198367'
  if (phase.value === 'failed') return '#ff3b5c'
  return 'var(--ink)'
})
const showPoseFeedback = computed(
  () => streamReady.value && !['failed', 'capturing', 'completed'].includes(phase.value),
)
const arrowStyle = computed(() => ({
  position: 'absolute' as const,
  top: '42%',
  left: turnDirection.value === 'right' ? 'auto' : '16px',
  right: turnDirection.value === 'right' ? '16px' : 'auto',
  transform: 'translateY(-50%)',
  zIndex: 5,
}))
const arrowPath = computed(() =>
  turnDirection.value === 'right' ? 'M5 12h14m0 0l-6-6m6 6l-6 6' : 'M19 12H5m0 0l6-6m-6 6l6 6',
)
const cameraErrorText = computed(() => (cameraError.value ? t(cameraError.value.key, cameraError.value.params) : ''))
const feedbackText = computed(() => t(`liveness.${feedback.value}`))
const errorText = computed(() => (error.value ? t(error.value) : ''))

onMounted(() => {
  preloadVoicePrompts(locale, ['align', 'turn_left', 'turn_right', 'retry', 'complete'])
  if (props.initialStream) startCameraPromise(props.initialStream)
})

watch([streamReady, phase, turnDirection], () => {
  if (!streamReady.value) return
  if (phase.value === 'ready') playVoicePrompt(locale, 'align')
  else if (phase.value === 'turn') playVoicePrompt(locale, turnDirection.value === 'left' ? 'turn_left' : 'turn_right')
  else if (phase.value === 'return_center') playVoicePrompt(locale, 'align')
  else if (phase.value === 'failed') playVoicePrompt(locale, 'retry')
  else if (phase.value === 'completed') playVoicePrompt(locale, 'complete')
})

onBeforeUnmount(() => {
  stopStream()
  stopVoicePrompt()
})
</script>

<template>
  <div v-if="!cameraRequested" :style="frameStyle" class="lv-frame--app">
    <div class="lv-intro">
      <h2 class="lv-intro-title">{{ t('liveness.introTitle') }}</h2>
      <p class="lv-intro-body">{{ t('liveness.introBody') }}</p>
      <button type="button" class="lv-btn-primary" @click="requestCamera">{{ t('liveness.startCamera') }}</button>
      <button type="button" class="lv-btn-ghost" @click="emit('cancel')">{{ t('identityFace.cancel') }}</button>
    </div>
  </div>

  <div v-else-if="cameraError" :style="frameStyle" class="lv-frame--app">
    <div class="lv-intro">
      <h2 class="lv-intro-title lv-intro-title--err">{{ t('liveness.errTitle') }}</h2>
      <p class="lv-intro-body">{{ cameraErrorText }}</p>
      <button type="button" class="lv-btn-primary" @click="requestCamera">{{ t('liveness.tryAgain') }}</button>
      <button type="button" class="lv-btn-ghost" @click="emit('cancel')">{{ t('identityFace.cancel') }}</button>
    </div>
  </div>

  <div v-else :style="frameStyle" class="lv-frame--app">
    <div class="lv-preview" :style="previewStyle">
      <video ref="videoEl" autoPlay playsInline muted :style="videoStyle"></video>
      <canvas ref="canvasEl" style="display: none"></canvas>

      <svg
        :style="{ position: 'absolute', inset: 0, width: '100%', height: '100%', pointerEvents: 'none', zIndex: 2 }"
        :viewBox="`0 0 ${videoDims.w} ${videoDims.h}`"
        preserveAspectRatio="none"
      >
        <defs>
          <mask id="face-oval-mask">
            <rect :width="videoDims.w" :height="videoDims.h" fill="white" />
            <ellipse :cx="faceOval.cx" :cy="faceOval.cy" :rx="faceOval.rx" :ry="faceOval.ry" fill="black" />
          </mask>
        </defs>
        <rect
          :width="videoDims.w"
          :height="videoDims.h"
          fill="rgba(4,13,26,0.55)"
          mask="url(#face-oval-mask)"
        />
        <ellipse
          :cx="faceOval.cx"
          :cy="faceOval.cy"
          :rx="faceOval.rx"
          :ry="faceOval.ry"
          fill="none"
          :stroke="ovalStroke"
          :stroke-width="2.5"
          :class="`lv-oval lv-oval--${borderState}`"
        />
      </svg>

      <div v-if="showScanLine" :class="['lv-scan', { 'lv-scan--fast': challengeActive }]"></div>

      <div v-if="phase === 'turn'" :style="arrowStyle">
        <div class="lv-arrow-pulse">
          <svg width="52" height="52" viewBox="0 0 24 24" fill="none">
            <path
              :d="arrowPath"
              stroke="#c4a5ff"
              :stroke-width="2.5"
              stroke-linecap="round"
              stroke-linejoin="round"
            />
          </svg>
        </div>
      </div>

      <div v-if="challengeActive" style="position: absolute; top: 12px; right: 12px; z-index: 5">
        <svg width="44" height="44" viewBox="0 0 44 44">
          <circle cx="22" cy="22" r="18" fill="none" stroke="rgba(0,212,180,0.12)" :stroke-width="3" />
          <circle
            cx="22"
            cy="22"
            r="18"
            fill="none"
            :stroke="progress > 0.75 ? '#ffb547' : '#00d4b4'"
            :stroke-width="3"
            stroke-linecap="round"
            :stroke-dasharray="`${2 * Math.PI * 18}`"
            :stroke-dashoffset="`${2 * Math.PI * 18 * (1 - Math.max(0, Math.min(1, progress)))}`"
            transform="rotate(-90 22 22)"
            style="transition: stroke-dashoffset 0.1s linear, stroke 0.3s"
          />
        </svg>
      </div>

      <div v-if="isProcessing" class="lv-processing">
        <div class="lv-processing-spinner"></div>
        <p class="lv-processing-text">{{ t('liveness.processing') }}</p>
        <p class="lv-processing-sub">{{ t('identityFace.processingHint') }}</p>
      </div>

      <button v-if="!isProcessing" type="button" class="lv-cancel" @click="emit('cancel')">
        {{ t('identityFace.cancel') }}
      </button>
    </div>

    <div v-if="!isProcessing" class="lv-bar">
      <p class="lv-bar-text" aria-live="polite" :style="{ color: instructionColor }">{{ instructionText }}</p>
      <p v-if="error" role="alert" class="lv-bar-error">{{ errorText }}</p>
      <p v-if="showPoseFeedback" class="lv-pose-feedback" role="status">{{ feedbackText }}</p>
      <ol class="lv-steps" :aria-label="t('liveness.stepsLabel')">
        <li
          v-for="(key, i) in steps"
          :key="i"
          :aria-current="i === step ? 'step' : undefined"
          :class="i < step ? 'lv-step--done' : i === step ? 'lv-step--current' : undefined"
        >
          <span aria-hidden="true">{{ i < step ? '✓' : i + 1 }}</span>{{ t(`liveness.${key}`) }}
        </li>
      </ol>
      <button v-if="phase === 'failed'" type="button" class="lv-btn-retry" @click="retry">
        {{ t('liveness.tryAgain') }}
      </button>
    </div>
  </div>
</template>
