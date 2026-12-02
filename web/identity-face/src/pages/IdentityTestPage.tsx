import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import { LanguageSwitcher } from '../components/common/LanguageSwitcher';
import { ArrowPathIcon, IdentificationIcon, UserCircleIcon, MagnifyingGlassIcon, BeakerIcon, ClockIcon } from '@heroicons/react/24/outline';
import { BusinessUserIdSchema, type IdentityDocumentType, type IdentityFacePhotos, type IdentityHistoryDetail, type IdentityHistoryList } from '../../../shared/src/verification/models/identityProfile';
import type { IdentityLocale } from '../i18n/identityLocale';
import { formatDateTime } from '../i18n/formatters';
import { API_BASE_URL } from '../config/api';
import { bindTestDocument, queryTestProfile, queryTestHistory, queryTestHistoryDetail, unlinkTestBinding, createTestSession, queryTestResult, queryTestCallback, testFrameUrl, isTestSessionEvent, IdentityTestError, type IdentityTestSession } from '../lib/identityTest';
import { IdentityPhotoGallery } from '../components/identity/IdentityPhotoGallery';
import './IdentityTestPage.css';

type Action = 'passport' | 'authenticate' | 'verify' | 'profile' | 'history' | 'unlinkDocument' | 'unlinkFace';
const documentLabels: Record<IdentityDocumentType, string> = {
  passport: 'passportType', br_cin: 'cinType', br_rg: 'rgType', br_cnh: 'cnhType', cn_resident_id: 'cnIdType', national_id: 'nationalIdType',
};
type Session = IdentityTestSession & { frameUrl: string; apiKey: string };
type Report = { action: Action; userId: string; status?: number; errorCode?: string; path: string; method: string; body: unknown; photos?: IdentityFacePhotos['photos']; outcome: 'error' | 'saved' | 'created' | 'queried' | 'passed' | 'rejected' | 'pending' | 'unlinked' };

