import { z } from 'zod';
import { IdentityCallbackStatusSchema, IdentityProfileSchema, IdentityProfileDetailsSchema, IdentitySessionCreatedSchema, IdentitySessionResultSchema, type IdentityMode, type IdentityDocumentType } from '../../../shared/src/verification/models/identityProfile';
import { IdentityHistoryDetailSchema, IdentityHistoryListSchema } from '../../../shared/src/verification/models/identityProfile';
import type { IdentityLocale } from '../i18n/identityLocale';
import { API_BASE_URL } from '../config/api';

export interface IdentityTestOptions { apiKey: string; locale: string; signal: AbortSignal; errorMessage: string }
export class IdentityTestError extends Error {
  constructor(message: string, readonly status?: number, readonly code?: string) { super(message); }
}
export type IdentityTestSession = z.infer<typeof IdentitySessionCreatedSchema>;

async function request<T>(path: string, schema: z.ZodType<T>, options: IdentityTestOptions, body?: Record<string, unknown> | FormData) {
  const multipart = body instanceof FormData;
  const response = await fetch(`${API_BASE_URL}/api/v2/identities/${path}`, {
    method: body === undefined ? 'GET' : 'POST', signal: options.signal, cache: 'no-store', credentials: 'omit',
    headers: { 'X-API-Key': options.apiKey.trim(), 'Accept-Language': options.locale,
      ...(body !== undefined && !multipart ? { 'Content-Type': 'application/json' } : {}) },
    body: body === undefined ? undefined : multipart ? body : JSON.stringify(body),
  });
  const value: unknown = await response.json().catch(() => null);
  if (!response.ok) {
    const failure = z.object({ message: z.string().optional(), code: z.string().optional() }).safeParse(value);
    throw new IdentityTestError(failure.success ? failure.data.message || options.errorMessage : options.errorMessage,
      response.status, failure.success ? failure.data.code : undefined);
  }
  const parsed = schema.safeParse(value);
  if (!parsed.success) throw new IdentityTestError(options.errorMessage, response.status, 'INVALID_RESPONSE');
  return { data: parsed.data, status: response.status };
}
export function bindTestPassport(userId: string, file: File, options: IdentityTestOptions) {
  const body = new FormData(); body.append('user_id', userId); body.append('passport', file);
  return request('passport', IdentityProfileSchema, options, body);
}
export function bindTestDocument(userId: string, type: IdentityDocumentType, front: File, back: File | null, options: IdentityTestOptions) {
  if (type === 'passport') return bindTestPassport(userId, front, options);
  const body = new FormData(); body.append('user_id', userId); body.append('document_type', type); body.append('front', front);
  if (back) body.append('back', back);
  return request('documents', IdentityProfileSchema, options, body);
}
export async function queryTestProfile(userId: string, options: IdentityTestOptions) {
  const response = await request('profile', IdentityProfileDetailsSchema, options, { user_id: userId });
  if (response.data.user_id !== userId) throw new IdentityTestError(options.errorMessage, response.status, 'INVALID_RESPONSE');
  return response;
}
export async function queryTestHistory(userId: string, options: IdentityTestOptions, before?: string) {
  const response = await request('history', IdentityHistoryListSchema, options, { user_id: userId, ...(before ? { before } : {}) });
  if (response.data.user_id !== userId) throw new IdentityTestError(options.errorMessage, response.status, 'INVALID_RESPONSE');
  return response;
}
export async function queryTestHistoryDetail(userId: string, recordId: string, options: IdentityTestOptions) {
  const response = await request('history/detail', IdentityHistoryDetailSchema, options, { user_id: userId, record_id: recordId });
  if (response.data.user_id !== userId || response.data.record.record_id !== recordId) {
    throw new IdentityTestError(options.errorMessage, response.status, 'INVALID_RESPONSE');
  }
  return response;
}
export async function unlinkTestBinding(userId: string, binding: 'document' | 'face', options: IdentityTestOptions) {
  const response = await request(binding === 'document' ? 'documents/unlink' : 'face/unlink', z.null(), options, { user_id: userId });
  if (response.status !== 204) throw new IdentityTestError(options.errorMessage, response.status, 'INVALID_RESPONSE');
  return response;
}

export const createTestSession = (userId: string, mode: IdentityMode, origin: string, options: IdentityTestOptions) =>
  request('sessions', IdentitySessionCreatedSchema, options, { user_id: userId, mode, parent_origin: origin });
export const queryTestCallback = (sessionId: string, options: IdentityTestOptions) =>
  request(`sessions/${encodeURIComponent(sessionId)}/callback`, IdentityCallbackStatusSchema, options);
export const queryTestResult = (sessionId: string, options: IdentityTestOptions) =>
  request(`sessions/${encodeURIComponent(sessionId)}/result`, IdentitySessionResultSchema, options);

export function testFrameUrl(session: IdentityTestSession, language: IdentityLocale, origin: string): string {
  const url = new URL(session.embed_url);
  // This same-origin test console never sends credentials or embeds capture pages on another host.
  if (url.origin !== origin || session.parent_origin !== origin || !['http:', 'https:'].includes(url.protocol) || url.pathname !== '/identity/face' ||
      !/^[a-f0-9]{64}$/.test(new URLSearchParams(url.hash.slice(1)).get('token') || '')) throw new Error('INVALID_EMBED_URL');
  url.searchParams.set('lang', language);
  return url.toString();
}
export function isTestSessionEvent(event: MessageEvent, frame: Window | null, session: IdentityTestSession, origin: string): boolean {
  return !!frame && event.source === frame && event.origin === origin && event.data?.source === 'idswyft-identity' &&
    event.data?.version === 1 && event.data?.embed_session_id === session.embed_session_id &&
    ['ready', 'result', 'error', 'expired'].includes(event.data?.type);
}
