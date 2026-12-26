import type { IdentitySessionResult, LivenessMetadata } from './types'

const apiBaseUrl = (): string => (import.meta.env.VITE_API_URL as string | undefined) || ''

export class ApiError extends Error {
  constructor(message: string, readonly code?: string) {
    super(message)
  }
}

export interface IdentityOptions {
  token: string
  locale: string
  signal: AbortSignal
  errorMessage: string
}

async function request(action: string, body: BodyInit, options: IdentityOptions, json = false): Promise<IdentitySessionResult> {
  const response = await fetch(`${apiBaseUrl()}/api/v2/identities/${action}`, {
    method: 'POST',
    body,
    signal: options.signal,
    headers: {
      'X-Face-Embed-Token': options.token,
      'Accept-Language': options.locale,
      ...(json ? { 'Content-Type': 'application/json' } : {}),
    },
  })
  const data = await response.json().catch(() => null)
  if (!response.ok || !data) throw new ApiError(data?.message || options.errorMessage, data?.code)
  return data as IdentitySessionResult
}

export const identitySessionInfo = (options: IdentityOptions) => request('session-info', '{}', options, true)

export function identityCapture(image: Blob, metadata: LivenessMetadata, options: IdentityOptions) {
  const body = new FormData()
  body.append('selfie', image, 'live-capture.jpg')
  body.append('liveness_metadata', JSON.stringify(metadata))
  // 用户与操作只来自服务端绑定的嵌入令牌。
  return request('capture', body, options)
}
