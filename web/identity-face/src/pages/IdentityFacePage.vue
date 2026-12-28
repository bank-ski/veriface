<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import ActiveLivenessCapture from '../components/ActiveLivenessCapture.vue'
import { ApiError, identityCapture, identityExchange } from '../lib/api'
import { requestLivenessCamera } from '../lib/camera'
import { getLocale, identityErrorKey, t } from '../lib/locale'
import type { IdentityEvent, IdentitySessionResult } from '../lib/types'

const locale = getLocale()
let embedToken = new URLSearchParams(window.location.hash.slice(1)).get('token') || ''

const info = ref<IdentitySessionResult | null>(null)
const capture = ref(false)
const busy = ref(false)
const expired = ref(false)
const error = ref<string | null>(null)
const cameraStream = ref<Promise<MediaStream> | null>(null)

let initialController: AbortController | null = null
let pending: AbortController | null = null
let expiryTimer: ReturnType<typeof setTimeout> | undefined

const emit = (data: IdentityEvent, target: string) => {
  if (window.parent !== window) window.parent.postMessage(data, target)
}

function startCapture() {
  if (busy.value || expired.value) return
  if (!info.value?.challenge) {
    error.value = t('identityFace.sessionExpired')
    return
  }
  error.value = null
  // 同步发起摄像头请求，保留用户手势上下文（iOS WebView 要求）。
  const stream = requestLivenessCamera(navigator.mediaDevices, window.isSecureContext)
  stream.catch(() => {})
  cameraStream.value = stream
  capture.value = true
}

function cancelCapture() {
  if (!busy.value) capture.value = false
}

function fallbackCapture() {
  capture.value = false
  error.value = t('identityFace.cameraRequired')
}

async function complete(frames: Blob[]) {
  const challenge = info.value?.challenge
  if (!info.value || !challenge || pending || expired.value) return
  const controller = new AbortController()
  pending = controller
  busy.value = true
  error.value = null
  try {
    const value = await identityCapture(frames, challenge, {
      token: embedToken,
      locale,
      signal: controller.signal,
      errorMessage: t('identityFace.failed'),
    })
    if (!controller.signal.aborted) {
      info.value = value
      emit({
        source: 'idswyft-identity',
        version: 1,
        embed_session_id: value.embed_session_id,
        type: 'result',
        payload: value,
      }, value.parent_origin)
    }
  } catch (err) {
    if (!controller.signal.aborted && info.value) {
      error.value = t(identityErrorKey(err instanceof ApiError ? err.code : undefined))
      const code = err instanceof ApiError ? err.code || 'IDENTITY_UNAVAILABLE' : 'IDENTITY_UNAVAILABLE'
      if (code === 'FACE_EMBED_EXPIRED' || code === 'IDENTITY_SESSION_USED' ||
          code === 'LIVENESS_CHALLENGE_INVALID' || code === 'LIVENESS_CHALLENGE_EXPIRED') expired.value = true
      emit({
        source: 'idswyft-identity',
        version: 1,
        embed_session_id: info.value.embed_session_id,
        type: 'error',
        payload: { code },
      }, info.value.parent_origin)
    }
  } finally {
    if (pending === controller) {
      pending = null
      busy.value = false
      capture.value = false
    }
  }
}

onMounted(() => {
  window.history.replaceState(window.history.state, '', window.location.pathname + window.location.search)
  if (!embedToken) {
    error.value = t('identityFace.missingSession')
    return
  }
  const controller = new AbortController()
  initialController = controller
  identityExchange({token: embedToken, locale, signal: controller.signal, errorMessage: t('identityFace.failed')})
    .then(exchanged => {
      embedToken = exchanged.token
      return exchanged.session
    })
    .then(value => {
      if (controller.signal.aborted) return
      info.value = value
      emit({
        source: 'idswyft-identity',
        version: 1,
        embed_session_id: value.embed_session_id,
        type: 'ready',
      }, value.parent_origin)
    })
    .catch(err => {
      if (!controller.signal.aborted) {
        error.value = t(identityErrorKey(err instanceof ApiError ? err.code : undefined))
      }
    })
})

watch(() => info.value?.embed_session_id, () => {
  if (expiryTimer !== undefined) {
    clearTimeout(expiryTimer)
    expiryTimer = undefined
  }
  const current = info.value
  if (!current) return
  expiryTimer = setTimeout(() => {
    pending?.abort()
    pending = null
    expired.value = true
    capture.value = false
    busy.value = false
    error.value = t('identityFace.sessionExpired')
    emit({
      source: 'idswyft-identity',
      version: 1,
      embed_session_id: current.embed_session_id,
      type: 'expired',
    }, current.parent_origin)
  }, Math.max(0, Date.parse(current.expires_at) - Date.now()))
})

onBeforeUnmount(() => {
  initialController?.abort()
  pending?.abort()
  if (expiryTimer !== undefined) clearTimeout(expiryTimer)
})

const authenticate = computed(() => info.value?.mode === 'authenticate')
const result = computed(() => (expired.value ? null : info.value?.result ?? null))
const unavailable = computed(() => expired.value || (!info.value && !!error.value))
const ready = computed(() => !!info.value && !capture.value && !result.value && !unavailable.value)
const titleKey = computed(() => {
  if (unavailable.value) return 'identityFace.unavailable'
  if (result.value) {
    if (result.value.matched) return authenticate.value ? 'identityFace.authenticated' : 'identityFace.verified'
    return 'identityFace.notPassed'
  }
  if (info.value) return authenticate.value ? 'identityFace.authenticateTitle' : 'identityFace.verifyTitle'
  return 'identityFace.loadingTitle'
})
const outcomeTextKey = computed(() => {
  if (!result.value) return 'identityFace.restart'
  if (result.value.failure_code) return identityErrorKey(result.value.failure_code)
  return result.value.matched ? 'identityFace.done' : 'identityFace.failed'
})
const descriptionKey = computed(() => {
  if (capture.value) return 'identityFace.captureHint'
  return authenticate.value ? 'identityFace.authenticateDescription' : 'identityFace.verifyDescription'
})

