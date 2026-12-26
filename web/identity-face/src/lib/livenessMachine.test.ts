import { describe, expect, it } from 'bun:test'
import { createLivenessRun, type LivenessState } from './livenessMachine'
import type { FacePose } from './actionCapture'
import type { LivenessAction } from './types'

interface Harness {
  states: Partial<LivenessState>[]
  completed: Blob[][]
  advanceTo(target: number): Promise<void>
  stop(): void
}

function createHarness(
  poseAt: (now: number) => FacePose,
  actions: LivenessAction[],
  framesPerAction: number,
): Harness {
  let now = 0
  let nextTimerId = 1
  const timers = new Map<number, { id: number; at: number; fn: () => void }>()
  const states: Partial<LivenessState>[] = []
  const completed: Blob[][] = []
  let exposure = 0

  const flush = async () => {
    for (let i = 0; i < 100; i += 1) await Promise.resolve()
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

  const video = {
    readyState: 2,
    get currentTime() { return now },
    videoWidth: 640,
    videoHeight: 480,
    clientWidth: 640,
    clientHeight: 480,
    srcObject: null,
  } as unknown as HTMLVideoElement

  const run = createLivenessRun({
    video,
    canvas,
    actions,
    framesPerAction,
    onState: patch => { states.push(patch) },
    onComplete: frames => { completed.push(frames) },
    deps: {
      now: () => now,
      setTimeout,
      clearTimeout,
      loadPose: async () => ({ detectFacePose: async () => poseAt(now) }),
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

describe('multi-step action capture', () => {
  it('collects ordered straight / turn / mouth frames and completes once', async () => {
    const harness = createHarness(now => {
      if (now < 300) return { yaw: 0, mouth: 0.5 }
      if (now < 600) return { yaw: 25, mouth: 0.5 }
      return { yaw: 0, mouth: 0.7 }
    }, ['straight', 'turn_left', 'mouth_open'], 3)
    await harness.advanceTo(1000)
    expect(harness.completed).toHaveLength(1)
    const frames = harness.completed[0]
    expect(frames).toHaveLength(9)
    const times = await Promise.all(frames.map(frame => frame.text()))
    expect(times).toEqual(times.slice().sort((a, b) => Number(a) - Number(b)))
    expect(Number(times[0])).toBeLessThan(300)
    expect(Number(times[2])).toBeLessThan(300)
    expect(Number(times[3])).toBeGreaterThanOrEqual(300)
    expect(Number(times[8])).toBeGreaterThanOrEqual(600)
    expect(harness.states[harness.states.length - 1]).toEqual({ phase: 'completed' })
    expect(harness.states.some(state => state.step === 2)).toBe(true)
  })

  it('collects return-to-center straight segments between actions', async () => {
    const harness = createHarness(now => {
      if (now < 200) return { yaw: 0, mouth: 0.5 }
      if (now < 400) return { yaw: 25, mouth: 0.5 }
      if (now < 600) return { yaw: 0, mouth: 0.5 }
      if (now < 800) return { yaw: 0, mouth: 0.7 }
      return { yaw: 0, mouth: 0.5 }
    }, ['straight', 'turn_left', 'straight', 'mouth_open', 'straight'], 2)
    await harness.advanceTo(1500)
    expect(harness.completed).toHaveLength(1)
    const frames = harness.completed[0]
    expect(frames).toHaveLength(10)
    const times = (await Promise.all(frames.map(frame => frame.text()))).map(Number)
    expect(times).toEqual([0, 100, 200, 300, 400, 500, 600, 700, 800, 900])
    expect(harness.states.some(state => state.step === 4)).toBe(true)
  })

  it('resets the segment on wrong direction and waits for the requested pose', async () => {
    let wrongSeen = false
    const harness = createHarness(now => {
      if (now < 200) return { yaw: 0, mouth: 0.5 }
      if (now < 500) return { yaw: -25, mouth: 0.5 }
      return { yaw: 25, mouth: 0.5 }
    }, ['straight', 'turn_left'], 2)
    await harness.advanceTo(900)
    expect(harness.completed).toHaveLength(1)
    const frames = harness.completed[0]
    expect(frames).toHaveLength(4)
    const times = await Promise.all(frames.map(frame => frame.text()))
    expect(times.map(Number)).toEqual([0, 100, 500, 600])
    wrongSeen = harness.states.some(state => state.feedback === 'wrongDirection')
    expect(wrongSeen).toBe(true)
  })

  it('fails an action that is not completed within the action timeout', async () => {
    const harness = createHarness(() => ({ yaw: 0, mouth: 0.5 }), ['straight', 'turn_left'], 2)
    await harness.advanceTo(10500)
    expect(harness.completed).toHaveLength(0)
    expect(harness.states.some(state => state.step === 1 && state.feedback === 'turnFurther')).toBe(true)
    expect(harness.states[harness.states.length - 1]).toEqual({ error: 'liveness.actionTimeout', phase: 'failed' })
  })

  it('resets the action timeout when moving to the next action', async () => {
    const harness = createHarness(now => {
      if (now < 9500) return { yaw: 0, mouth: 0.5 }
      if (now < 10000) return { yaw: 25, mouth: 0.5 }
      return { yaw: 0, mouth: 0.5 }
    }, ['straight', 'turn_left', 'straight'], 2)
    await harness.advanceTo(11000)
    expect(harness.completed).toHaveLength(1)
    expect(harness.completed[0]).toHaveLength(6)
    const times = (await Promise.all(harness.completed[0].map(frame => frame.text()))).map(Number)
    expect(times[2]).toBeGreaterThanOrEqual(9500)
    expect(times[5]).toBe(10100)
  })

  it('fails when the challenge has no actions', async () => {
    const states: Partial<LivenessState>[] = []
    createLivenessRun({
      video: {} as HTMLVideoElement,
      canvas: { getContext: () => ({ drawImage: () => {} }) } as unknown as HTMLCanvasElement,
      actions: [],
      framesPerAction: 2,
      onState: patch => { states.push(patch) },
      onComplete: () => {},
    })
    expect(states[states.length - 1]).toEqual({ error: 'liveness.challengeUnavailable', phase: 'failed' })
  })

  it('stops sampling after stop()', async () => {
    const harness = createHarness(() => ({ yaw: 0, mouth: 0.5 }), ['straight'], 3)
    await harness.advanceTo(100)
    harness.stop()
    await harness.advanceTo(30000)
    expect(harness.completed).toHaveLength(0)
    expect(harness.states.some(state => state.phase === 'failed')).toBe(false)
  })
})
