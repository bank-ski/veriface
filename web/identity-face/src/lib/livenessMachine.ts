import {
  opposite,
  poseFeedback,
  shouldCaptureTurnPeak,
  stepConfirmed,
  updatePoseHold,
  type ChallengeDirection,
  type FacePose,
  type PoseFeedback,
  type PoseHold,
} from './turnCapture'
import type { AnalysisFrame, AnalysisFramePhase, LivenessMetadata, LivenessPhase } from './types'

export interface LivenessState {
  phase: LivenessPhase
  step: number
  firstDirection: ChallengeDirection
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
  createCanvas(): HTMLCanvasElement
  screen(): { width: number; height: number }
  loadPose(): Promise<PoseDetector>
  random(): number
}

const PHASES: LivenessPhase[] = ['ready', 'turn', 'return_center', 'turn', 'return_center']
const FRAME_PHASES: AnalysisFramePhase[] = ['turn1_start', 'turn1_peak', 'turn1_return', 'turn_peak', 'turn_return']
const CHALLENGE_TIMEOUT_MS = 35000
const MODEL_TIMEOUT_MS = 20000
const SAMPLE_INTERVAL_MS = 100
const VIRTUAL_CAMERA_REGEX = /obs|virtual|manycam|snap camera|fake|xsplit|streamlabs/i
const MAX_ANALYSIS_FRAME_CHARS = 200_000

export function pickDirection(random: () => number = Math.random): ChallengeDirection {
  return random() < 0.5 ? 'left' : 'right'
}

function encodeAnalysisFrame(source: HTMLCanvasElement, canvas: HTMLCanvasElement): string {
  const scale = Math.min(1, 640 / source.width, 480 / source.height)
  canvas.width = Math.round(source.width * scale)
  canvas.height = Math.round(source.height * scale)
  const context = canvas.getContext('2d')
  if (!context) throw new Error('Canvas unavailable')
  context.drawImage(source, 0, 0, canvas.width, canvas.height)
  const encoded = canvas.toDataURL('image/jpeg', 0.7).replace(/^data:image\/jpeg;base64,/, '')
  if (!encoded || encoded.length > MAX_ANALYSIS_FRAME_CHARS) throw new Error('Invalid capture')
  return encoded
}

const defaultDeps: LivenessRunDeps = {
  now: () => performance.now(),
  setTimeout: (fn, ms) => window.setTimeout(fn, ms),
  clearTimeout: handle => window.clearTimeout(handle as number),
  createCanvas: () => document.createElement('canvas'),
  screen: () => ({ width: window.innerWidth, height: window.innerHeight }),
  loadPose: async () => {
    const model = await import('./facePose')
    await model.loadFacePoseModels()
    return { detectFacePose: model.detectFacePose }
  },
  random: Math.random,
}

export interface CreateLivenessRunOptions {
  video: HTMLVideoElement
  canvas: HTMLCanvasElement
  firstDirection: ChallengeDirection
  onState(patch: Partial<LivenessState>): void
  onComplete(blob: Blob, metadata: LivenessMetadata): void
  deps?: Partial<LivenessRunDeps>
}

export function createLivenessRun(options: CreateLivenessRunOptions): { stop(): void } {
  const deps: LivenessRunDeps = { ...defaultDeps, ...options.deps }
  const { video, canvas, firstDirection } = options
  let stopped = false
  let timer: unknown
  let deadline: unknown
  let currentStep = 0
  let hold: PoseHold | null = null
  let baseline = 0
  let lastVideoTime = -1
  let startedAt = 0
  let pendingPeaks: AnalysisFrame[] = []
  const frames: AnalysisFrame[] = []

  const fail = (key: string) => {
    if (stopped) return
    stopped = true
    deps.clearTimeout(timer)
    deps.clearTimeout(deadline)
    options.onState({ error: key, phase: 'failed' })
  }

  const context = canvas.getContext('2d')
  if (!context) {
    fail('liveness.canvasContextUnavailable')
    return { stop() {} }
  }
  const label = (video.srcObject as MediaStream | null)?.getVideoTracks()[0]?.label
  const analysisCanvas = deps.createCanvas()

  deadline = deps.setTimeout(() => fail('liveness.poseUnavailable'), MODEL_TIMEOUT_MS)
  void deps.loadPose().then(async detector => {
    if (stopped) return
    deps.clearTimeout(deadline)
    startedAt = deps.now()
    deadline = deps.setTimeout(() => fail('liveness.challengeTimeout'), CHALLENGE_TIMEOUT_MS)
    options.onState({ feedback: 'noFace' })

    const sample = async () => {
      if (stopped) return
      if (video.readyState >= 2 && video.currentTime !== lastVideoTime && video.videoWidth > 0) {
        lastVideoTime = video.currentTime
        const timestamp = deps.now()
        const scale = Math.min(1, 1280 / Math.max(video.videoWidth, video.videoHeight))
        const width = Math.round(video.videoWidth * scale)
        const height = Math.round(video.videoHeight * scale)
        if (canvas.width !== width) canvas.width = width
        if (canvas.height !== height) canvas.height = height
        context.drawImage(video, 0, 0, width, height)
        const pose = await detector.detectFacePose(canvas, video)
        if (stopped) return
        const indication = poseFeedback(pose, currentStep, firstDirection, baseline)
        options.onState({ feedback: indication })
        const lastHold = hold
        hold = updatePoseHold(hold, indication, timestamp)
        if (!hold || lastHold?.since !== hold.since) pendingPeaks = []

        if (hold && 'yaw' in pose) {
          const captureFrame = (phase: AnalysisFramePhase): AnalysisFrame => ({
            phase,
            timestamp,
            frame_base64: encodeAnalysisFrame(canvas, analysisCanvas),
          })
          if (stepConfirmed(currentStep, hold, startedAt)) {
            frames.push(...pendingPeaks, captureFrame(FRAME_PHASES[currentStep]))
            pendingPeaks = []
            if (currentStep === 0 || currentStep === 2) baseline = pose.yaw
            if (currentStep === 2) frames.push({ ...frames[frames.length - 1], phase: 'turn_start' })
            currentStep += 1
            hold = null
            options.onState({ step: currentStep })
            if (currentStep === FRAME_PHASES.length) {
              deps.clearTimeout(deadline)
              options.onState({ phase: 'capturing' })
              // 自拍与最终分析帧来自同一次曝光。
              canvas.toBlob(blob => {
                if (stopped) return
                if (!blob) {
                  fail('liveness.frameCaptureFailed')
                  return
                }
                stopped = true
                options.onState({ phase: 'completed' })
                const screen = deps.screen()
                options.onComplete(blob, {
                  challenge_type: 'head_turn',
                  challenge_direction: opposite(firstDirection),
                  frames,
                  start_timestamp: startedAt,
                  end_timestamp: timestamp,
                  screen_width: screen.width,
                  screen_height: screen.height,
                  virtual_camera_check: label
                    ? { label, suspected_virtual: VIRTUAL_CAMERA_REGEX.test(label) }
                    : undefined,
                })
              }, 'image/jpeg', 0.92)
              return
            }
            options.onState({
              phase: PHASES[currentStep],
              feedback: currentStep === 1 || currentStep === 3 ? 'turnFurther' : 'lookStraight',
            })
          } else if (shouldCaptureTurnPeak(currentStep, pendingPeaks.map(frame => frame.timestamp), timestamp)) {
            pendingPeaks.push(captureFrame('turn_peak'))
          }
        }
      }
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
    },
  }
}