const tips = [
  {
    key: 'light',
    path: 'M12 3v2.25m6.364.386-1.591 1.591M21 12h-2.25m-.386 6.364-1.591-1.591M12 18.75V21m-4.773-4.227-1.591 1.591M5.25 12H3m4.227-4.773L5.636 5.636M15.75 12a3.75 3.75 0 1 1-7.5 0 3.75 3.75 0 0 1 7.5 0Z',
  },
  {
    key: 'uncovered',
    path: 'M15.182 15.182a4.5 4.5 0 0 1-6.364 0M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0ZM9.75 9.75c0 .414-.168.75-.375.75S9 10.164 9 9.75 9.168 9 9.375 9s.375.336.375.75Zm-.375 0h.008v.015h-.008V9.75Zm5.625 0c0 .414-.168.75-.375.75s-.375-.336-.375-.75.168-.75.375-.75.375.336.375.75Zm-.375 0h.008v.015h-.008V9.75Z',
  },
  {
    key: 'turn',
    path: 'M16.023 9.348h4.992v-.001M2.985 19.644v-4.992m0 0h4.992m-4.993 0 3.181 3.183a8.25 8.25 0 0 0 13.803-3.7M4.031 9.865a8.25 8.25 0 0 1 13.803-3.7l3.181 3.182m0-4.991v4.99',
  },
]
</script>

<template>
  <main :class="capture ? 'identity-face identity-face--capturing' : 'identity-face'">
    <div class="identity-face__content">
      <div class="identity-face__badge">
        <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.5" stroke="currentColor" aria-hidden="true">
          <path stroke-linecap="round" stroke-linejoin="round" d="M9 12.75 11.25 15 15 9.75m-3-7.036A11.959 11.959 0 0 1 3.598 6 11.99 11.99 0 0 0 3 9.749c0 5.592 3.824 10.29 9 11.623 5.176-1.332 9-6.03 9-11.622 0-1.31-.21-2.571-.598-3.751h-.152c-3.196 0-6.1-1.248-8.25-3.285Z" />
        </svg>
        {{ t('identityFace.secure') }}
      </div>
      <header class="identity-face__header">
        <h1>{{ t(titleKey) }}</h1>
        <p v-if="info && !result && !unavailable">{{ t(descriptionKey) }}</p>
      </header>

      <template v-if="ready">
        <div class="identity-face__illustration" aria-hidden="true">
          <svg viewBox="0 0 180 180" fill="none">
            <path class="identity-face__corners" d="M34 61V43a9 9 0 019-9h18m58 0h18a9 9 0 019 9v18m0 58v18a9 9 0 01-9 9h-18m-58 0H43a9 9 0 01-9-9v-18" />
            <path d="M59 78c0-25 12-39 31-39s31 14 31 39v16c0 23-14 42-31 42S59 117 59 94V78Z" />
            <path d="M76 82v7m28-7v7M80 111c6 5 14 5 20 0M90 90v9" />
            <path class="identity-face__shoulders" d="M48 147c5-9 13-13 23-16m38 0c10 3 18 7 23 16" />
          </svg>
        </div>
        <ul class="identity-face__tips">
          <li v-for="tip in tips" :key="tip.key">
            <span>
              <svg xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.5" stroke="currentColor" aria-hidden="true">
                <path stroke-linecap="round" stroke-linejoin="round" :d="tip.path" />
              </svg>
            </span>
            {{ t(`identityFace.${tip.key}`) }}
          </li>
        </ul>
      </template>

      <div v-if="capture" class="identity-face__capture">
        <ActiveLivenessCapture
          :initial-stream="cameraStream"
          :is-processing="busy"
          :actions="info?.challenge?.actions ?? []"
          :frames-per-action="info?.challenge?.frames_per_action ?? 0"
          @complete="complete"
          @cancel="cancelCapture"
          @fallback="fallbackCapture"
        />
      </div>

      <div v-if="!info && !error" class="identity-face__loading" role="status">
        <span class="identity-face__spinner"></span>{{ t('identityFace.loading') }}
      </div>

      <section v-if="result || unavailable" class="identity-face__outcome" aria-live="polite">
        <div :class="['identity-face__result-icon', { 'identity-face__result-icon--error': !result?.matched }]">
          <svg v-if="result?.matched" xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.5" stroke="currentColor" aria-hidden="true">
            <path stroke-linecap="round" stroke-linejoin="round" d="m4.5 12.75 6 6 9-13.5" />
          </svg>
          <svg v-else xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke-width="1.5" stroke="currentColor" aria-hidden="true">
            <path stroke-linecap="round" stroke-linejoin="round" d="M12 9v3.75m9-.75a9 9 0 1 1-18 0 9 9 0 0 1 18 0Zm-9 3.75h.008v.008H12v-.008Z" />
          </svg>
        </div>
        <p>{{ t(outcomeTextKey) }}</p>
      </section>

      <p v-if="error" role="alert" class="identity-face__error">{{ error }}</p>

      <div v-if="ready" class="identity-face__actions">
        <button
          type="button"
          class="identity-face__primary"
          :disabled="busy || expired"
          @click="startCapture"
        >
          {{ t(authenticate ? 'identityFace.authenticateStart' : 'identityFace.verifyStart') }}
        </button>
        <p class="identity-face__notice">{{ t(authenticate ? 'identityFace.retention' : 'identityFace.fixedReference') }}</p>
      </div>
    </div>
  </main>
</template>
