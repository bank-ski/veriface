import type { IdentitySessionResult, LivenessChallenge } from './types'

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

export interface IdentityExchangeResult {
  token: string
  session: IdentitySessionResult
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

export async function identityExchange(options: IdentityOptions): Promise<IdentityExchangeResult> {
  const response = await fetch(`${apiBaseUrl()}/api/v2/identities/session-exchange`, {
    method: 'POST',
    body: '{}',
    signal: options.signal,
    headers: {
      'X-Face-Embed-Token': options.token,
      'Accept-Language': options.locale,
      'Content-Type': 'application/json',
    },
  })
  const data = await response.json().catch(() => null)
  if (!response.ok || typeof data?.token !== 'string' || !data.token || !data.session) {
    throw new ApiError(data?.message || options.errorMessage, data?.code)
  }
  return data as IdentityExchangeResult
}

export const identitySessionInfo = (options: IdentityOptions) => request('session-info', '{}', options, true)

export function identityCapture(frames: Blob[], challenge: LivenessChallenge, options: IdentityOptions) {
  const body = new FormData()
  body.append('challenge_id', challenge.challenge_id)
  body.append('nonce', challenge.nonce)
  frames.forEach((frame, index) => body.append('frames', frame, `frame-${index}.jpg`))
  // 用户与操作只来自服务端绑定的嵌入令牌与一次性挑战。
  return request('capture', body, options)
}
