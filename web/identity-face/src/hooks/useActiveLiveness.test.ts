import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const harness = vi.hoisted(() => ({ effects: [] as Array<() => void | (() => void)>, pose: vi.fn() }));
vi.mock('react', () => ({
  useState: (initial: unknown) => [typeof initial === 'function' ? initial() : initial, vi.fn()],
  useRef: (current: unknown) => ({ current }),
  useCallback: (callback: unknown) => callback,
  useEffect: (effect: () => void | (() => void)) => { harness.effects.push(effect); },
}));
vi.mock('./facePose', () => ({ loadFacePoseModels: async () => {}, detectFacePose: harness.pose }));
import { useActiveLiveness, type LivenessMetadata } from './useActiveLiveness';

const cleanups: Array<() => void> = [];
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'performance'] });
  vi.spyOn(Math, 'random').mockReturnValue(0);
  harness.effects.length = 0;
  harness.pose.mockReset();
  vi.stubGlobal('window', { innerWidth: 640, innerHeight: 480 });
});
afterEach(() => {
  cleanups.splice(0).forEach(cleanup => cleanup());
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  vi.useRealTimers();
});

function start(onComplete: (photo: Blob, metadata: LivenessMetadata) => void) {
  let exposure = 0;
  const canvas = {
    width: 640, height: 480,
    getContext: () => ({ drawImage: () => { exposure = performance.now(); } }),
    toBlob: (done: (photo: Blob) => void) => done(new Blob([String(exposure)], { type: 'image/jpeg' })),
  };
  vi.stubGlobal('document', { createElement: () => {
    let analysisExposure = 0;
    return {
      width: 0, height: 0,
      getContext: () => ({ drawImage: () => { analysisExposure = exposure; } }),
      toDataURL: () => `data:image/jpeg;base64,${btoa(String(analysisExposure))}`,
    };
  } });
  const video = { readyState: 2, get currentTime() { return performance.now(); }, videoWidth: 640, videoHeight: 480, srcObject: null };
  useActiveLiveness({ videoElement: video as HTMLVideoElement, canvasElement: canvas as unknown as HTMLCanvasElement, enabled: true, onComplete });
  harness.effects.forEach(effect => { const cleanup = effect(); if (cleanup) cleanups.push(cleanup); });
}

describe('active liveness peak sampling', () => {
  it('submits the first qualifying peak together with later peaks and the original final exposure', async () => {
    harness.pose.mockImplementation(async () => {
      const now = performance.now();
      return { yaw: now < 1000 ? 0 : now < 2400 ? 16 : now < 3500 ? 0 : now === 3500 ? -16 : now < 5000 ? -60 : 0 };
    });
    const complete = vi.fn();
    start(complete);
    await vi.dynamicImportSettled();
    await vi.advanceTimersByTimeAsync(8000);
    expect(complete).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(200);
    expect(complete).toHaveBeenCalledTimes(1);
    const [photo, metadata] = complete.mock.calls[0] as [Blob, LivenessMetadata];
    const peaks = metadata.frames.filter(frame => frame.phase === 'turn_peak');
    expect(peaks.map(frame => frame.timestamp)).toEqual([3500, 4000, 4500, 4900]);
    expect(peaks.map(frame => atob(frame.frame_base64))).toEqual(['3500', '4000', '4500', '4900']);
    expect(metadata.frames.map(frame => frame.phase)).toEqual([
      'turn1_start', 'turn1_peak', 'turn1_return', 'turn_start',
      'turn_peak', 'turn_peak', 'turn_peak', 'turn_peak', 'turn_return',
    ]);
    expect(metadata.challenge_direction).toBe('right');
    expect(metadata.end_timestamp - metadata.start_timestamp).toBeGreaterThanOrEqual(8100);
    expect(await photo.text()).toBe(atob(metadata.frames[metadata.frames.length - 1].frame_base64));
  });

  it('discards a candidate from an interrupted turn before collecting a fresh continuous hold', async () => {
    harness.pose.mockImplementation(async () => {
      const now = performance.now();
      if (now === 3600) return { issue: 'noFace' };
      return { yaw: now < 1000 ? 0 : now < 2400 ? 16 : now < 3500 ? 0 : now < 5200 ? -16 : 0 };
    });
    const complete = vi.fn();
    start(complete);
    await vi.dynamicImportSettled();
    await vi.advanceTimersByTimeAsync(8300);
    expect(complete).toHaveBeenCalledTimes(1);
    const metadata = complete.mock.calls[0][1] as LivenessMetadata;
    expect(metadata.frames.filter(frame => frame.phase === 'turn_peak').map(frame => frame.timestamp))
      .toEqual([3700, 4200, 4700, 5100]);
  });
});
