import { afterEach, describe, expect, it, vi } from 'vitest';
import { bindTestPassport, bindTestDocument, queryTestProfile, unlinkTestBinding, createTestSession, queryTestResult, queryTestCallback, testFrameUrl, isTestSessionEvent, type IdentityTestSession } from './identityTest';
const profile = { profile_id: '11111111-1111-4111-8111-111111111111', user_id: '007', status: 'passport_saved', created_at: '2026-11-17', authenticated_at: null, retention: 'permanent', face_photo_count: 0, photos: [] };
const session: IdentityTestSession = { profile_id: profile.profile_id, user_id: profile.user_id, embed_session_id: '22222222-2222-4222-8222-222222222222', mode: 'authenticate', parent_origin: 'http://localhost', expires_at: '2030-01-01T00:00:00.000Z', embed_url: `http://localhost/identity/face#token=${'a'.repeat(64)}` };
const options = () => ({ apiKey: ' synthetic-key ', locale: 'zh-CN', signal: new AbortController().signal, errorMessage: 'Failed' });
afterEach(() => vi.unstubAllGlobals());

describe('identity test console transport', () => {
  it('uploads passport with an opaque user ID and leaves multipart boundaries to the browser', async () => {
    const fetch = vi.fn().mockResolvedValue(Response.json(profile, { status: 201 })); vi.stubGlobal('fetch', fetch);
    const result = await bindTestPassport('007', new File(['synthetic'], 'passport.png', { type: 'image/png' }), options());
    expect(result.status).toBe(201);
    const [url, init] = fetch.mock.calls[0];
    expect(url).toBe('/api/v2/identities/passport');
    expect(init.method).toBe('POST'); expect(init.credentials).toBe('omit');
    expect(init.headers).toEqual({ 'X-API-Key': 'synthetic-key', 'Accept-Language': 'zh-CN' });
    expect(init.body.get('user_id')).toBe('007'); expect(init.body.get('passport')).toBeInstanceOf(File);
  });
  it('uses distinct first and subsequent modes and the exact parent origin', async () => {
    const fetch = vi.fn().mockImplementation((_url, init) => Response.json({ ...session, mode: JSON.parse(init.body).mode }, { status: 201 })); vi.stubGlobal('fetch', fetch);
    for (const mode of ['authenticate', 'verify'] as const) {
      await createTestSession('007', mode, 'http://localhost', options());
      expect(JSON.parse(fetch.mock.lastCall![1].body)).toEqual({ user_id: '007', mode, parent_origin: 'http://localhost' });
    }
    expect(fetch.mock.calls.every(([url]) => url === '/api/v2/identities/sessions')).toBe(true);
  });
  it('queries profile by ID and obtains final results through the API key protected endpoint', async () => {
    const fetch = vi.fn().mockResolvedValueOnce(Response.json(profile)).mockResolvedValueOnce(Response.json({ ...session, result: null })); vi.stubGlobal('fetch', fetch);
    await queryTestProfile('007', options());
    expect(fetch.mock.calls[0][0]).toBe('/api/v2/identities/profile');
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({ user_id: '007' });
    const result = await queryTestResult(session.embed_session_id, options());
    expect(fetch.mock.calls[1][0]).toBe(`/api/v2/identities/sessions/${session.embed_session_id}/result`);
    expect(fetch.mock.calls[1][1]).toMatchObject({ method: 'GET', headers: { 'X-API-Key': 'synthetic-key' } });
    expect(result.data.result).toBeNull();
  });
  it.each([0, 1, 4])('preserves the stored face photo count %s in profile queries', async count => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(Response.json({ ...profile, face_photo_count: count, photos: ['reference','turn_start','turn_peak','turn_return'].slice(0,count).map(type => ({type,mime_type:'image/png',timestamp:null,base64:'aW1hZ2U='})) })));
    expect((await queryTestProfile('007', options())).data.face_photo_count).toBe(count);
  });
  it('preserves profile photos and sends only the user ID to the existing profile endpoint', async () => {
    const photos = [{type:'reference',mime_type:'image/png',timestamp:null,base64:'aW1hZ2U='}];
    const fetch = vi.fn().mockResolvedValue(Response.json({...profile,face_photo_count:1,photos})); vi.stubGlobal('fetch',fetch);
    expect((await queryTestProfile('007',options())).data.photos).toEqual(photos);
    const [url,init]=fetch.mock.calls[0]; expect(url).toBe('/api/v2/identities/profile');
    expect(JSON.parse(init.body)).toEqual({user_id:'007'});expect(init.cache).toBe('no-store');
  });
  it.each([
    {...profile,user_id:'someone-else'},
    {...profile,face_photo_count:1},
    {...profile,face_photo_count:1,photos:[{type:'reference',mime_type:'image/svg+xml',timestamp:null,base64:'aW1hZ2U='}]},
  ])('rejects mismatched targets and malformed photo responses', async response => {
    vi.stubGlobal('fetch',vi.fn().mockResolvedValue(Response.json(response)));
    await expect(queryTestProfile('007',options())).rejects.toMatchObject({code:'INVALID_RESPONSE'});
  });
  it('accepts successful first enrollment without a reference face comparison', async () => {
    const enrolled = { ...session, result: { matched: true, expires_at: session.expires_at, liveness: { passed: true, score: 0.99 }, face_match: null } };
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(Response.json(enrolled)));
    const response = await queryTestResult(session.embed_session_id, options());
    expect(response.data.result).toEqual(enrolled.result);
  });
  it('preserves API error codes/status and rejects malformed successful responses', async () => {
    const fetch = vi.fn().mockResolvedValueOnce(Response.json({ message: 'Missing profile', code: 'IDENTITY_NOT_FOUND' }, { status: 404 })).mockResolvedValueOnce(Response.json({ status: 'ok' })); vi.stubGlobal('fetch', fetch);
    await expect(queryTestProfile('007', options())).rejects.toMatchObject({ status: 404, code: 'IDENTITY_NOT_FOUND', message: 'Missing profile' });
    await expect(queryTestProfile('007', options())).rejects.toMatchObject({ code: 'INVALID_RESPONSE' });
  });
});

