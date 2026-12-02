import React, { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { C } from '../../theme'
import {
  SUPPORTED_LOCALES,
  getLocale,
  localeLabel,
  setLocale,
  type SupportedLocale,
} from '../../i18n'

const wrapStyle: React.CSSProperties = {
  display: 'inline-flex',
  alignItems: 'center',
  gap: 6,
  position: 'relative',
}

const labelStyle: React.CSSProperties = {
  fontFamily: C.mono,
  fontSize: 11,
  color: 'var(--mid)',
}

const buttonBase: React.CSSProperties = {
  display: 'inline-flex',
  alignItems: 'center',
  justifyContent: 'space-between',
  gap: 8,
  fontFamily: C.mono,
  cursor: 'pointer',
}

const defaultButtonStyle: React.CSSProperties = {
  ...buttonBase,
  background: 'var(--panel)',
  color: 'var(--ink)',
  border: '1px solid var(--rule)',
  borderRadius: 4,
  padding: '4px 8px',
  fontSize: 12,
}

const toolbarButtonStyle: React.CSSProperties = {
  ...buttonBase,
  background: 'var(--panel-2)',
  color: 'var(--ink)',
  border: '1px solid var(--rule)',
  borderRadius: 6,
  padding: '0 10px',
  height: 30,
  minWidth: 112,
  fontSize: 12,
}

const consoleButtonStyle: React.CSSProperties = {
  ...buttonBase,
  background: 'transparent',
  color: 'var(--ink)',
  border: '1px solid var(--rule-strong)',
  borderRadius: 0,
  padding: '0 12px',
  height: 38,
  minWidth: 112,
  fontSize: 13,
}

const menuStyle: React.CSSProperties = {
  position: 'absolute',
  top: 'calc(100% + 4px)',
  left: 0,
  zIndex: 1200,
  width: '100%',
  padding: 4,
  background: 'var(--panel)',
  border: '1px solid var(--rule-strong)',
  boxShadow: '0 12px 32px rgba(0,0,0,0.18)',
}

function Chevron({ open }: { open: boolean }) {
  return (
    <svg
      width="12"
      height="12"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      aria-hidden="true"
      style={{ flexShrink: 0, transform: open ? 'rotate(180deg)' : 'none', transition: 'transform 120ms ease' }}
    >
      <path d="M6 9l6 6 6-6" />
    </svg>
  )
}

export function LanguageSwitcher({ variant = 'default' }: { variant?: 'default' | 'toolbar' | 'console' }) {
  const { t } = useTranslation()
  const current = getLocale()
  const [open, setOpen] = useState(false)
  const wrapRef = useRef<HTMLDivElement>(null)
  const buttonRef = useRef<HTMLButtonElement>(null)
  const isToolbar = variant !== 'default'

  useEffect(() => {
    if (!open) return
    const onPointerDown = (event: MouseEvent) => {
      if (!wrapRef.current?.contains(event.target as Node)) setOpen(false)
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setOpen(false)
        buttonRef.current?.focus()
      }
    }
    document.addEventListener('mousedown', onPointerDown)
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('mousedown', onPointerDown)
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [open])

  const choose = (locale: SupportedLocale) => {
    setOpen(false)
    void setLocale(locale)
    buttonRef.current?.focus()
  }

  const buttonStyle =
    variant === 'console' ? consoleButtonStyle : variant === 'toolbar' ? toolbarButtonStyle : defaultButtonStyle

  return (
    <div
      ref={wrapRef}
      style={isToolbar ? { ...wrapStyle, gap: 0 } : wrapStyle}
      onKeyDown={(event) => {
        if (event.key === 'ArrowDown' && !open) {
          event.preventDefault()
          setOpen(true)
        }
      }}
    >
      {!isToolbar && <span style={labelStyle}>{t('common.language')}</span>}
      <div style={{ position: 'relative' }}>
        <button
          ref={buttonRef}
          type="button"
          aria-label={t('common.language')}
          aria-haspopup="listbox"
          aria-expanded={open}
          onClick={() => setOpen((value) => !value)}
          style={buttonStyle}
        >
          <span>{localeLabel(current)}</span>
          <Chevron open={open} />
        </button>
        {open && (
          <div role="listbox" aria-label={t('common.language')} style={menuStyle}>
            {SUPPORTED_LOCALES.map((locale) => {
              const selected = locale === current
              return (
                <button
                  key={locale}
                  type="button"
                  role="option"
                  aria-selected={selected}
                  onClick={() => choose(locale)}
                  style={{
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    gap: 10,
                    width: '100%',
                    padding: '8px 10px',
                    border: 'none',
                    background: selected ? 'var(--accent-soft)' : 'transparent',
                    color: selected ? 'var(--accent-ink)' : 'var(--ink)',
                    fontFamily: C.mono,
                    fontSize: 12,
                    textAlign: 'left',
                    cursor: 'pointer',
                  }}
                >
                  <span>{localeLabel(locale)}</span>
                  {selected && <span aria-hidden="true">✓</span>}
                </button>
              )
            })}
          </div>
        )}
      </div>
    </div>
  )
}

export default LanguageSwitcher
