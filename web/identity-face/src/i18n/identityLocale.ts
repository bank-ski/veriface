/** Business face pages have their own locale default; portal preferences are independent. */
export const IDENTITY_LOCALES = ['pt', 'zh-CN', 'en'] as const;
export type IdentityLocale = (typeof IDENTITY_LOCALES)[number];

export function resolveIdentityLocale(search: string): IdentityLocale {
  const tag = (new URLSearchParams(search).get('lang') || '').trim().toLowerCase().replace(/_/g, '-');
  if (tag === 'zh' || tag.startsWith('zh-')) return 'zh-CN';
  if (tag === 'en' || tag.startsWith('en-')) return 'en';
  return 'pt';
}

const errorKeys: Record<string, string> = {
  FACE_EMBED_EXPIRED: 'identityFace.sessionExpired',
  IDENTITY_CALLBACK_FAILED: 'identityErrors.callbackFailed',
  IDENTITY_DOCUMENT_FACE_MISMATCH: 'identityErrors.documentFaceMismatch',
  IDENTITY_CAPTURE_FACE_INCONSISTENT: 'identityErrors.captureFaceInconsistent',
  IDENTITY_SESSION_USED: 'identityFace.sessionExpired',
  FACE_EMBED_BUSY: 'identityErrors.busy',
  IDENTITY_NOT_FOUND: 'identityErrors.notFound',
  IDENTITY_CHANGED: 'identityErrors.changed',
  IDENTITY_ALREADY_AUTHENTICATED: 'identityErrors.alreadyAuthenticated',
  IDENTITY_NOT_AUTHENTICATED: 'identityErrors.notAuthenticated',
  FACE_DEMO_NO_FACE: 'identityErrors.noFace',
  FACE_DEMO_LIVENESS_FAILED: 'identityErrors.livenessFailed',
  LIVENESS_METADATA_INVALID: 'identityErrors.captureInvalid',
  IDENTITY_INVALID: 'identityErrors.captureInvalid',
  RATE_LIMIT_EXCEEDED: 'identityErrors.rateLimited',
};

/** Translate stable API codes locally, including when the server falls back to English. */
export function identityErrorKey(code?: string): string {
  return code && Object.prototype.hasOwnProperty.call(errorKeys, code) ? errorKeys[code] : 'identityFace.failed';
}