describe('identity test iframe boundary', () => {
  it.each(['pt', 'zh-CN', 'en'] as const)('passes only the short-lived token and language %s to the iframe', language => {
    const url = new URL(testFrameUrl(session, language, 'http://localhost'));
    expect(url.searchParams.get('lang')).toBe(language); expect(url.hash).toBe(`#token=${'a'.repeat(64)}`);
    expect(url.toString()).not.toContain('synthetic-key');
  });
  it.each([
    { embed_url: `https://other.example/identity/face#token=${'a'.repeat(64)}` },
    { parent_origin: 'https://other.example' },
    { embed_url: 'http://localhost/identity/face#token=invalid' },
    { embed_url: `http://localhost/developer#token=${'a'.repeat(64)}` },
  ])('rejects untrusted or invalid iframe configuration %s', change => expect(() => testFrameUrl({ ...session, ...change }, 'pt', 'http://localhost')).toThrow('INVALID_EMBED_URL'));
  it('accepts only events from the current iframe, origin and session', () => {
    const source = {} as Window;
    const event = { source, origin: 'http://localhost', data: { source: 'idswyft-identity', version: 1, embed_session_id: session.embed_session_id, type: 'result' } } as unknown as MessageEvent;
    expect(isTestSessionEvent(event, source, session, 'http://localhost')).toBe(true);
    expect(isTestSessionEvent(event, {} as Window, session, 'http://localhost')).toBe(false);
    expect(isTestSessionEvent(event, null, session, 'http://localhost')).toBe(false);
    expect(isTestSessionEvent(event, source, session, 'https://other.example')).toBe(false);
    expect(isTestSessionEvent({ ...event, data: { ...event.data, embed_session_id: 'other' } } as MessageEvent, source, session, 'http://localhost')).toBe(false);
    expect(isTestSessionEvent({ ...event, data: { ...event.data, version: 2 } } as MessageEvent, source, session, 'http://localhost')).toBe(false);
  });
});


