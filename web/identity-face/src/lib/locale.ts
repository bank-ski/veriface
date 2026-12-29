import en from './locales/en.json'
import zhCN from './locales/zh-CN.json'
import pt from './locales/pt.json'

/** 采集页语言：?lang= 解析，缺省为葡语。 */
export const IDENTITY_LOCALES = ['pt', 'zh-CN', 'en'] as const
export type IdentityLocale = (typeof IDENTITY_LOCALES)[number]

export function resolveIdentityLocale(search: string): IdentityLocale {
  const tag = (new URLSearchParams(search).get('lang') || '').trim().toLowerCase().replace(/_/g, '-')
  if (tag === 'zh' || tag.startsWith('zh-')) return 'zh-CN'
  if (tag === 'en' || tag.startsWith('en-')) return 'en'
  return 'pt'
}

const messages: Record<IdentityLocale, Record<string, unknown>> = {
  en: en as Record<string, unknown>,
  'zh-CN': zhCN as Record<string, unknown>,
  pt: pt as Record<string, unknown>,
}

let current: IdentityLocale = 'en'

export function initLocale(search: string): IdentityLocale {
  current = resolveIdentityLocale(search)
  document.documentElement.lang = current
  return current
}

export function getLocale(): IdentityLocale {
  return current
}

function lookup(dict: Record<string, unknown>, key: string): string | undefined {
  let value: unknown = dict
  for (const part of key.split('.')) {
    if (value && typeof value === 'object' && part in (value as Record<string, unknown>)) {
      value = (value as Record<string, unknown>)[part]
    } else {
      return undefined
    }
  }
  return typeof value === 'string' ? value : undefined
}

export function translate(locale: IdentityLocale, key: string, params?: Record<string, string>): string {
  let text = lookup(messages[locale], key) ?? lookup(messages.en, key) ?? key
  if (params) {
    for (const [name, value] of Object.entries(params)) text = text.split(`{{${name}}}`).join(value)
  }
  return text
}

export function t(key: string, params?: Record<string, string>): string {
  return translate(current, key, params)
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
  LIVENESS_ACTION_MISMATCH: 'identityErrors.livenessActionMismatch',
  LIVENESS_CHALLENGE_INVALID: 'identityFace.sessionExpired',
  LIVENESS_CHALLENGE_EXPIRED: 'identityFace.sessionExpired',
  IDENTITY_INVALID: 'identityErrors.captureInvalid',
  RATE_LIMIT_EXCEEDED: 'identityErrors.rateLimited',
}

/** 服务端错误码映射为本地文案 key。 */
export function identityErrorKey(code?: string): string {
  return code && Object.prototype.hasOwnProperty.call(errorKeys, code) ? errorKeys[code] : 'identityFace.failed'
}
