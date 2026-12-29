import { onBeforeUnmount, ref, watch, type Ref } from 'vue'
import { createLivenessRun, type LivenessRunDeps, type LivenessState } from './livenessMachine'
import type { LivenessAction } from './types'

export interface UseActiveLivenessOptions {
  video: Ref<HTMLVideoElement | null>
  canvas: Ref<HTMLCanvasElement | null>
  enabled: Ref<boolean>
  actions: Ref<LivenessAction[]>
  framesPerAction: Ref<number>
  onComplete: (frames: Blob[]) => void
  deps?: Partial<LivenessRunDeps>
}

export function useActiveLiveness(options: UseActiveLivenessOptions) {
  const step = ref(0)
  const totalSteps = ref(0)
  const phase = ref<LivenessState['phase']>('ready')
  const feedback = ref<LivenessState['feedback']>('loadingPose')
  const error = ref<string | null>(null)
  const attempt = ref(0)
  let run: { stop(): void } | null = null

  const stop = () => {
    run?.stop()
    run = null
  }

  const start = () => {
    stop()
    const video = options.video.value
    const canvas = options.canvas.value
    if (!options.enabled.value || !video || !canvas) return
    run = createLivenessRun({
      video,
      canvas,
      actions: options.actions.value,
      framesPerAction: options.framesPerAction.value,
      onState: patch => {
        if (patch.phase !== undefined) phase.value = patch.phase
        if (patch.step !== undefined) step.value = patch.step
        if (patch.totalSteps !== undefined) totalSteps.value = patch.totalSteps
        if (patch.feedback !== undefined) feedback.value = patch.feedback
        if (patch.error !== undefined) error.value = patch.error
      },
      onComplete: options.onComplete,
      deps: options.deps,
    })
  }

  watch([options.enabled, options.video, options.canvas, attempt], start, { immediate: true })
  onBeforeUnmount(stop)

  const retry = () => {
    step.value = 0
    totalSteps.value = 0
    phase.value = 'ready'
    feedback.value = 'loadingPose'
    error.value = null
    attempt.value += 1
  }

  return { phase, step, totalSteps, feedback, error, retry }
}
