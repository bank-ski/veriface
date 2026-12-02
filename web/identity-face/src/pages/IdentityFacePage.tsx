import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { IdentityEvent, IdentitySessionResult } from '../../../shared/src/verification/models/identityProfile';
import { ActiveLivenessCapture } from '../components/liveness/ActiveLivenessCapture';
import { startLivenessFromGesture, type LivenessCameraHandle } from '../components/liveness/cameraStart';
import type { LivenessMetadata } from '../hooks/useActiveLiveness';
import { identityCapture, identitySessionInfo } from '../lib/identityProfiles';
import { FaceDemoError } from '../lib/faceDemo';
import { identityErrorKey } from '../i18n/identityLocale';
import { ArrowPathIcon, CheckIcon, ExclamationCircleIcon, FaceSmileIcon, ShieldCheckIcon, SunIcon } from '@heroicons/react/24/outline';
import './IdentityFacePage.css';

export function IdentityFacePage() {
  const { t, i18n } = useTranslation();
  const [token] = useState(() => new URLSearchParams(window.location.hash.slice(1)).get('token') || '');
  const [info, setInfo] = useState<IdentitySessionResult | null>(null);
  const [capture, setCapture] = useState(false);
  const [busy, setBusy] = useState(false);
  const [expired, setExpired] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const camera = useRef<LivenessCameraHandle>(null);
  const pending = useRef<AbortController | null>(null);
  const emit = (data: IdentityEvent, target: string) => {
    if (window.parent !== window) window.parent.postMessage(data, target);
  };
  useEffect(() => {
    window.history.replaceState(window.history.state, '', window.location.pathname + window.location.search);
    if (!token) { setError(t('identityFace.missingSession')); return; }
    const controller = new AbortController();
    identitySessionInfo({ token, locale: i18n.language, signal: controller.signal, errorMessage: t('identityFace.failed') })
      .then(value => {
        if (controller.signal.aborted) return;
        setInfo(value);
        emit({ source: 'idswyft-identity', version: 1, embed_session_id: value.embed_session_id, type: 'ready' }, value.parent_origin);
      }).catch(err => { if (!controller.signal.aborted) setError(t(identityErrorKey(err instanceof FaceDemoError ? err.code : undefined))); });
    return () => controller.abort();
  }, [token]);
  useEffect(() => {
    if (!info) return;
    const timer = setTimeout(() => {
      pending.current?.abort(); pending.current = null;
      setExpired(true); setCapture(false); setBusy(false); setError(t('identityFace.sessionExpired'));
      emit({ source: 'idswyft-identity', version: 1, embed_session_id: info.embed_session_id, type: 'expired' }, info.parent_origin);
    }, Math.max(0, Date.parse(info.expires_at) - Date.now()));
    return () => clearTimeout(timer);
  }, [info?.embed_session_id]);
  useEffect(() => () => pending.current?.abort(), []);
  const complete = async (blob: Blob, metadata: LivenessMetadata) => {
    if (!info || pending.current || expired) return;
    const controller = new AbortController(); pending.current = controller; setBusy(true); setError(null);
    try {
      const value = await identityCapture(blob, metadata, { token, locale: i18n.language, signal: controller.signal, errorMessage: t('identityFace.failed') });
      if (!controller.signal.aborted) {
        setInfo(value);
        emit({ source: 'idswyft-identity', version: 1, embed_session_id: info.embed_session_id, type: 'result', payload: value }, info.parent_origin);
      }
    } catch (err) {
      if (!controller.signal.aborted) {
        setError(t(identityErrorKey(err instanceof FaceDemoError ? err.code : undefined)));
        const code = err instanceof FaceDemoError ? err.code || 'IDENTITY_UNAVAILABLE' : 'IDENTITY_UNAVAILABLE';
        if (code === 'FACE_EMBED_EXPIRED' || code === 'IDENTITY_SESSION_USED') setExpired(true);
        emit({ source: 'idswyft-identity', version: 1, embed_session_id: info.embed_session_id, type: 'error', payload: { code } }, info.parent_origin);
      }
    } finally {
      if (pending.current === controller) { pending.current = null; setBusy(false); setCapture(false); }
    }
  };
  const authenticate = info?.mode === 'authenticate';
  const result = !expired ? info?.result : null;
  const unavailable = expired || (!info && !!error);
  const ready = info && !capture && !result && !unavailable;
  return <main className={capture ? 'identity-face identity-face--capturing' : 'identity-face'}>
    <div className="identity-face__content">
      <div className="identity-face__badge"><ShieldCheckIcon aria-hidden="true" />{t('identityFace.secure')}</div>
      <header className="identity-face__header">
        <h1>{t(unavailable ? 'identityFace.unavailable' : result
          ? (result.matched ? (authenticate ? 'identityFace.authenticated' : 'identityFace.verified') : 'identityFace.notPassed')
          : info ? (authenticate ? 'identityFace.authenticateTitle' : 'identityFace.verifyTitle') : 'identityFace.loadingTitle')}</h1>
        {info && !result && !unavailable && <p>{t(capture ? 'identityFace.captureHint' : authenticate ? 'identityFace.authenticateDescription' : 'identityFace.verifyDescription')}</p>}
      </header>

      {ready && <>
        <div className="identity-face__illustration" aria-hidden="true">
          <svg viewBox="0 0 180 180" fill="none">
            <path className="identity-face__corners" d="M34 61V43a9 9 0 019-9h18m58 0h18a9 9 0 019 9v18m0 58v18a9 9 0 01-9 9h-18m-58 0H43a9 9 0 01-9-9v-18" />
            <path d="M59 78c0-25 12-39 31-39s31 14 31 39v16c0 23-14 42-31 42S59 117 59 94V78Z" />
            <path d="M76 82v7m28-7v7M80 111c6 5 14 5 20 0M90 90v9" />
            <path className="identity-face__shoulders" d="M48 147c5-9 13-13 23-16m38 0c10 3 18 7 23 16" />
          </svg>
        </div>
        <ul className="identity-face__tips">
          {([[SunIcon, 'light'], [FaceSmileIcon, 'uncovered'], [ArrowPathIcon, 'turn']] as const).map(([Icon, key]) =>
            <li key={key}><span><Icon aria-hidden="true" /></span>{t(`identityFace.${key}`)}</li>)}
        </ul>
      </>}

      {capture && <div className="identity-face__capture"><ActiveLivenessCapture ref={camera} appearance="app" onComplete={complete} isProcessing={busy}
        onCancel={() => { if (!busy) setCapture(false); }} onFallback={() => { setCapture(false); setError(t('identityFace.cameraRequired')); }} /></div>}

      {!info && !error && <div className="identity-face__loading" role="status"><span className="identity-face__spinner" />{t('identityFace.loading')}</div>}
      {(result || unavailable) && <section className="identity-face__outcome" aria-live="polite">
        <div className={`identity-face__result-icon${result?.matched ? '' : ' identity-face__result-icon--error'}`}>
          {result?.matched ? <CheckIcon aria-hidden="true" /> : <ExclamationCircleIcon aria-hidden="true" />}
        </div>
        <p>{t(result ? (result.failure_code ? identityErrorKey(result.failure_code) : result.matched ? 'identityFace.done' : 'identityFace.failed') : 'identityFace.restart')}</p>
      </section>}
      {error && <p role="alert" className="identity-face__error">{error}</p>}

      {ready && <div className="identity-face__actions">
        <button type="button" className="identity-face__primary" disabled={busy || expired} onClick={() => {
          if (busy || expired) return;
          setError(null); startLivenessFromGesture(() => setCapture(true), camera);
        }}>{t(authenticate ? 'identityFace.authenticateStart' : 'identityFace.verifyStart')}</button>
        <p className="identity-face__notice">{t(authenticate ? 'identityFace.retention' : 'identityFace.fixedReference')}</p>
      </div>}
    </div>
  </main>;
}