export function IdentityTestPage() {
  const { t, i18n } = useTranslation();
  const [apiKey, setApiKey] = useState('');
  const [userId, setUserId] = useState('');
  const [language, setLanguage] = useState<IdentityLocale>('pt');
  const [documentType, setDocumentType] = useState<IdentityDocumentType>('passport');
  const [backFile, setBackFile] = useState<File | null>(null);
  const [backError, setBackError] = useState(false);
  const [file, setFile] = useState<File | null>(null);
  const [fileError, setFileError] = useState(false);
  const [busy, setBusy] = useState(false);
  const [report, setReport] = useState<Report | null>(null);
  const [historyList, setHistoryList] = useState<IdentityHistoryList | null>(null);
  const [historyDetail, setHistoryDetail] = useState<IdentityHistoryDetail | null>(null);
  const [session, setSession] = useState<Session | null>(null);
  const [frameStatus, setFrameStatus] = useState('opening');
  const frame = useRef<HTMLIFrameElement>(null);
  const framePanel = useRef<HTMLElement>(null);
  const historyPanel = useRef<HTMLElement>(null);
  const active = useRef<AbortController | null>(null);
  const backOptional = documentType === 'br_cnh';
  const documentReady = !!file && !backError && (documentType === 'passport' || backOptional || !!backFile);
  const valid = !!apiKey.trim() && BusinessUserIdSchema.safeParse(userId).success;
  useEffect(() => () => active.current?.abort(), []);
  const historyUser = historyList?.user_id;
  useEffect(() => {
    if (historyUser) historyPanel.current?.scrollIntoView({ behavior: 'smooth', block: 'start' });
  }, [historyUser]);
  const reset = () => { setSession(null); setReport(null); setHistoryList(null); setHistoryDetail(null); };
  const options = (signal: AbortSignal, key = apiKey) => ({ apiKey: key, locale: i18n.language, signal, errorMessage: t('identityTest.failed') });
  const failure = (err: unknown, action: Action, target: string, path: string, method: string) => {
    const known = err instanceof IdentityTestError ? err : null;
    setReport({ action, userId: target, status: known?.status, errorCode: known?.code, path, method, outcome: 'error',
      body: { code: known?.code || 'REQUEST_FAILED', message: known?.message || t('identityTest.failed') } });
  };
  const run = async (action: Action, before?: string) => {
    if (!valid || active.current || (action === 'passport' && !documentReady)) return;
    if ((action === 'unlinkDocument' || action === 'unlinkFace') && !window.confirm(t(`identityTest.${action}Confirm`, { id: userId }))) return;
    const controller = new AbortController(); active.current = controller; setBusy(true); setReport(null);
    const target = userId;
    const path = action === 'unlinkDocument' ? 'documents/unlink' : action === 'unlinkFace' ? 'face/unlink' : action === 'passport' ? (documentType === 'passport' ? 'passport' : 'documents') : action === 'profile' || action === 'history' ? action : 'sessions';
    if (action !== 'profile' && action !== 'history') setSession(null);
    if (!before) setHistoryList(null);
    setHistoryDetail(null);
    try {
      if (action === 'unlinkDocument' || action === 'unlinkFace') {
        const response = await unlinkTestBinding(target, action === 'unlinkDocument' ? 'document' : 'face', options(controller.signal));
        if (!controller.signal.aborted) setReport({ action, userId: target, path, method: 'POST', status: response.status, body: null, outcome: 'unlinked' });
      } else if (action === 'profile') {
        const response = await queryTestProfile(target, options(controller.signal));
        if (!controller.signal.aborted) setReport({ action, userId: target, path, method: 'POST', status: response.status,
          photos: response.data.photos, outcome: 'queried',
          body: { ...response.data, photos: response.data.photos.map(({ base64: _image, ...photo }) => ({ ...photo, base64: t('identityTest.photoDataOmitted') })) } });
      } else if (action === 'history') {
        const { data } = await queryTestHistory(target, options(controller.signal), before);
        if (!controller.signal.aborted) setHistoryList(previous => before && previous
          ? { ...data, records: [...previous.records, ...data.records] } : data);
      } else if (action === 'passport') {
        const response = await bindTestDocument(target, documentType, file!, backFile, options(controller.signal));
        if (!controller.signal.aborted) setReport({ action, userId: target, path, method: 'POST', status: response.status, body: response.data, outcome: 'saved' });
      } else {
        const response = await createTestSession(target, action, window.location.origin, options(controller.signal));
        if (controller.signal.aborted) return;
        if (response.data.user_id !== target || response.data.mode !== action) throw new IdentityTestError(t('identityTest.failed'), response.status, 'INVALID_RESPONSE');
        let frameUrl: string;
        try { frameUrl = testFrameUrl(response.data, language, window.location.origin); }
        catch { throw new IdentityTestError(t('identityTest.originError'), response.status, 'INVALID_EMBED_URL'); }
        const { embed_url: _secret, ...visible } = response.data;
        setReport({ action, userId: target, path, method: 'POST', status: response.status, body: visible, outcome: 'created' });
        setFrameStatus('opening'); setSession({ ...response.data, frameUrl, apiKey });
      }
    } catch (err) { if (!controller.signal.aborted) failure(err, action, target, path, 'POST'); }
    finally { if (active.current === controller) { active.current = null; setBusy(false); } }
  };
  const readHistoryDetail = async (recordId: string) => {
    if (!historyList || !valid || active.current) return;
    const controller = new AbortController(); active.current = controller; setBusy(true); setReport(null); setHistoryDetail(null);
    const target = historyList.user_id;
    try {
      const { data } = await queryTestHistoryDetail(target, recordId, options(controller.signal));
      if (!controller.signal.aborted) setHistoryDetail(data);
    } catch (err) { if (!controller.signal.aborted) failure(err, 'history', target, 'history/detail', 'POST'); }
    finally { if (active.current === controller) { active.current = null; setBusy(false); } }
  };
  const readResult = async (current: Session) => {
    if (active.current) return;
    const controller = new AbortController(); active.current = controller; setBusy(true);
    const path = `sessions/${current.embed_session_id}/result`;
    try {
      const response = await queryTestResult(current.embed_session_id, options(controller.signal, current.apiKey));
      if (controller.signal.aborted) return;
      const value = response.data;
      if (value.embed_session_id !== current.embed_session_id || value.profile_id !== current.profile_id || value.user_id !== current.user_id || value.mode !== current.mode) throw new IdentityTestError(t('identityTest.failed'), response.status, 'INVALID_RESPONSE');
      setReport({ action: current.mode, userId: current.user_id, path, method: 'GET', status: response.status, body: value,
        outcome: value.result ? value.result.matched ? 'passed' : 'rejected' : 'pending' });
      setFrameStatus(value.result ? 'finished' : 'ready');
    } catch (err) { if (!controller.signal.aborted) failure(err, current.mode, current.user_id, path, 'GET'); }
    finally { if (active.current === controller) { active.current = null; setBusy(false); } }
  };
  const readCallback = async (current: Session) => {
    if (active.current) return;
    const controller = new AbortController(); active.current = controller; setBusy(true);
    const path = `sessions/${current.embed_session_id}/callback`;
    try {
      const response = await queryTestCallback(current.embed_session_id, options(controller.signal, current.apiKey));
      if (!controller.signal.aborted) setReport({action:current.mode,userId:current.user_id,path,method:'GET',status:response.status,body:response.data,outcome:'queried'});
    } catch (err) { if (!controller.signal.aborted) failure(err,current.mode,current.user_id,path,'GET'); }
    finally { if(active.current===controller){active.current=null;setBusy(false);} }
  };
  // Never treat an iframe payload as the authoritative outcome: read the issuer-scoped API result.
  const deferredResult = useRef(false);
  useEffect(() => {
    if (!busy && deferredResult.current && session) { deferredResult.current = false; void readResult(session); }
  }, [busy, session]);
  useEffect(() => {
    if (!session) { deferredResult.current = false; return; }
    framePanel.current?.scrollIntoView({ behavior: 'smooth', block: 'start' });
    const handle = (event: MessageEvent) => {
      if (!isTestSessionEvent(event, frame.current?.contentWindow || null, session, new URL(session.frameUrl).origin)) return;
      if (event.data.type === 'ready') setFrameStatus('ready');
      if (event.data.type === 'result') {
        if (active.current) deferredResult.current = true;
        else void readResult(session);
      }
      if (event.data.type === 'error') setFrameStatus('captureError');
      if (event.data.type === 'expired') setFrameStatus('expired');
    };
    window.addEventListener('message', handle);
    const timer = setTimeout(() => setFrameStatus('expired'), Math.max(0, Date.parse(session.expires_at) - Date.now()));
    return () => { window.removeEventListener('message', handle); clearTimeout(timer); deferredResult.current = false; };
  }, [session, i18n.language]);

  const actions: { action: Action; icon: typeof IdentificationIcon }[] = [
    { action: 'passport', icon: IdentificationIcon }, { action: 'authenticate', icon: UserCircleIcon },
    { action: 'verify', icon: ArrowPathIcon }, { action: 'profile', icon: MagnifyingGlassIcon },
    { action: 'history', icon: ClockIcon },
    { action: 'unlinkDocument', icon: IdentificationIcon }, { action: 'unlinkFace', icon: UserCircleIcon },
  ];
  return <div className="identity-test">
    <div className="identity-test__wrap">
      <div className="identity-test__navigation"><Link to="/">← {t('identityTest.back')}</Link><LanguageSwitcher /></div>
      <header className="identity-test__heading">
        <span className="identity-test__eyebrow"><BeakerIcon aria-hidden="true" />{t('identityTest.label')}</span>
        <h1>{t('identityTest.title')}</h1><p>{t('identityTest.description')}</p>
      </header>
      <section className="identity-test__panel" aria-labelledby="identity-parameters">
        <h2 id="identity-parameters">{t('identityTest.parameters')}</h2>
        <fieldset disabled={busy} className="identity-test__fields">
          <label>{t('identityTest.apiKey')}<input type="password" autoComplete="off" value={apiKey} placeholder="ik_…" onChange={e => { reset(); setApiKey(e.target.value); }} /></label>
          <label>{t('identityTest.userId')}<input value={userId} maxLength={256} autoComplete="off" placeholder={t('identityTest.userPlaceholder')} onChange={e => { reset(); setUserId(e.target.value); }} /></label>
          <label>{t('identityTest.language')}<select value={language} onChange={e => { reset(); setLanguage(e.target.value as IdentityLocale); }}><option value="pt">Português</option><option value="zh-CN">简体中文</option><option value="en">English</option></select></label>
        </fieldset>
        <p className="identity-test__hint">{t('identityTest.keyHint')}</p>
        <p className="identity-test__hint">{t('identityTest.endpoint')} <code>{API_BASE_URL || window.location.origin}</code></p>
        {userId && !BusinessUserIdSchema.safeParse(userId).success && <p className="identity-test__error" role="alert">{t('identityTest.invalidUser')}</p>}
      </section>
      <div className="identity-test__actions">
        {actions.map(({ action, icon: Icon }, index) => <section className="identity-test__panel identity-test__card" key={action}>
          <div className="identity-test__card-title"><span className="identity-test__icon"><Icon aria-hidden="true" /></span><span className="identity-test__number">0{index + 1}</span></div>
          <h2>{t(action === 'passport' ? 'identityTest.documentBind' : `identityTest.${action}`)}</h2><p>{t(action === 'passport' && documentType !== 'passport'
            ? documentType === 'cn_resident_id' ? 'identityTest.cnIdHint' : backOptional ? 'identityTest.cnhHint' : 'identityTest.idHint'
            : `identityTest.${action}Hint`)}</p>
          {action === 'passport' && <label>{t('identityTest.documentType')}<select disabled={busy} value={documentType} onChange={e => { reset(); setDocumentType(e.target.value as IdentityDocumentType); setFile(null); setBackFile(null); setFileError(false); setBackError(false); }}>
            <option value="passport">{t('identityTest.passportType')}</option><option value="br_cin">{t('identityTest.cinType')}</option><option value="br_rg">{t('identityTest.rgType')}</option>
            <option value="br_cnh">{t('identityTest.cnhType')}</option>
            <option value="cn_resident_id">{t('identityTest.cnIdType')}</option>
          </select></label>}
          {action === 'passport' && <label className="identity-test__file">{t(documentType === 'passport' ? 'identityTest.image' : 'identityTest.frontImage')}<input key={documentType} type="file" accept="image/jpeg,image/png" disabled={busy} onChange={e => {
            const selected = e.target.files?.[0] || null;
            const invalid = !!selected && (!['image/jpeg', 'image/png'].includes(selected.type) || selected.size === 0 || selected.size > 10 * 1024 * 1024);
            setFileError(invalid); setFile(invalid ? null : selected);
            if (invalid) e.target.value = '';
          }} />{fileError && <span role="alert" className="identity-test__error">{t('identityTest.invalidFile')}</span>}</label>}
          {action === 'passport' && documentType !== 'passport' && <label className="identity-test__file">{t(backOptional ? 'identityTest.cnhOptionalBack' : 'identityTest.backImage')}<input key={`back-${documentType}`} type="file" accept="image/jpeg,image/png" disabled={busy} onChange={e => {
            const selected = e.target.files?.[0] || null;
            const invalid = !!selected && (!['image/jpeg', 'image/png'].includes(selected.type) || selected.size === 0 || selected.size > 10 * 1024 * 1024);
            setBackError(invalid); setBackFile(invalid ? null : selected); if (invalid) e.target.value = '';
          }} />{backError && <span role="alert" className="identity-test__error">{t('identityTest.invalidFile')}</span>}</label>}
          <button type="button" disabled={busy || !valid || (action === 'passport' && !documentReady)} onClick={() => void run(action)}>{t(action === 'passport' && documentType !== 'passport' ? 'identityTest.documentButton' : `identityTest.${action}Button`)}</button>
          {action === 'authenticate' && report?.errorCode === 'IDENTITY_ALREADY_AUTHENTICATED' &&
            <p role="alert" className="identity-test__error">{t('identityErrors.alreadyAuthenticated')}</p>}
          {action === 'passport' && report?.action === 'passport' && report.outcome === 'error' &&
            (report.errorCode === 'IDENTITY_DOCUMENT_ALREADY_RECORDED' || report.status === 422) &&
            <p role="alert" className="identity-test__error">{t(report.errorCode === 'IDENTITY_DOCUMENT_ALREADY_RECORDED'
              ? 'identityTest.documentAlreadyRecorded'
              : report.errorCode === 'IDENTITY_DOCUMENT_NUMBER_REQUIRED' ? 'identityTest.documentNumberUnreadable' : 'identityTest.documentFailed')}</p>}
        </section>)}
      </div>
      {!valid && <p className="identity-test__hint">{t('identityTest.fillRequired')}</p>}
      <p className="identity-test__storage-note">{t('identityTest.storageHint')}</p>
      {session && <section ref={framePanel} className="identity-test__panel identity-test__session" aria-labelledby="identity-session">
        <div className="identity-test__row"><div><h2 id="identity-session">{t(`identityTest.${session.mode}`)}</h2><p>{t('identityTest.target', { id: session.user_id })}</p></div>
          <button className="identity-test__secondary" type="button" disabled={busy} onClick={() => setSession(null)}>{t('identityTest.close')}</button></div>
        <p role="status">{t(`identityTest.${frameStatus}`)}</p>
        <iframe ref={frame} key={session.embed_session_id} src={session.frameUrl} title={t('identityTest.frameTitle')} allow="camera" referrerPolicy="no-referrer" />
        <div className="identity-test__session-actions">
        <button className="identity-test__secondary" type="button" disabled={busy} onClick={() => void readResult(session)}>{t('identityTest.readResult')}</button>
        {session.callback_enabled && <button className="identity-test__secondary" type="button" disabled={busy} onClick={() => void readCallback(session)}>{t('identityTest.readCallback')}</button>}
        </div>
      </section>}
      {report?.photos && <IdentityPhotoGallery userId={report.userId} photos={report.photos} />}
      {historyList && <section ref={historyPanel} className="identity-test__panel identity-test__history" aria-labelledby="identity-history" aria-busy={busy}>
        <h2 id="identity-history">{t('identityTest.history')}</h2>
        <p>{t('identityTest.target', { id: historyList.user_id })}</p>
        {historyList.records.length === 0 ? <p role="status">{t('identityTest.historyEmpty')}</p> :
          <ul className="identity-test__history-list">{historyList.records.map(record => (
            <li key={record.record_id}>
              <div>
                <div className="identity-test__history-heading">
                  <strong>{t(`identityTest.historyOperations.${record.operation}`)}</strong>
                  <span className={`identity-test__status identity-test__status--${record.status === 'failed' ? 'rejected' : record.status}`}>
                    {t(`identityTest.historyStatus.${record.status}`)}</span>
                </div>
                <p><time dateTime={record.created_at}>{formatDateTime(record.created_at, i18n.language)}</time>
                  {record.document_type && <> · {t(`identityTest.${documentLabels[record.document_type]}`)}</>}
                  {record.liveness_score !== null && <> · {t('identityTest.historyLiveness', { score: Math.round(record.liveness_score * 100) })}</>}
                  {record.face_distance !== null && <> · {t('identityTest.historyDistance', { distance: record.face_distance.toFixed(3) })}</>}
                </p>
                {record.failure_code && <code>{record.failure_code}</code>}
              </div>
              <button className="identity-test__secondary" type="button" disabled={busy} onClick={() => void readHistoryDetail(record.record_id)}>
                {t('identityTest.historyView', { count: record.photo_count })}
              </button>
            </li>
          ))}</ul>}
        {historyList.next_cursor && <button className="identity-test__secondary" type="button" disabled={busy}
          onClick={() => void run('history', historyList.next_cursor!)}>{t('identityTest.historyOlder')}</button>}
      </section>}
      {historyDetail && <IdentityPhotoGallery key={historyDetail.record.record_id} userId={historyDetail.user_id}
        photos={historyDetail.photos} onClose={() => setHistoryDetail(null)} />}
      {(!historyList || report) && <section className="identity-test__panel identity-test__report" aria-labelledby="identity-output" aria-busy={busy}>
        <div className="identity-test__row"><h2 id="identity-output">{t('identityTest.output')}</h2>{report && <span className={`identity-test__status identity-test__status--${report.outcome}`}>{t(`identityTest.${report.outcome}`)}</span>}</div>
        {busy && <p role="status">{t('identityTest.processing')}</p>}
        {!report && !busy && <p>{t('identityTest.empty')}</p>}
        {report && <div aria-live="polite">
          <p>{t(`identityTest.${report.action}`)} · {t('identityTest.target', { id: report.userId })} · HTTP {report.status ?? '—'}</p>
          <code>{report.method} /api/v2/identities/{report.path}</code>
          <pre>{JSON.stringify(report.body, null, 2)}</pre>
        </div>}
      </section>}
    </div>
  </div>;
}
