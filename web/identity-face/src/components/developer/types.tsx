import React from 'react'
export type AuthStep = 'enter_email' | 'verify_otp' | 'complete_registration'
// --- Shared styles ---

export const inputStyle: React.CSSProperties = {
  background: 'var(--panel-2)',
  border: '1px solid var(--rule-strong)',
  color: 'var(--ink)',
  borderRadius: 0,
  padding: '10px 14px',
  width: '100%',
  fontSize: 14,
  fontFamily: 'var(--sans)',
  outline: 'none',
  boxSizing: 'border-box',
}

export const labelStyle: React.CSSProperties = {
  display: 'block',
  fontFamily: 'var(--mono)',
  fontSize: 11,
  letterSpacing: '0.05em',
  textTransform: 'uppercase',
  color: 'var(--mid)',
  marginBottom: 8,
  fontWeight: 500,
}

// --- Shared utility ---

export async function copyToClipboard(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text)
    } else {
      // Fallback for non-HTTPS contexts (e.g. LAN IP in development)
      const textarea = document.createElement('textarea')
      textarea.value = text
      textarea.style.position = 'fixed'
      textarea.style.opacity = '0'
      document.body.appendChild(textarea)
      textarea.select()
      const copied = document.execCommand('copy')
      document.body.removeChild(textarea)
      if (!copied) return false
    }
    return true
  } catch {
    return false
  }
}
