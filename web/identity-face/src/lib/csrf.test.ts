import { afterEach, describe, expect, it, vi } from 'vitest';
import { fetchCsrfToken, csrfHeader, clearCsrfToken } from './csrf';
afterEach(() => { vi.unstubAllGlobals(); clearCsrfToken(); });
describe('CSRF refresh', () => {
  it('keeps the current header only after a successful noncached refresh', async () => {
    const fetch = vi.fn().mockResolvedValue(Response.json({ csrfToken: 'fresh' })); vi.stubGlobal('fetch', fetch);
    await expect(fetchCsrfToken()).resolves.toBe('fresh');
    expect(csrfHeader()).toEqual({ 'X-CSRF-Token': 'fresh' });
    expect(fetch).toHaveBeenCalledWith('/api/auth/csrf-token', { credentials: 'include', cache: 'no-store' });
  });
  it.each(['server', 'network', 'malformed'])('clears old credentials and rejects on %s failure', async failure => {
    const fetch = vi.fn().mockResolvedValue(Response.json({ csrfToken: 'old' })); vi.stubGlobal('fetch', fetch);
    await fetchCsrfToken();
    if (failure === 'server') fetch.mockResolvedValue(Response.json({ message: 'Unavailable' }, { status: 500 }));
    else if (failure === 'network') fetch.mockRejectedValue(new Error('Offline'));
    else fetch.mockResolvedValue(Response.json({}));
    await expect(fetchCsrfToken()).rejects.toThrow(); expect(csrfHeader()).toEqual({});
  });
});
