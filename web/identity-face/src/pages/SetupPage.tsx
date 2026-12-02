import React, { useState, useEffect } from 'react'
import { useNavigate } from 'react-router-dom'
import toast, { Toaster } from 'react-hot-toast'
import { ClipboardDocumentIcon } from '@heroicons/react/24/outline'
import { API_BASE_URL } from '../config/api'
import { C, injectFonts } from '../theme'
import { useTranslation } from 'react-i18next'
import { LanguageSwitcher } from '../components/common/LanguageSwitcher'
import { getLocale } from '../i18n'

type SetupState = 'loading' | 'form' | 'success' | 'error'

interface SetupResult {
  token: string
  developer: { id: string; email: string; name: string; company: string | null }
  api_key?: { key: string; id: string; name: string; is_sandbox: boolean; created_at: string }
}

const inputStyle: React.CSSProperties = {
  background: 'var(--panel)',
  border: '1px solid var(--rule-strong)',
  color: 'var(--ink)',
  padding: '10px 14px',
  width: '100%',
  fontSize: 14,
  fontFamily: C.sans,
  outline: 'none',
  boxSizing: 'border-box',
}

const labelStyle: React.CSSProperties = {
  display: 'block',
  fontFamily: C.mono,
  fontSize: 11,
  color: 'var(--mid)',
  marginBottom: 6,
  fontWeight: 500,
  letterSpacing: '0.04em',
  textTransform: 'uppercase' as const,
}

