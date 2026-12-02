import { ReactNode } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { LanguageSwitcher } from '../common/LanguageSwitcher'

export function Layout({ children }: { children: ReactNode }) {
  const { pathname } = useLocation()
  if (pathname === '/identity/face' || pathname === '/demo/identity') return <>{children}</>
  return <div className="min-h-screen" style={{ background: 'var(--paper)', color: 'var(--ink)', display: 'flex', flexDirection: 'column' }}>
    <nav style={{ display: 'flex', gap: 24, padding: 20, alignItems: 'center', borderBottom: '1px solid var(--rule)' }}>
      <Link to="/">Idswyft Identity</Link>
      <div style={{ marginLeft: 'auto' }}><LanguageSwitcher /></div>
    </nav>
    <main style={{ flex: 1, display: 'flex', flexDirection: 'column' }}>{children}</main>
  </div>
}
