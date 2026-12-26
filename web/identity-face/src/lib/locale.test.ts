import { describe, expect, it } from 'bun:test'
import { identityErrorKey, resolveIdentityLocale, translate, type IdentityLocale } from './locale'

describe('business face page locale', () => {
  it('resolves ?lang to pt by default and to zh-CN / en', () => {
    const cases: Array<[string, IdentityLocale]> = [
      ['', 'pt'], ['?lang=', 'pt'], ['?lang=unknown', 'pt'],
      ['?lang=pt', 'pt'], ['?lang=pt-BR', 'pt'], ['?lang=pt-PT', 'pt'],
      ['?lang=zh', 'zh-CN'], ['?lang=zh-CN', 'zh-CN'], ['?lang=zh_TW', 'zh-CN'],
      ['?lang=en', 'en'], ['?lang=en-US', 'en'],
    ]
    for (const [search, expected] of cases) expect(resolveIdentityLocale(search)).toBe(expected)
  })

  it('maps server errors to page translations and safely handles unknown codes', () => {
    expect(identityErrorKey('IDENTITY_NOT_FOUND')).toBe('identityErrors.notFound')
    expect(identityErrorKey('IDENTITY_SESSION_USED')).toBe('identityFace.sessionExpired')
    expect(identityErrorKey('UNKNOWN')).toBe('identityFace.failed')
    expect(identityErrorKey('toString')).toBe('identityFace.failed')
    expect(identityErrorKey()).toBe('identityFace.failed')
  })

  it('localizes page copy and interpolates placeholders', () => {
    expect(translate('pt', 'identityFace.verifyTitle')).toBe('Verificação facial')
    expect(translate('zh-CN', 'identityFace.verifyTitle')).toBe('人脸验证')
    expect(translate('pt', 'liveness.errGeneric', { name: 'NotAllowedError', detail: 'x' }))
      .toBe('Não foi possível aceder à câmara (NotAllowedError): x')
    expect(translate('en', 'liveness.errGeneric', { name: 'E', detail: 'D' }))
      .toBe('Camera access failed (E): D')
    expect(translate('pt', 'missing.key')).toBe('missing.key')
  })
})
