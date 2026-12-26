import { describe, expect, it } from 'bun:test'
import { mapCameraError, requestLivenessCamera } from './camera'

describe('camera request failures', () => {
  it('reports insecure contexts without trying a camera request', async () => {
    let called = 0
    await expect(requestLivenessCamera({ getUserMedia: () => { called++; return Promise.resolve({} as MediaStream) } }, false))
      .rejects.toMatchObject({ name: 'InsecureContextError' })
    expect(called).toBe(0)
  })

  it('reports an unavailable API as a handled rejection', async () => {
    await expect(requestLivenessCamera(undefined, true)).rejects.toMatchObject({ name: 'CameraUnsupportedError' })
  })

  it('converts synchronous browser errors into handled rejections', async () => {
    const error = Object.assign(new Error('Denied'), { name: 'NotAllowedError' })
    await expect(requestLivenessCamera({ getUserMedia: () => { throw error } }, true)).rejects.toBe(error)
  })

  it('preserves permission rejection and allows the next user gesture to retry', async () => {
    const error = Object.assign(new Error('Denied'), { name: 'NotAllowedError' })
    const stream = {} as MediaStream
    let calls = 0
    let lastConstraints: MediaStreamConstraints | undefined
    const devices = {
      getUserMedia: (constraints?: MediaStreamConstraints) => {
        calls += 1
        lastConstraints = constraints
        return calls === 1 ? Promise.reject(error) : Promise.resolve(stream)
      },
    }
    await expect(requestLivenessCamera(devices, true)).rejects.toBe(error)
    await expect(requestLivenessCamera(devices, true)).resolves.toBe(stream)
    expect(calls).toBe(2)
    expect(lastConstraints).toEqual({ video: { facingMode: 'user' }, audio: false })
  })

  it('maps browser errors to localized message keys', () => {
    expect(mapCameraError(Object.assign(new Error('x'), { name: 'NotFoundError' }))).toEqual({
      key: 'liveness.errNoCamera',
      allowFallback: true,
    })
    expect(mapCameraError(Object.assign(new Error('x'), { name: 'NotAllowedError' }))).toEqual({
      key: 'liveness.errDenied',
      allowFallback: false,
    })
    expect(mapCameraError(Object.assign(new Error('boom'), { name: 'OtherError' }))).toEqual({
      key: 'liveness.errGeneric',
      params: { name: 'OtherError', detail: 'boom' },
      allowFallback: false,
    })
  })
})
