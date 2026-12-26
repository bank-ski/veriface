import { onBeforeUnmount, ref, watch, type Ref } from 'vue'
import { createLivenessRun, pickDirection, type LivenessRunDeps, type LivenessState } from './livenessMachine'
import type { ChallengeDirection } from './turnCapture'
import type { LivenessMetadata } from './types'

export interface UseActiveLivenessOptions {
  video: Ref<HTMLVideoElement | null>
  canvas: Ref<HTMLCanvasElement | null>
  enabled: Ref<boolean>
  onComplete: (bestFrame: Blob, metadata: LivenessMetadata) => void
  deps?: Partial<LivenessRunDeps>
}

export function useActiveLiveness(options: UseActiveLivenessOptions) {
  const firstDirection = ref<ChallengeDirection>(pickDirection(options.deps?.random))
  const step = ref(0)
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
      firstDirection: firstDirection.value,
      onState: patch => {
        if (patch.phase !== undefined) phase.value = patch.phase
        if (patch.step !== undefined) step.value = patch.step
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
    firstDirection.value = pickDirection(options.deps?.random)
    step.value = 0
    phase.value = 'ready'
    feedback.value = 'loadingPose'
    error.value = null
    attempt.value += 1
  }

  return { phase, step, firstDirection, feedback, error, retry }
}
