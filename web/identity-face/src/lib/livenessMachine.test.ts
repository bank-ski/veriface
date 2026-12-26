import { describe, expect, it } from 'bun:test'
import { createLivenessRun, pickDirection, type LivenessState } from './livenessMachine'
import type { FacePose } from './turnCapture'
import type { LivenessMetadata } from './types'

interface Harness {
  states: Partial<LivenessState>[]
  completed: Array<{ blob: Blob; metadata: LivenessMetadata }>
  advanceTo(target: number): Promise<void>
  stop(): void
}

function createHarness(poseAt: (now: number) => FacePose, options: { loadPose?: () => Promise<{ detectFacePose: (frame: HTMLCanvasElement, preview: HTMLVideoElement) => Promise<FacePose> }> } = {}): Harness {
  let now = 0
  let nextTimerId = 1
  const timers = new Map<number, { id: number; at: number; fn: () => void }>()
  const states: Partial<LivenessState>[] = []
  const completed: Array<{ blob: Blob; metadata: LivenessMetadata }> = []
  let exposure = 0

  const flush = async () => {
    for (let i = 0; i < 50; i += 1) await Promise.resolve()
  }
  const setTimeout = (fn: () => void, ms: number) => {
    const id = nextTimerId++
    timers.set(id, { id, at: now + ms, fn })
    return id
  }
  const clearTimeout = (handle: unknown) => {
    timers.delete(handle as number)
  }

  const canvas = {
    width: 640,
    height: 480,
    getContext: () => ({ drawImage: () => { exposure = now } }),
    toBlob: (callback: (blob: Blob | null) => void) => callback(new Blob([String(exposure)], { type: 'image/jpeg' })),
  } as unknown as HTMLCanvasElement

  const createCanvas = () => {
    let analysisExposure = 0
    return {
      width: 0,
      height: 0,
      getContext: () => ({ drawImage: () => { analysisExposure = exposure } }),
      toDataURL: () => `data:image/jpeg;base64,${btoa(String(analysisExposure))}`,
    } as unknown as HTMLCanvasElement
  }

  const video = {
    readyState: 2,
    get currentTime() { return now },
    videoWidth: 640,
    videoHeight: 480,
    srcObject: null,
  } as unknown as HTMLVideoElement

  const run = createLivenessRun({
    video,
    canvas,
    firstDirection: 'left',
    onState: patch => { states.push(patch) },
    onComplete: (blob, metadata) => { completed.push({ blob, metadata }) },
    deps: {
      now: () => now,
      setTimeout,
      clearTimeout,
      createCanvas,
      screen: () => ({ width: 640, height: 480 }),
      loadPose: options.loadPose ?? (async () => ({ detectFacePose: async () => poseAt(now) })),
      random: () => 0,
    },
  })

  const advanceTo = async (target: number) => {
    while (true) {
      await flush()
      const due = [...timers.values()]
        .filter(timer => timer.at <= target)
        .sort((a, b) => a.at - b.at || a.id - b.id)[0]
      if (!due) break
      timers.delete(due.id)
      now = due.at
      due.fn()
      await flush()
    }
    now = target
    await flush()
  }

  return { states, completed, advanceTo, stop: () => run.stop() }
}

