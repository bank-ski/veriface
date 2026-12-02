import { useCallback, useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import toast from 'react-hot-toast'
import { AuthGate } from '../components/developer/AuthGate'
import { copyToClipboard, inputStyle } from '../components/developer/types'
import { API_BASE_URL } from '../config/api'
import { fetchCsrfToken, csrfHeader, clearCsrfToken } from '../lib/csrf'

interface ApiKey { id: string; name: string; key_preview: string; status: string }

export function DeveloperPage() {
  const navigate = useNavigate()
  const { i18n } = useTranslation()
  const zh = i18n.language.startsWith('zh')
  const text = (cn: string, en: string) => zh ? cn : en
  const [authed, setAuthed] = useState<boolean | null>(null)
  const [keys, setKeys] = useState<ApiKey[]>([])
  const [name, setName] = useState('App')
  const [newKey, setNewKey] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const request = useCallback(async (path: string, init?: RequestInit) => {
    const response = await fetch(`${API_BASE_URL}${path}`, { ...init, credentials: 'include' })
    const data = await response.json()
    if (!response.ok) throw new Error(data.message || `HTTP ${response.status}`)
    return data
  }, [])
  const reload = useCallback(async () => {
    const data = await request('/api/developer/api-keys')
    setKeys(data.api_keys)
  }, [request])
  const onAuth = useCallback((_session: string, key?: string) => {
    setAuthed(true)
    if (key) setNewKey(key)
    void fetchCsrfToken().then(reload).catch(e => setError(String(e.message)))
  }, [reload])
  useEffect(() => {
    let active = true
    void (async () => {
      const setup = await request('/api/setup/status')
      if (!active) return
      if (setup.needs_setup) { navigate('/setup', { replace: true }); return }
      const response = await fetch(`${API_BASE_URL}/api/developer/profile`, { credentials: 'include' })
      if (!active) return
      if (response.status === 401 || response.status === 403) { setAuthed(false); return }
      if (!response.ok) throw new Error(`HTTP ${response.status}`)
      setAuthed(true)
      await fetchCsrfToken()
      await reload()
    })().catch(e => { if (active) { setError(String(e.message)); setAuthed(false) } })
    return () => { active = false }
  }, [request, reload, navigate])
  async function mutate(path: string, method: string, body?: object) {
    setBusy(true); setError('')
    try {
      await fetchCsrfToken()
      const data = await request(path, { method, headers: { 'Content-Type': 'application/json', ...csrfHeader() }, body: body ? JSON.stringify(body) : undefined })
      if (data.api_key) setNewKey(data.api_key)
      await reload()
    } catch (e) { setError(e instanceof Error ? e.message : String(e)) }
    finally { setBusy(false) }
  }
  async function logout() {
    setBusy(true)
    try {
      await fetchCsrfToken()
      await request('/api/auth/logout', { method: 'POST', headers: csrfHeader() })
      clearCsrfToken(); setAuthed(false); setKeys([]); setNewKey('')
    } catch (e) { setError(e instanceof Error ? e.message : String(e)) }
    finally { setBusy(false) }
  }
  return <section style={{ maxWidth: 850, margin: '0 auto', padding: '36px 20px' }}>
    <h1 style={{ fontSize: 28, fontWeight: 700, marginBottom: 12 }}>{text('身份认证控制台', 'Identity console')}</h1>
    <p style={{ marginBottom: 24 }}>{text('护照建档 · 首次人脸认证 · 后续人脸验证 · 用户档案', 'Passport binding · Face authentication · Face verification · User profiles')}</p>
    {error && <p role="alert" style={{ color: '#ef6464', marginBottom: 16 }}>{error}</p>}
    {authed === null ? <p>{text('加载中…', 'Loading…')}</p> : !authed ? <AuthGate onAuth={onAuth} /> : <>
      <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 20 }}><h2>API Keys</h2><button disabled={busy} onClick={() => void logout()}>{text('退出登录', 'Sign out')}</button></div>
      <form onSubmit={e => { e.preventDefault(); void mutate('/api/developer/api-key', 'POST', { name, is_sandbox: false }) }} style={{ display: 'flex', gap: 12, marginBottom: 20 }}>
        <input aria-label={text('密钥名称', 'Key name')} value={name} maxLength={100} required onChange={e => setName(e.target.value)} style={inputStyle} />
        <button type="submit" disabled={busy || !name.trim()} style={{ minWidth: 100 }}>{text('创建密钥', 'Create key')}</button>
      </form>
      {newKey && <div style={{ padding: 18, border: '1px solid var(--rule)', marginBottom: 20 }}>
        <p>{text('请保存完整密钥，仅显示这一次。', 'Save this key; it is shown only once.')}</p>
        <code style={{ display: 'block', overflowWrap: 'anywhere', margin: '12px 0' }}>{newKey}</code>
        <button onClick={() => { void copyToClipboard(newKey).then(ok => ok ? toast.success(text('已复制', 'Copied')) : toast.error(text('复制失败，请手动复制', 'Copy failed; please copy manually'))) }}>{text('复制完整密钥', 'Copy full key')}</button>
        <button onClick={() => setNewKey('')} style={{ marginLeft: 24 }}>{text('关闭', 'Dismiss')}</button>
      </div>}
      {keys.map(key => <div key={key.id} style={{ display: 'flex', flexWrap: 'wrap', gap: 16, alignItems: 'center', padding: '18px 0', borderBottom: '1px solid var(--rule)' }}>
        <strong>{key.name}</strong><code>{key.key_preview}</code><span>{key.status}</span>
        <button disabled={busy} style={{ marginLeft: 'auto' }} onClick={() => {
          if (window.confirm(text(`撤销密钥“${key.name}”？使用它的应用将无法继续调用。`, `Revoke "${key.name}"? Apps using it will lose access.`))) void mutate(`/api/developer/api-key/${key.id}`, 'DELETE')
        }}>{text('撤销', 'Revoke')}</button>
      </div>)}
    </>}
  </section>
}
