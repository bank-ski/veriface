export interface CameraErrorInfo {
  key: string
  params?: Record<string, string>
  allowFallback: boolean
}

export function mapCameraError(err: unknown): CameraErrorInfo {
  if (err instanceof Error) {
    switch (err.name) {
      case 'InsecureContextError':
        return { key: 'liveness.errSecureContext', allowFallback: false }
      case 'CameraUnsupportedError':
        return { key: 'liveness.errUnsupported', allowFallback: false }
      case 'NotAllowedError':
        return { key: 'liveness.errDenied', allowFallback: false }
      case 'NotFoundError':
        return { key: 'liveness.errNoCamera', allowFallback: true }
      case 'NotReadableError':
        return { key: 'liveness.errInUse', allowFallback: false }
      case 'OverconstrainedError':
        return { key: 'liveness.errRequirements', allowFallback: false }
      default:
        return { key: 'liveness.errGeneric', params: { name: err.name, detail: err.message }, allowFallback: false }
    }
  }
  return { key: 'liveness.errUnknown', allowFallback: false }
}

/** 请求前置摄像头；同步抛出的错误也转为 rejected Promise。 */
export function requestLivenessCamera(
  mediaDevices: Pick<MediaDevices, 'getUserMedia'> | undefined,
  secureContext: boolean,
): Promise<MediaStream> {
  try {
    if (!secureContext) {
      throw Object.assign(new Error('Camera requires a secure context'), { name: 'InsecureContextError' })
    }
    if (!mediaDevices?.getUserMedia) {
      throw Object.assign(new Error('Camera API unavailable'), { name: 'CameraUnsupportedError' })
    }
    return mediaDevices.getUserMedia({ video: { facingMode: 'user' }, audio: false })
  } catch (error) {
    return Promise.reject(error)
  }
}