describe('active liveness peak sampling', () => {
  it('submits the first qualifying peak together with later peaks and the original final exposure', async () => {
    const harness = createHarness(now => {
      if (now < 1000) return { yaw: 0 }
      if (now < 2400) return { yaw: 16 }
      if (now < 3500) return { yaw: 0 }
      if (now === 3500) return { yaw: -16 }
      if (now < 5000) return { yaw: -60 }
      return { yaw: 0 }
    })
    await harness.advanceTo(8000)
    expect(harness.completed).toHaveLength(0)
    await harness.advanceTo(8200)
    expect(harness.completed).toHaveLength(1)
    const { blob, metadata } = harness.completed[0]
    const peaks = metadata.frames.filter(frame => frame.phase === 'turn_peak')
    expect(peaks.map(frame => frame.timestamp)).toEqual([3500, 4000, 4500, 4900])
    expect(peaks.map(frame => atob(frame.frame_base64))).toEqual(['3500', '4000', '4500', '4900'])
    expect(metadata.frames.map(frame => frame.phase)).toEqual([
      'turn1_start', 'turn1_peak', 'turn1_return', 'turn_start',
      'turn_peak', 'turn_peak', 'turn_peak', 'turn_peak', 'turn_return',
    ])
    expect(metadata.challenge_direction).toBe('right')
    expect(metadata.end_timestamp - metadata.start_timestamp).toBeGreaterThanOrEqual(8100)
    expect(metadata.screen_width).toBe(640)
    expect(metadata.screen_height).toBe(480)
    expect(await blob.text()).toBe(atob(metadata.frames[metadata.frames.length - 1].frame_base64))
    expect(harness.states[harness.states.length - 1]).toEqual({ phase: 'completed' })
  })

  it('discards a candidate from an interrupted turn before collecting a fresh continuous hold', async () => {
    const harness = createHarness(now => {
      if (now === 3600) return { issue: 'noFace' }
      if (now < 1000) return { yaw: 0 }
      if (now < 2400) return { yaw: 16 }
      if (now < 3500) return { yaw: 0 }
      if (now < 5200) return { yaw: -16 }
      return { yaw: 0 }
    })
    await harness.advanceTo(8300)
    expect(harness.completed).toHaveLength(1)
    const metadata = harness.completed[0].metadata
    expect(metadata.frames.filter(frame => frame.phase === 'turn_peak').map(frame => frame.timestamp))
      .toEqual([3700, 4200, 4700, 5100])
  })

  it('fails the challenge after the model or challenge timeout', async () => {
    let now = 0
    const timers = new Map<number, { id: number; at: number; fn: () => void }>()
    let nextId = 1
    const states: Partial<LivenessState>[] = []
    const flush = async () => { for (let i = 0; i < 50; i += 1) await Promise.resolve() }
    const canvas = {
      width: 640, height: 480, getContext: () => ({ drawImage: () => {} }),
      toBlob: (callback: (blob: Blob | null) => void) => callback(new Blob(['x'])),
    } as unknown as HTMLCanvasElement
    const video = { readyState: 2, currentTime: 0, videoWidth: 640, videoHeight: 480, srcObject: null } as unknown as HTMLVideoElement
    createLivenessRun({
      video, canvas, firstDirection: 'left',
      onState: patch => { states.push(patch) },
      onComplete: () => {},
      deps: {
        now: () => now,
        setTimeout: (fn, ms) => { const id = nextId++; timers.set(id, { id, at: now + ms, fn }); return id },
        clearTimeout: handle => { timers.delete(handle as number) },
        createCanvas: () => ({ width: 0, height: 0, getContext: () => ({ drawImage: () => {} }), toDataURL: () => 'data:image/jpeg;base64,,eA==' }) as unknown as HTMLCanvasElement,
        screen: () => ({ width: 640, height: 480 }),
        loadPose: () => new Promise(() => {}),
        random: () => 0,
      },
    })
    await flush()
    const deadline = [...timers.values()][0]
    expect(deadline.at).toBe(20000)
    now = deadline.at
    timers.delete(deadline.id)
    deadline.fn()
    expect(states[states.length - 1]).toEqual({ error: 'liveness.poseUnavailable', phase: 'failed' })
  })

  it('stops sampling after stop()', async () => {
    const harness = createHarness(() => ({ yaw: 0 }))
    await harness.advanceTo(500)
    harness.stop()
    await harness.advanceTo(30000)
    expect(harness.completed).toHaveLength(0)
    expect(harness.states.some(state => state.phase === 'failed')).toBe(false)
  })
})

describe('pickDirection', () => {
  it('picks left below 0.5 and right otherwise', () => {
    expect(pickDirection(() => 0)).toBe('left')
    expect(pickDirection(() => 0.49)).toBe('left')
    expect(pickDirection(() => 0.5)).toBe('right')
  })
})
