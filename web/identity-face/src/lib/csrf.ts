import { API_BASE_URL } from '../config/api'

let _token = ''

/** Fetch a CSRF token from the backend (sets the CSRF cookie too). */
export async function fetchCsrfToken(): Promise<string> {
  // Never retain a stale header or continue a mutation if token refresh fails.
  _token = ''
  const res = await fetch(`${API_BASE_URL}/api/auth/csrf-token`, { credentials: 'include', cache: 'no-store' })
  const data = await res.json().catch(() => null)
  if (!res.ok || typeof data?.csrfToken !== 'string' || !data.csrfToken) {
    throw new Error(data?.message || 'Unable to initialize session protection. Please refresh the page.')
  }
  _token = data.csrfToken
  return _token
}

/** Return the cached CSRF token (call fetchCsrfToken first). */
export function getCsrfToken(): string {
  return _token
}

/** Clear cached token (call on logout). */
export function clearCsrfToken(): void {
  _token = ''
}

/** Spread into fetch headers for mutation requests. */
export function csrfHeader(): Record<string, string> {
  return _token ? { 'X-CSRF-Token': _token } : {}
}
