import { actionFeedback, type FacePose, type PoseFeedback } from './actionCapture'
import type { LivenessAction, LivenessPhase } from './types'

export interface LivenessState {
  phase: LivenessPhase
  step: number
  totalSteps: number
  currentAction: LivenessAction | null
  feedback: PoseFeedback | 'loadingPose'
  error: string | null
}

export interface PoseDetector {
  detectFacePose(frame: HTMLCanvasElement, preview: HTMLVideoElement): Promise<FacePose>
}

export interface LivenessRunDeps {
  now(): number
  setTimeout(fn: () => void, ms: number): unknown
  clearTimeout(handle: unknown): void
  loadPose(): Promise<PoseDetector>
}

const MODEL_TIMEOUT_MS = 20000
const CHALLENGE_TIMEOUT_MS = 60000
const ACTION_TIMEOUT_MS = 10000
const SAMPLE_INTERVAL_MS = 100

const defaultDeps: LivenessRunDeps = {
  now: () => performance.now(),
  setTimeout: (fn, ms) => globalThis.setTimeout(fn, ms) as unknown,
  clearTimeout: handle => {
    if (handle !== undefined && handle !== null) globalThis.clearTimeout(handle as number)
  },
  loadPose: async () => {
    const model = await import('./facePose')
    await model.loadFacePoseModels()
    return { detectFacePose: model.detectFacePose }
  },
}

export interface CreateLivenessRunOptions {
  video: HTMLVideoElement
  canvas: HTMLCanvasElement
  actions: LivenessAction[]
  framesPerAction: number
  onState(patch: Partial<LivenessState>): void
  onComplete(frames: Blob[]): void
  deps?: Partial<LivenessRunDeps>
}

export function createLivenessRun(options: CreateLivenessRunOptions): { stop(): void } {
  const deps: LivenessRunDeps = { ...defaultDeps, ...options.deps }
  const { video, canvas, actions, framesPerAction } = options
  let stopped = false
  let timer: unknown
  let deadline: unknown
  let actionDeadline: unknown
  let step = 0
  let mouthBaseline: number | null = null
  let segment: Blob[] = []
  let segmentMouths: number[] = []
  let lastVideoTime = -1
  const collected: Blob[] = []

  const fail = (key: string) => {
    if (stopped) return
    stopped = true
    deps.clearTimeout(timer)
    deps.clearTimeout(deadline)
    deps.clearTimeout(actionDeadline)
    options.onState({ error: key, phase: 'failed' })
  }
  const startActionTimer = () => {
    deps.clearTimeout(actionDeadline)
    actionDeadline = deps.setTimeout(() => fail('liveness.actionTimeout'), ACTION_TIMEOUT_MS)
  }
  const encodeFrame = (): Promise<Blob> => new Promise((resolve, reject) => {
    canvas.toBlob(blob => {
      if (blob) resolve(blob)
      else reject(new Error('frame capture failed'))
    }, 'image/jpeg', 0.85)
  })

  if (!actions.length || !Number.isInteger(framesPerAction) || framesPerAction <= 0) {
    fail('liveness.challengeUnavailable')
    return { stop() {} }
  }
  const context = canvas.getContext('2d')
  if (!context) {
    fail('liveness.canvasContextUnavailable')
    return { stop() {} }
  }

  deadline = deps.setTimeout(() => fail('liveness.poseUnavailable'), MODEL_TIMEOUT_MS)
  void deps.loadPose().then(async detector => {
    if (stopped) return
    deps.clearTimeout(deadline)
    deadline = deps.setTimeout(() => fail('liveness.challengeTimeout'), CHALLENGE_TIMEOUT_MS)
    options.onState({
      phase: 'action', step: 0, totalSteps: actions.length,
      currentAction: actions[0], feedback: 'noFace',
    })
    startActionTimer()

    const sample = async () => {
      if (stopped) return
      if (video.readyState >= 2 && video.currentTime !== lastVideoTime && video.videoWidth > 0) {
        lastVideoTime = video.currentTime
        const scale = Math.min(1, 1280 / Math.max(video.videoWidth, video.videoHeight))
        const width = Math.round(video.videoWidth * scale)
        const height = Math.round(video.videoHeight * scale)
        if (canvas.width !== width) canvas.width = width
        if (canvas.height !== height) canvas.height = height
        context.drawImage(video, 0, 0, width, height)
        const pose = await detector.detectFacePose(canvas, video)
        if (stopped) return
        const action = actions[step]
        const feedback = actionFeedback(action, pose, mouthBaseline)
        options.onState({ feedback, phase: 'action', step, currentAction: action, totalSteps: actions.length })
        if (feedback === 'holdStill' && 'yaw' in pose) {
          let blob: Blob
          try {
            blob = await encodeFrame()
          } catch {
            fail('liveness.frameCaptureFailed')
            return
          }
          if (stopped) return
          segment.push(blob)
          if (action === 'straight') segmentMouths.push(pose.mouth)
          if (segment.length >= framesPerAction) {
            if (action === 'straight' && segmentMouths.length > 0) {
              mouthBaseline = Math.min(...segmentMouths)
            }
            collected.push(...segment)
            segment = []
            segmentMouths = []
            step += 1
            if (step >= actions.length) {
              deps.clearTimeout(deadline)
              deps.clearTimeout(actionDeadline)
              stopped = true
              options.onState({ phase: 'capturing' })
              options.onState({ phase: 'completed' })
              options.onComplete(collected)
              return
            }
            startActionTimer()
            options.onState({
              phase: 'action', step, totalSteps: actions.length, currentAction: actions[step],
              feedback: actionFeedback(actions[step], pose, mouthBaseline),
            })
          }
        } else {
          segment = []
          segmentMouths = []
        }
      }
      if (stopped) return
      timer = deps.setTimeout(() => {
        void sample().catch(() => fail('liveness.poseUnavailable'))
      }, SAMPLE_INTERVAL_MS)
    }
    await sample()
  }).catch(() => fail('liveness.poseUnavailable'))

  return {
    stop() {
      stopped = true
      deps.clearTimeout(timer)
      deps.clearTimeout(deadline)
      deps.clearTimeout(actionDeadline)
    },
  }
}
