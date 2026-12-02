import type { IdentitySessionResult } from '../../../shared/src/verification/models/identityProfile';
import type { LivenessMetadata } from '../hooks/useActiveLiveness';
import { API_BASE_URL } from '../config/api';
import { FaceDemoError } from './faceDemo';
export interface IdentityOptions { token: string; locale: string; signal: AbortSignal; errorMessage: string }
async function request(action: string, body: BodyInit, options: IdentityOptions, json = false): Promise<IdentitySessionResult> {
  const response = await fetch(`${API_BASE_URL}/api/v2/identities/${action}`, { method: 'POST', body, signal: options.signal,
    headers: { 'X-Face-Embed-Token': options.token, 'Accept-Language': options.locale, ...(json ? { 'Content-Type': 'application/json' } : {}) } });
  const data = await response.json().catch(() => null);
  if (!response.ok || !data) throw new FaceDemoError(data?.message || options.errorMessage, data?.code);
  return data;
}
export const identitySessionInfo = (options: IdentityOptions) => request('session-info', '{}', options, true);
export function identityCapture(image: Blob, metadata: LivenessMetadata, options: IdentityOptions) {
  const body = new FormData(); body.append('selfie', image, 'live-capture.jpg'); body.append('liveness_metadata', JSON.stringify(metadata));
  // The target user and operation come exclusively from the server-bound token.
  return request('capture', body, options);
}
