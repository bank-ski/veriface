import { afterEach, describe, expect, it } from 'bun:test'
import { ApiError, identityCapture, identitySessionInfo } from './api'
import type { LivenessMetadata } from './types'

const realFetch = globalThis.fetch

afterEach(() => {
  globalThis.fetch = realFetch
})

describe('identity capture transport', () => {
  it('uses scoped headers, and never sends a user-selectable identity or API key', async () => {
    const calls: Array<{ url: string; init?: RequestInit }> = []
    globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      calls.push({ url: String(input), init })
      return new Response('{}')
    }) as unknown as typeof fetch
    const options = { token: 'synthetic-token', locale: 'zh-CN', signal: new AbortController().signal, errorMessage: 'failed' }
    await identitySessionInfo(options)
    await identityCapture(new Blob(['synthetic capture']), { frames: [] } as unknown as LivenessMetadata, options)

    expect(calls[0].url).toBe('/api/v2/identities/session-info')
    expect(calls[0].init?.headers).toEqual({
      'X-Face-Embed-Token': 'synthetic-token', 'Accept-Language': 'zh-CN', 'Content-Type': 'application/json',
    })
    expect(calls[0].init?.body).toBe('{}')
    expect(calls[1].url).toBe('/api/v2/identities/capture')
    expect(calls[1].init?.headers).toEqual({ 'X-Face-Embed-Token': 'synthetic-token', 'Accept-Language': 'zh-CN' })
    const body = calls[1].init?.body as FormData
    expect([...body.keys()]).toEqual(['selfie', 'liveness_metadata'])
    expect(body.has('user_id')).toBe(false)
  })

  it('preserves server error codes and localized messages', async () => {
    globalThis.fetch = (async () => new Response(JSON.stringify({ code: 'IDENTITY_SESSION_USED', message: '会话已完成' }), { status: 409 })) as unknown as typeof fetch
    await expect(identitySessionInfo({
      token: 'synthetic', locale: 'zh-CN', signal: new AbortController().signal, errorMessage: 'failed',
    })).rejects.toMatchObject({ code: 'IDENTITY_SESSION_USED', message: '会话已完成' })
    try {
      await identitySessionInfo({ token: 'synthetic', locale: 'zh-CN', signal: new AbortController().signal, errorMessage: 'failed' })
    } catch (error) {
      expect(error).toBeInstanceOf(ApiError)
    }
  })

  it('preserves terminal callback failure in the result for iframe rendering', async () => {
    const value = {
      embed_session_id: '22222222-2222-4222-8222-222222222222',
      profile_id: '11111111-1111-4111-8111-111111111111',
      user_id: '007',
      mode: 'authenticate',
      parent_origin: 'http://localhost',
      expires_at: '2030-01-01T00:00:00.000Z',
      result: {
        matched: false,
        failure_code: 'IDENTITY_CALLBACK_FAILED',
        expires_at: '2030-01-01T00:00:00.000Z',
        liveness: { passed: true, score: 0.99 },
        face_match: null,
      },
    }
    globalThis.fetch = (async () => Response.json(value)) as unknown as typeof fetch
    const result = await identitySessionInfo({
      token: 'synthetic-token', locale: 'zh-CN', signal: new AbortController().signal, errorMessage: 'failed',
    })
    expect(result.result?.matched).toBe(false)
    expect(result.result?.failure_code).toBe('IDENTITY_CALLBACK_FAILED')
  })
})