export function SetupPage() {
  const navigate = useNavigate()
  const { t } = useTranslation()
  const [state, setState] = useState<SetupState>('loading')
  const [name, setName] = useState('')
  const [email, setEmail] = useState('')
  const [company, setCompany] = useState('')
  const [loading, setLoading] = useState(false)
  const [result, setResult] = useState<SetupResult | null>(null)
  const [copied, setCopied] = useState(false)

  useEffect(() => { injectFonts() }, [])

  // Check if setup is needed
  useEffect(() => {
    fetch(`${API_BASE_URL}/api/setup/status`)
      .then(r => {
        if (!r.ok) throw new Error(`HTTP ${r.status}`)
        return r.json()
      })
      .then(data => {
        if (data.needs_setup) {
          setState('form')
        } else {
          navigate('/', { replace: true })
        }
      })
      .catch(() => {
        setState('error')
      })
  }, [navigate])

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!name.trim() || !email.trim()) return

    setLoading(true)
    try {
      const res = await fetch(`${API_BASE_URL}/api/setup/initialize`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'Accept-Language': getLocale() },
        credentials: 'include',
        body: JSON.stringify({ name: name.trim(), email: email.trim(), company: company.trim() || undefined, locale: getLocale() }),
      })

      if (!res.ok) {
        const data = await res.json().catch(() => ({}))
        throw new Error(data.message || `Setup failed (${res.status})`)
      }

      const data = await res.json()

      // Auth cookie set by server (httpOnly)
      setResult(data)
      setState('success')
      toast.success(t('setup.accountCreated'))
    } catch (err: unknown) {
      toast.error(err instanceof Error ? err.message : t('setup.failed'))
    } finally {
      setLoading(false)
    }
  }

  const copyKey = async (key: string) => {
    try {
      await navigator.clipboard.writeText(key)
      setCopied(true)
      toast.success(t('setup.apiKeyCopied'))
      setTimeout(() => setCopied(false), 2000)
    } catch {
      toast.error(t('setup.copyFailed'))
    }
  }

  // Loading state
  if (state === 'loading') {
    return (
      <div style={{ background: 'var(--paper)', flex: 1, display: 'flex', alignItems: 'center', justifyContent: 'center', fontFamily: C.sans }}>
        <Toaster position="top-right" />
        <div style={{ color: 'var(--mid)', fontFamily: C.mono, fontSize: 13, letterSpacing: '0.04em' }}>{t('setup.checkingStatus')}</div>
      </div>
    )
  }

  // Error state — API unreachable
  if (state === 'error') {
    return (
      <div style={{ background: 'var(--paper)', flex: 1, display: 'flex', alignItems: 'center', justifyContent: 'center', fontFamily: C.sans }}>
        <Toaster position="top-right" />
        <div style={{ textAlign: 'center', maxWidth: 400, padding: '0 24px' }}>
          <div style={{ fontSize: 14, color: C.red, marginBottom: 12 }}>{t('setup.couldNotReachApi')}</div>
          <div style={{ fontSize: 13, color: 'var(--mid)', marginBottom: 20, lineHeight: 1.6 }}>
            {t('setup.apiUnreachableHint')}
          </div>
          <button
            onClick={() => window.location.reload()}
            className="btn"
            style={{ fontFamily: C.sans }}
          >
            {t('setup.retry')}
          </button>
        </div>
      </div>
    )
  }

  // Success state — show API key + next steps
  if (state === 'success' && result) {
    return (
      <div style={{ background: 'var(--paper)', flex: 1, fontFamily: C.sans, color: 'var(--ink)' }}>
        <Toaster position="top-right" />
        <div style={{ maxWidth: 520, margin: '0 auto', padding: '80px 24px' }}>

          <div style={{ textAlign: 'center', marginBottom: 40 }}>
            <div style={{ width: 56, height: 56, background: C.greenDim, border: `1px solid ${C.green}`, display: 'inline-flex', alignItems: 'center', justifyContent: 'center', marginBottom: 16, fontSize: 24 }}>
              &#10003;
            </div>
            <h1 style={{ fontFamily: C.mono, fontSize: 22, fontWeight: 500, marginBottom: 8 }}>{t('setup.allSet')}</h1>
            <p style={{ color: 'var(--mid)', fontSize: 14, margin: 0 }}>
              {t('setup.welcome', { name: result.developer.name })}
            </p>
          </div>

          {/* API Key -- shown once */}
          {result.api_key && (
            <div style={{ background: 'var(--panel)', border: '1px solid var(--accent)', padding: 20, marginBottom: 24 }}>
              <div style={{ fontSize: 11, color: 'var(--accent-ink)', fontFamily: C.mono, fontWeight: 500, marginBottom: 4, letterSpacing: '0.04em', textTransform: 'uppercase' }}>
                {t('setup.apiKeyNotice')}
              </div>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginTop: 8 }}>
                <code style={{ fontFamily: C.mono, fontSize: 13, color: 'var(--ink)', wordBreak: 'break-all', flex: 1, background: 'var(--panel)', border: '1px solid var(--rule)', padding: '8px 12px' }}>
                  {result.api_key.key}
                </code>
                <button
                  onClick={() => copyKey(result.api_key!.key)}
                  className="btn-accent"
                  style={{
                    flexShrink: 0,
                    display: 'flex',
                    alignItems: 'center',
                    gap: 4,
                    fontSize: 13,
                  }}
                >
                  <ClipboardDocumentIcon style={{ width: 16, height: 16 }} />
                  {copied ? t('setup.copied') : t('setup.copy')}
                </button>
              </div>
              <div style={{ fontSize: 11, color: 'var(--mid)', marginTop: 8, fontFamily: C.mono }}>
                {t('setup.typeLabel', { type: result.api_key.is_sandbox ? t('setup.sandbox') : t('setup.production'), name: result.api_key.name })}
              </div>
            </div>
          )}

          {/* Next steps */}
          <div style={{ background: 'var(--panel)', border: '1px solid var(--rule)', padding: 20, marginBottom: 24 }}>
            <div style={{ fontSize: 13, fontWeight: 600, marginBottom: 12 }}>{t('setup.nextSteps')}</div>
            <div style={{ fontSize: 13, color: 'var(--mid)', lineHeight: 1.8 }}>
              <div>1. {t('setup.nextStep1')}</div>
              <div>2. {t('setup.nextStep2Before')}<a href="/demo/identity" style={{ color: 'var(--accent-ink)' }}>{t('setup.nextStep2Link')}</a>{t('setup.nextStep2After')}</div>
              <div>3. {t('setup.nextStep3Before')}<a href="/demo" style={{ color: 'var(--accent-ink)' }}>{t('setup.nextStep3Link')}</a>{t('setup.nextStep3After')}</div>
            </div>
          </div>

          <button
            onClick={() => navigate('/', { replace: true })}
            className="btn"
            style={{
              width: '100%',
              justifyContent: 'center',
              fontFamily: C.sans,
            }}
          >
            {t('setup.goToDashboard')}
          </button>
        </div>
      </div>
    )
  }

  // Form state -- welcome + create account
  return (
    <div style={{ background: 'var(--paper)', flex: 1, fontFamily: C.sans, color: 'var(--ink)', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
      <Toaster position="top-right" />
      <div style={{ maxWidth: 440, width: '100%', padding: '24px' }}>

        <div style={{ display: 'flex', justifyContent: 'flex-end', marginBottom: 16 }}>
          <LanguageSwitcher />
        </div>

        <div style={{ textAlign: 'center', marginBottom: 40 }}>
          <img src="/idswyft-logo.png" alt="Idswyft" style={{ height: 36, marginBottom: 20, display: 'block', marginLeft: 'auto', marginRight: 'auto' }} />
          <h1 style={{ fontFamily: C.mono, fontSize: 22, fontWeight: 500, marginBottom: 8 }}>{t('setup.welcomeTitle')}</h1>
          <p style={{ color: 'var(--mid)', fontSize: 14, margin: 0, lineHeight: 1.6 }}>
            {t('setup.welcomeDesc')}
          </p>
        </div>

        <form onSubmit={handleSubmit}>
          <div style={{ background: 'var(--panel)', border: '1px solid var(--rule)', padding: 24, display: 'flex', flexDirection: 'column', gap: 16 }}>
            <div>
              <label style={labelStyle}>{t('setup.nameLabel')}</label>
              <input
                style={inputStyle}
                type="text"
                value={name}
                onChange={e => setName(e.target.value)}
                placeholder={t('setup.namePlaceholder')}
                required
                autoFocus
              />
            </div>

            <div>
              <label style={labelStyle}>{t('setup.emailLabel')}</label>
              <input
                style={inputStyle}
                type="email"
                value={email}
                onChange={e => setEmail(e.target.value)}
                placeholder={t('setup.emailPlaceholder')}
                required
              />
            </div>

            <div>
              <label style={labelStyle}>{t('setup.companyLabel')} <span style={{ color: 'var(--soft)' }}>{t('setup.optional')}</span></label>
              <input
                style={inputStyle}
                type="text"
                value={company}
                onChange={e => setCompany(e.target.value)}
                placeholder={t('setup.companyPlaceholder')}
              />
            </div>

            <button
              type="submit"
              disabled={loading || !name.trim() || !email.trim()}
              className="btn"
              style={{
                width: '100%',
                justifyContent: 'center',
                fontFamily: C.sans,
                marginTop: 4,
                opacity: (!name.trim() || !email.trim()) ? 0.5 : 1,
                cursor: loading ? 'wait' : 'pointer',
              }}
            >
              {loading ? t('setup.creatingAccount') : t('setup.createAccount')}
            </button>
          </div>

          <div style={{ textAlign: 'center', marginTop: 16, fontSize: 12, color: 'var(--soft)' }}>
            {t('setup.oneTimeSetup')}
          </div>
        </form>
      </div>
    </div>
  )
}
