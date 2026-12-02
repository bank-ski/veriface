import { flushSync } from 'react-dom';

export interface LivenessCameraHandle {
  requestCamera: () => void;
}

/** Mount first, then request access in the same click handler (no effect/await). */
export function startLivenessFromGesture(
  mount: () => void,
  capture: { readonly current: LivenessCameraHandle | null },
): void {
  flushSync(mount);
  capture.current?.requestCamera();
}

export function requestLivenessCamera(
  mediaDevices: Pick<MediaDevices, 'getUserMedia'> | undefined,
  secureContext: boolean,
): Promise<MediaStream> {
  // Return rejections for synchronous failures as well as permission failures.
  // Access must still be requested before this function returns to the click handler.
  try {
    if (!secureContext) {
      throw Object.assign(new Error('Camera requires a secure context'), { name: 'InsecureContextError' });
    }
    if (!mediaDevices?.getUserMedia) {
      throw Object.assign(new Error('Camera API unavailable'), { name: 'CameraUnsupportedError' });
    }
    return mediaDevices.getUserMedia({ video: { facingMode: 'user' }, audio: false });
  } catch (error) {
    return Promise.reject(error);
  }
}