describe('Brazilian ID upload contract', () => {
  it('uploads images and exposes the duplicate response', async () => {
    const message = '此身份证信息已被录入过，如有疑问请联系客服';
    const fetch = vi.fn().mockResolvedValue(Response.json({ code: 'IDENTITY_DOCUMENT_ALREADY_RECORDED', message }, { status: 409 }));
    vi.stubGlobal('fetch', fetch);
    const front = new File(['front'], 'front.png', { type: 'image/png' });
    const back = new File(['back'], 'back.png', { type: 'image/png' });
    await expect(bindTestDocument('007', 'cn_resident_id', front, back, options()))
      .rejects.toMatchObject({ status: 409, code: 'IDENTITY_DOCUMENT_ALREADY_RECORDED', message });
    expect((fetch.mock.calls[0][1].body as FormData).has('document_number')).toBe(false);
  });
  it.each(['br_cin','br_rg','cn_resident_id','br_cnh'] as const)('sends both %s sides and accepts document_saved status', async type => {
    const fetch = vi.fn().mockResolvedValue(Response.json({...profile,document_type:type,status:'document_saved'},{status:201}));vi.stubGlobal('fetch',fetch);
    const front = new File(['front'],'front.png',{type:'image/png'}), back=new File(['back'],'back.png',{type:'image/png'});
    const response = await bindTestDocument('007',type,front,back,options());
    expect(fetch.mock.calls[0][0]).toContain('/documents');const body=fetch.mock.calls[0][1].body as FormData;
    expect(body.get('document_type')).toBe(type);expect(body.get('front')).toBeInstanceOf(File);expect(body.get('back')).toBeInstanceOf(File);
    expect(response.data.document_type).toBe(type);expect(response.data.status).toBe('document_saved');
  });
  it('keeps passport uploads on the existing API', async () => {
    const fetch=vi.fn().mockResolvedValue(Response.json(profile));vi.stubGlobal('fetch',fetch);
    await bindTestDocument('007','passport',new File(['photo'],'passport.png'),null,options());expect(fetch.mock.calls[0][0]).toContain('/passport');
  });
});

describe('independent unlink transport', () => {
  it.each([['document', 'documents/unlink'], ['face', 'face/unlink']] as const)('sends %s unlink and accepts a 204 response', async (kind, path) => {
    const fetch = vi.fn().mockResolvedValue(new Response(null, { status: 204 })); vi.stubGlobal('fetch', fetch);
    const result = await unlinkTestBinding('007', kind, options());
    expect(result).toEqual({ status: 204, data: null });
    expect(fetch.mock.calls[0][0]).toBe(`/api/v2/identities/${path}`);
    expect(fetch.mock.calls[0][1]).toMatchObject({ method: 'POST', body: JSON.stringify({ user_id: '007' }), headers: { 'X-API-Key': 'synthetic-key' } });
  });
});

it('does not report erasure on an unexpected empty success response', async () => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(null, { status: 200 })));
  await expect(unlinkTestBinding('007', 'face', options())).rejects.toMatchObject({ code: 'INVALID_RESPONSE' });
});


it('creates a session without a callback destination and uses callback_enabled',async()=>{
 const fetch=vi.fn().mockResolvedValue(Response.json({...session,callback_enabled:true},{status:201}));vi.stubGlobal('fetch',fetch);
 const response=await createTestSession('007','authenticate','http://localhost',options());
 expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({user_id:'007',mode:'authenticate',parent_origin:'http://localhost'});
 expect(response.data.callback_enabled).toBe(true);expect(response.data).not.toHaveProperty('callback_secret');
 expect(testFrameUrl(response.data,'pt','http://localhost')).not.toContain('callback');
});
it('queries callback delivery status using the API key, without sending the signing secret',async()=>{
 const fetch=vi.fn().mockResolvedValue(Response.json({event_id:profile.profile_id,embed_session_id:session.embed_session_id,status:'delivered',attempts:2,next_attempt_at:null,last_http_status:204,created_at:'2026-11-18',completed_at:'2026-11-18'}));vi.stubGlobal('fetch',fetch);
 expect((await queryTestCallback(session.embed_session_id,options())).data.status).toBe('delivered');
 expect(fetch.mock.calls[0][0]).toBe(`/api/v2/identities/sessions/${session.embed_session_id}/callback`);
 expect(fetch.mock.calls[0][1].headers['X-API-Key']).toBe('synthetic-key');
});
