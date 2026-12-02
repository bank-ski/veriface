import { describe, expect, it, vi } from 'vitest';
import { requestLivenessCamera, startLivenessFromGesture, type LivenessCameraHandle } from './cameraStart';

describe('liveness camera click entry', () => {
  it('requests the camera on the first click, after mounting, before returning to the browser', () => {
    const ref: { current: LivenessCameraHandle | null } = { current: null };
    const events: string[] = [];
    const stream = {} as MediaStream;
    const getUserMedia = vi.fn(() => {
      events.push('camera requested');
      return Promise.resolve(stream);
    });
    startLivenessFromGesture(() => {
      events.push('mounted');
      ref.current = { requestCamera: () => { void requestLivenessCamera({ getUserMedia }, true); } };
    }, ref);
    events.push('click returned');
    expect(events).toEqual(['mounted', 'camera requested', 'click returned']);
    expect(getUserMedia).toHaveBeenCalledExactlyOnceWith({ video: { facingMode: 'user' }, audio: false });
  });

  it('does not throw if the page was cancelled before a capture component mounted', () => {
    expect(() => startLivenessFromGesture(() => {}, { current: null })).not.toThrow();
  });
});

describe('camera request failures', () => {
  it('reports insecure contexts without trying a camera request', async () => {
    const getUserMedia = vi.fn();
    await expect(requestLivenessCamera({ getUserMedia }, false)).rejects.toMatchObject({ name: 'InsecureContextError' });
    expect(getUserMedia).not.toHaveBeenCalled();
  });

  it('reports an unavailable API as a handled rejection', async () => {
    await expect(requestLivenessCamera(undefined, true)).rejects.toMatchObject({ name: 'CameraUnsupportedError' });
  });

  it('converts synchronous browser errors into handled rejections', async () => {
    const error = Object.assign(new Error('Denied'), { name: 'NotAllowedError' });
    const getUserMedia = vi.fn(() => { throw error; });
    await expect(requestLivenessCamera({ getUserMedia }, true)).rejects.toBe(error);
  });

  it('preserves permission rejection and allows the next user gesture to retry', async () => {
    const error = Object.assign(new Error('Denied'), { name: 'NotAllowedError' });
    const stream = {} as MediaStream;
    const getUserMedia = vi.fn().mockRejectedValueOnce(error).mockResolvedValueOnce(stream);
    await expect(requestLivenessCamera({ getUserMedia }, true)).rejects.toBe(error);
    await expect(requestLivenessCamera({ getUserMedia }, true)).resolves.toBe(stream);
    expect(getUserMedia).toHaveBeenCalledTimes(2);
  });
});
