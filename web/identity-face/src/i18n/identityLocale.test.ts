import { afterEach, describe, expect, it, vi } from 'vitest';
import { identityErrorKey, resolveIdentityLocale } from './identityLocale';

afterEach(() => { vi.unstubAllGlobals(); vi.resetModules(); });

describe('business face page locale', () => {
  it.each([
    ['', 'pt'], ['?lang=', 'pt'], ['?lang=unknown', 'pt'],
    ['?lang=pt', 'pt'], ['?lang=pt-BR', 'pt'], ['?lang=pt-PT', 'pt'],
    ['?lang=zh', 'zh-CN'], ['?lang=zh-CN', 'zh-CN'], ['?lang=zh_TW', 'zh-CN'],
    ['?lang=en', 'en'], ['?lang=en-US', 'en'],
  ])('resolves %s to %s', (query, expected) => expect(resolveIdentityLocale(query)).toBe(expected));

  it.each([['', 'pt'], ['?lang=zh-CN', 'zh-CN'], ['?lang=en', 'en']])('initializes %s before render, independently of portal preferences', async (search, expected) => {
    const stored = { getItem: vi.fn(() => 'zh-CN'), setItem: vi.fn() };
    const replaceState = vi.fn();
    vi.stubGlobal('localStorage', stored);
    vi.stubGlobal('navigator', { languages: ['en-US'], language: 'en-US' });
    vi.stubGlobal('window', { location: { pathname: '/identity/face', search, hash: '#token=synthetic' }, history: { replaceState } });
    vi.stubGlobal('document', { documentElement: { lang: '' }, cookie: 'locale=en' });
    const { initI18n, default: i18n } = await import('./index');
    await initI18n();
    expect(i18n.resolvedLanguage).toBe(expected);
    expect(document.documentElement.lang).toBe(expected);
    expect(stored.getItem).not.toHaveBeenCalled();
    expect(stored.setItem).not.toHaveBeenCalled();
    expect(replaceState).not.toHaveBeenCalled();
    expect(i18n.t('identityFace.verifyTitle')).not.toBe('identityFace.verifyTitle');
    if (expected === 'pt') {
      expect(i18n.t('identityFace.verifyTitle')).toBe('Verificação facial');
      expect(i18n.t('liveness.tryAgain')).toBe('Tentar novamente');
      expect(i18n.t(identityErrorKey('FACE_EMBED_EXPIRED'))).toContain('Esta sessão expirou');
    }
  });

  it('maps server errors to page translations and safely handles unknown codes', () => {
    expect(identityErrorKey('IDENTITY_NOT_FOUND')).toBe('identityErrors.notFound');
    expect(identityErrorKey('UNKNOWN')).toBe('identityFace.failed');
    expect(identityErrorKey('toString')).toBe('identityFace.failed');
    expect(identityErrorKey()).toBe('identityFace.failed');
  });

  it('keeps portal locale preferences outside the business face page', async () => {
    const stored = { getItem: vi.fn(() => 'zh-CN'), setItem: vi.fn() };
    vi.stubGlobal('localStorage', stored);
    vi.stubGlobal('window', { location: { pathname: '/developer', search: '', protocol: 'http:', href: 'http://localhost/developer' } });
    vi.stubGlobal('document', { documentElement: { lang: '' }, cookie: '' });
    const { initI18n, default: i18n } = await import('./index');
    await initI18n();
    expect(i18n.resolvedLanguage).toBe('zh-CN');
    expect(stored.setItem).toHaveBeenCalledWith('locale', 'zh-CN');
    expect(i18n.options.supportedLngs).not.toContain('pt');
  });
});
