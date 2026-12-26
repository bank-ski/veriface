<script setup lang="ts">
import { onErrorCaptured, ref } from 'vue'
import IdentityFacePage from './pages/IdentityFacePage.vue'

const crashed = ref(false)
const errorMessage = ref('')

onErrorCaptured(err => {
  console.error('[ErrorBoundary] Uncaught render error:', err)
  crashed.value = true
  errorMessage.value = err instanceof Error ? err.message : String(err)
  return false
})

function reload() {
  window.location.reload()
}

function goHome() {
  window.location.href = '/'
}
</script>

<template>
  <div v-if="crashed" class="error-boundary">
    <div class="error-boundary__panel">
      <div class="error-boundary__icon">&#x26A0;</div>
      <h1>Something went wrong</h1>
      <p>This page encountered an error. Try refreshing or navigating back.</p>
      <pre v-if="errorMessage">{{ errorMessage }}</pre>
      <div class="error-boundary__actions">
        <button type="button" class="error-boundary__refresh" @click="reload">Refresh Page</button>
        <button type="button" class="error-boundary__home" @click="goHome">Go Home</button>
      </div>
    </div>
  </div>
  <IdentityFacePage v-else />
</template>

<style scoped>
.error-boundary {
  min-height: 100vh;
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--paper);
  padding: 32px;
}
.error-boundary__panel {
  max-width: 480px;
  text-align: center;
  background: var(--panel);
  border: 1px solid var(--rule);
  padding: 40px;
}
.error-boundary__icon {
  font-size: 40px;
  margin-bottom: 16px;
}
.error-boundary h1 {
  font-size: 20px;
  font-weight: 600;
  color: var(--ink);
  margin-bottom: 8px;
  font-family: var(--sans);
}
.error-boundary p {
  font-size: 14px;
  color: var(--mid);
  margin-bottom: 20px;
  font-family: var(--sans);
  line-height: 1.5;
}
.error-boundary pre {
  font-size: 12px;
  font-family: var(--mono);
  color: #f87171;
  background: var(--flag-soft);
  border: 1px solid var(--rule);
  padding: 16px;
  text-align: left;
  overflow: auto;
  max-height: 120px;
  margin-bottom: 20px;
  white-space: pre-wrap;
  word-break: break-word;
}
.error-boundary__actions {
  display: flex;
  gap: 12px;
  justify-content: center;
}
.error-boundary__refresh,
.error-boundary__home {
  padding: 10px 20px;
  font-weight: 500;
  font-size: 13px;
  cursor: pointer;
  font-family: var(--mono);
}
.error-boundary__refresh {
  border: 1px solid var(--ink);
  background: var(--ink);
  color: var(--paper);
}
.error-boundary__home {
  border: 1px solid var(--rule);
  background: transparent;
  color: var(--mid);
}
</style>
