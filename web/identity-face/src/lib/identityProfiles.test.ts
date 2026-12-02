import { afterEach, describe, expect, it, vi } from 'vitest';
import { identityCapture, identitySessionInfo } from './identityProfiles';
import type { LivenessMetadata } from '../hooks/useActiveLiveness';
afterEach(() => vi.unstubAllGlobals());
describe('identity capture transport', () => {
  it('uses scoped headers, and never sends a user-selectable identity or API key', async () => {
    const fetch = vi.fn().mockResolvedValue(new Response('{}')); vi.stubGlobal('fetch', fetch);
    const options = { token: 'synthetic-token', locale: 'zh-CN', signal: new AbortController().signal, errorMessage: 'failed' };
    await identitySessionInfo(options);
    fetch.mockResolvedValue(new Response('{}'));
    await identityCapture(new Blob(['synthetic capture']), { frames: [] } as unknown as LivenessMetadata, options);
    expect(fetch.mock.calls[0][0]).toBe('/api/v2/identities/session-info');
    const [url, init] = fetch.mock.calls[1]; expect(url).toBe('/api/v2/identities/capture');
    expect(init.headers).toEqual({ 'X-Face-Embed-Token': 'synthetic-token', 'Accept-Language': 'zh-CN' });
    expect([...init.body.keys()]).toEqual(['selfie', 'liveness_metadata']); expect(init.body.has('user_id')).toBe(false);
  });
  it('preserves server error codes and localized messages', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({ code: 'IDENTITY_SESSION_USED', message: '会话已完成' }), { status: 409 })));
    await expect(identitySessionInfo({ token: 'synthetic', locale: 'zh-CN', signal: new AbortController().signal, errorMessage: 'failed' })).rejects.toMatchObject({ code: 'IDENTITY_SESSION_USED', message: '会话已完成' });
  });
});

it('preserves terminal callback failure in the result for iframe rendering', async () => {
 const value={embed_session_id:'22222222-2222-4222-8222-222222222222',profile_id:'11111111-1111-4111-8111-111111111111',user_id:'007',mode:'authenticate',parent_origin:'http://localhost',expires_at:'2030-01-01T00:00:00.000Z',result:{matched:false,failure_code:'IDENTITY_CALLBACK_FAILED',expires_at:'2030-01-01T00:00:00.000Z',liveness:{passed:true,score:0.99},face_match:null}};
 vi.stubGlobal('fetch',vi.fn().mockResolvedValue(Response.json(value)));
 const result=await identitySessionInfo({token:'synthetic-token',locale:'zh-CN',signal:new AbortController().signal,errorMessage:'failed'});
 expect(result.result?.matched).toBe(false);expect(result.result?.failure_code).toBe('IDENTITY_CALLBACK_FAILED');
});
