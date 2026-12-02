import { forwardRef, useImperativeHandle, useRef, useEffect, useState, useCallback } from 'react';
import { flushSync } from 'react-dom';
import { useTranslation } from 'react-i18next';
import { useActiveLiveness, type LivenessMetadata } from '../../hooks/useActiveLiveness';
import { opposite } from '../../hooks/turnCapture';
import { requestLivenessCamera, type LivenessCameraHandle } from './cameraStart';
import { playVoicePrompt, preloadVoicePrompts, stopVoicePrompt } from '../../lib/voicePrompts';

interface ActiveLivenessCaptureProps {
  onComplete: (blob: Blob, metadata: LivenessMetadata) => void;
  onCancel: () => void;
  onFallback: () => void;
  /** When true, shows a processing overlay after liveness completes */
  isProcessing?: boolean;
  /** Compact styling for business app embeds; capture logic is shared. */
  appearance?: 'default' | 'app';
}

// ─── Camera error mapping ──────────────────────────────────────
//
// Map a thrown getUserMedia / play() error to a user-facing message.
// Only NotFoundError (no camera hardware) is a legitimate fallback to
// the legacy static-photo capture — every other class shows a visible
// error and lets the user retry. Falling back on permission/setup
// errors silently strands iOS users on a path that can never pass
// liveness anti-spoofing (Community #37).

interface CameraErrorInfo {
  key: string;
  params?: Record<string, string>;
  allowFallback: boolean;
}

function mapCameraError(err: unknown): CameraErrorInfo {
  if (err instanceof Error) {
    switch (err.name) {
      case 'InsecureContextError':
        return { key: 'liveness.errSecureContext', allowFallback: false };
      case 'CameraUnsupportedError':
        return { key: 'liveness.errUnsupported', allowFallback: false };
      case 'NotAllowedError':
        return {
          key: 'liveness.errDenied',
          allowFallback: false,
        };
      case 'NotFoundError':
        return {
          key: 'liveness.errNoCamera',
          allowFallback: true,
        };
      case 'NotReadableError':
        return {
          key: 'liveness.errInUse',
          allowFallback: false,
        };
      case 'OverconstrainedError':
        return {
          key: 'liveness.errRequirements',
          allowFallback: false,
        };
      default:
        return {
          key: 'liveness.errGeneric',
          params: { name: err.name, detail: err.message },
          allowFallback: false,
        };
    }
  }
  return {
    key: 'liveness.errUnknown',
    allowFallback: false,
  };
}

// Stream-readiness timeout — if the `playing` event hasn't fired
// within this window after acquiring the stream, surface an error
// rather than leaving the user staring at a frozen video forever.
const STREAM_READY_TIMEOUT_MS = 8000;

// Frame styling shared across pre-camera, error, and streaming UI.
const FRAME_STYLE: React.CSSProperties = {
  position: 'relative',
  width: '100%',
  maxWidth: 520,
  margin: '0 auto',
  background: 'var(--paper)',
  border: '1px solid var(--rule)',
  overflow: 'hidden',
  fontFamily: 'var(--sans)',
  color: 'var(--ink)',
};

export const ActiveLivenessCapture = forwardRef<LivenessCameraHandle, ActiveLivenessCaptureProps>(function ActiveLivenessCapture({
  onComplete,
  onCancel,
  onFallback,
  isProcessing = false,
  appearance = 'default',
}, ref) {
  const appAppearance = appearance === 'app';
  const frameStyle = appAppearance ? { ...FRAME_STYLE, maxWidth: 340, border: 0, borderRadius: 24 } : FRAME_STYLE;
  const videoRef = useRef<HTMLVideoElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const streamRef = useRef<MediaStream | null>(null);
  const requestIdRef = useRef(0);
  const removePlayingListenerRef = useRef<(() => void) | null>(null);
  const readyTimerRef = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);

  const { t, i18n } = useTranslation();
  const [cameraRequested, setCameraRequested] = useState(false);
  const [streamReady, setStreamReady] = useState(false);
  const [cameraError, setCameraError] = useState<CameraErrorInfo | null>(null);

  // Preserve the portrait preview and use cover to frame landscape camera feeds.
  const videoDims = { w: 480, h: 640 };
  const faceOval = {
    cx: videoDims.w / 2,
    cy: videoDims.h * 0.42,
    rx: videoDims.w * 0.27,
    ry: videoDims.h * 0.265,
  };

  // Cleanup any active stream on unmount or before retry.
  const stopStream = useCallback(() => {
    requestIdRef.current += 1;
    removePlayingListenerRef.current?.();
    removePlayingListenerRef.current = null;
    if (streamRef.current) {
      streamRef.current.getTracks().forEach(t => t.stop());
      streamRef.current = null;
    }
    if (readyTimerRef.current) {
      clearTimeout(readyTimerRef.current);
      readyTimerRef.current = undefined;
    }
  }, []);

  useEffect(() => stopStream, [stopStream]);

  // Request camera access. CRITICAL: this must be invoked synchronously
  // from a user-gesture handler (button onClick) — iOS Safari rejects
  // getUserMedia calls that happen after any `await` in an async handler
  // because the gesture context expires across the microtask. Calling
  // it inside useEffect (the previous shape) was the iOS root cause.
  const requestCamera = useCallback(() => {
    stopStream();
    const requestId = requestIdRef.current;
    // Commit the video element before an already-granted request can resolve.
    flushSync(() => {
      setCameraError(null);
      setCameraRequested(true);
      setStreamReady(false);
    });

    const failPlayback = (key: string) => {
      if (requestId !== requestIdRef.current) return;
      stopStream();
      setCameraError({ key, allowFallback: false });
    };

    // Synchronous getUserMedia call — no awaited code can run before this line
    // when this function is invoked from a button onClick.
    requestLivenessCamera(navigator.mediaDevices, window.isSecureContext)
      .then((stream) => {
        if (requestId !== requestIdRef.current) {
          stream.getTracks().forEach(t => t.stop());
          return;
        }
        streamRef.current = stream;
        const video = videoRef.current;
        if (!video) {
          // Component unmounted between the gesture and the resolved promise.
          stream.getTracks().forEach(t => t.stop());
          streamRef.current = null;
          setCameraError({ key: 'liveness.errVideoStart', allowFallback: false });
          return;
        }
        video.srcObject = stream;

        // Wait for the video to actually start rendering frames before
        // letting the liveness state machine begin its challenge.
        const onPlaying = () => {
            if (requestId !== requestIdRef.current) return;
            if (readyTimerRef.current) {
              clearTimeout(readyTimerRef.current);
              readyTimerRef.current = undefined;
            }
            setStreamReady(true);
        };
        video.addEventListener('playing', onPlaying, { once: true });
        removePlayingListenerRef.current = () => video.removeEventListener('playing', onPlaying);

        readyTimerRef.current = setTimeout(() => {
          failPlayback('liveness.errTimeout');
        }, STREAM_READY_TIMEOUT_MS);

        // Surface play() rejections instead of swallowing them — on iOS this
        // is one of the failure modes that previously left the user stranded.
        // Clear the readiness timer too so the 8s timeout doesn't later
        // overwrite this more specific message.
        video.play().catch(() => {
          failPlayback('liveness.errVideoStart');
        });
      })
      .catch((err: unknown) => {
        if (requestId !== requestIdRef.current) return;
        stopStream();
        const info = mapCameraError(err);
        // Keep the original error in the console for support diagnostics.
        console.error('Camera access failed:', err);
        if (info.allowFallback) {
          // No camera hardware — the legacy static-photo capture is our only path.
          onFallback();
        } else {
          setCameraError(info);
        }
      });
  }, [onFallback, stopStream]);

  useImperativeHandle(ref, () => ({ requestCamera }), [requestCamera]);

  const handleComplete = useCallback(
    (blob: Blob, metadata: LivenessMetadata) => {
      stopStream();
      onComplete(blob, metadata);
    },
    [onComplete, stopStream],
  );

  const {
    phase,
    step,
    firstDirection,
    feedback,
    error,
    retry,
  } = useActiveLiveness({
    videoElement: streamReady ? videoRef.current : null,
    canvasElement: canvasRef.current,
    enabled: streamReady,
    onComplete: handleComplete,
  });

  // 语音提示：相机就绪播「对准」，转头相位按方向播提示，失败/完成各播对应片段；
  // 预生成 TTS 片段播放失败保持静默（无浏览器 TTS 回退）；卸载/取消时停止播放。
  const turnDirection = step === 1 ? firstDirection : opposite(firstDirection);
  useEffect(() => {
    preloadVoicePrompts(i18n.language, ['align', 'turn_left', 'turn_right', 'retry', 'complete']);
  }, [i18n.language]);
  useEffect(() => {
    if (!streamReady) return;
    if (phase === 'ready') playVoicePrompt(i18n.language, 'align');
    else if (phase === 'turn') playVoicePrompt(i18n.language, turnDirection === 'left' ? 'turn_left' : 'turn_right');
    // 回正闭环与演示页一致：转身完成后复用「请正对屏幕」片段提示回到正前方。
    else if (phase === 'return_center') playVoicePrompt(i18n.language, 'align');
    else if (phase === 'failed') playVoicePrompt(i18n.language, 'retry');
    else if (phase === 'completed') playVoicePrompt(i18n.language, 'complete');
  }, [phase, turnDirection, streamReady, i18n.language]);
  useEffect(() => () => stopVoicePrompt(), []);

  // ── Pre-camera intro screen — gates getUserMedia behind an explicit user gesture ──
  if (!cameraRequested) {
    return (
      <div style={frameStyle}>
        <style>{LIVENESS_CSS}</style>
        <div className="lv-intro">
          <h2 className="lv-intro-title">{t('liveness.introTitle')}</h2>
          <p className="lv-intro-body">
            {t('liveness.introBody')}
          </p>
          <button onClick={requestCamera} className="lv-btn-primary">
            {t('liveness.startCamera')}
          </button>
          <button onClick={onCancel} className="lv-btn-ghost">
            {t(appAppearance ? 'identityFace.cancel' : 'liveness.skip')}
          </button>
        </div>
      </div>
    );
  }

  // ── Camera error screen — surfaces NotAllowed / NotReadable / play() / timeout ──
  if (cameraError) {
    return (
      <div style={frameStyle}>
        <style>{LIVENESS_CSS}</style>
        <div className="lv-intro">
          <h2 className="lv-intro-title lv-intro-title--err">{t('liveness.errTitle')}</h2>
          <p className="lv-intro-body">{t(cameraError.key, cameraError.params ?? {})}</p>
          <button onClick={requestCamera} className="lv-btn-primary">
            {t('liveness.tryAgain')}
          </button>
          <button onClick={onCancel} className="lv-btn-ghost">
            {t(appAppearance ? 'identityFace.cancel' : 'liveness.skip')}
          </button>
        </div>
      </div>
    );
  }

  const direction = step === 1 ? firstDirection : opposite(firstDirection);
  const steps = ['stepAlign', firstDirection === 'left' ? 'stepLeft' : 'stepRight',
    'stepCenter', firstDirection === 'left' ? 'stepRight' : 'stepLeft', 'stepCenter'];
  const progress = step / steps.length;

  // ── Border state ──
  const borderState = phase === 'failed' ? 'fail'
    : phase === 'completed' ? 'success'
    : (phase === 'turn' || phase === 'return_center') ? 'active'
    : 'idle';

  const showScanLine = phase !== 'completed' && phase !== 'failed';
  const challengeActive = phase === 'turn' || phase === 'return_center';

  // ── Oval stroke color ──
  const ovalStroke = borderState === 'fail' ? '#ff3b5c'
    : borderState === 'success' ? '#00d4b4'
    : appAppearance ? '#c4a5ff'
    : borderState === 'active' ? '#00ffdf' : '#00d4b4';

  return (
    <div style={frameStyle} className={appAppearance ? 'lv-frame--app' : undefined}>
      <style>{LIVENESS_CSS}</style>

      {/* Video + Overlays */}
      <div className="lv-preview" style={{
        position: 'relative',
        width: '100%',
        aspectRatio: `${videoDims.w}/${videoDims.h}`,
        maxHeight: appAppearance ? undefined : '70vh',
      }}>
        <video
          ref={videoRef}
          autoPlay
          playsInline
          muted
          style={{
            display: 'block',
            width: '100%',
            height: '100%',
            objectFit: 'cover',
            transform: 'scaleX(-1)',
          }}
        />
        <canvas ref={canvasRef} style={{ display: 'none' }} />

        {/* Ambient glow — top-left */}
        <div className="lv-glow lv-glow-tl" />

        {/* Oval face guide with mask + animated border */}
        <svg
          style={{
            position: 'absolute',
            inset: 0,
            width: '100%',
            height: '100%',
            pointerEvents: 'none',
            zIndex: 2,
          }}
          viewBox={`0 0 ${videoDims.w} ${videoDims.h}`}
          preserveAspectRatio={appAppearance ? 'none' : 'xMidYMid slice'}
        >
          <defs>
            <mask id="face-oval-mask">
              <rect width={videoDims.w} height={videoDims.h} fill="white" />
              <ellipse {...faceOval} fill="black" />
            </mask>
          </defs>
          {/* Darken area outside the oval */}
          <rect
            width={videoDims.w}
            height={videoDims.h}
            fill="rgba(4,13,26,0.55)"
            mask="url(#face-oval-mask)"
          />
          {/* Animated oval border */}
          <ellipse
            {...faceOval}
            fill="none"
            stroke={ovalStroke}
            strokeWidth={2.5}
            className={`lv-oval lv-oval--${borderState}`}
          />
        </svg>

        {/* Scan line */}
        {showScanLine && (
          <div className={`lv-scan ${challengeActive ? 'lv-scan--fast' : ''}`} />
        )}

        {/* Direction arrow for head turn */}
        {phase === 'turn' && (
          <div style={{
            position: 'absolute',
            top: '42%',
            left: direction === 'right' ? 'auto' : 16,
            right: direction === 'right' ? 16 : 'auto',
            transform: 'translateY(-50%)',
            zIndex: 5,
          }}>
            <div className="lv-arrow-pulse">
              <svg width="52" height="52" viewBox="0 0 24 24" fill="none">
                <path
                  d={direction === 'right'
                    ? 'M5 12h14m0 0l-6-6m6 6l-6 6'
                    : 'M19 12H5m0 0l6-6m-6 6l6 6'}
                  stroke={appAppearance ? '#c4a5ff' : '#00ffdf'}
                  strokeWidth={2.5}
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              </svg>
            </div>
          </div>
        )}

        {/* Progress ring (top-right) */}
        {challengeActive && (
          <div style={{ position: 'absolute', top: 12, right: 12, zIndex: 5 }}>
            <svg width="44" height="44" viewBox="0 0 44 44">
              <circle cx="22" cy="22" r="18" fill="none" stroke="rgba(0,212,180,0.12)" strokeWidth={3} />
              <circle
                cx="22" cy="22" r="18"
                fill="none"
                stroke={progress > 0.75 ? '#ffb547' : '#00d4b4'}
                strokeWidth={3}
                strokeLinecap="round"
                strokeDasharray={`${2 * Math.PI * 18}`}
                strokeDashoffset={`${2 * Math.PI * 18 * (1 - Math.max(0, Math.min(1, progress)))}`}
                transform="rotate(-90 22 22)"
                style={{ transition: 'stroke-dashoffset 0.1s linear, stroke 0.3s' }}
              />
            </svg>
          </div>
        )}

        {/* Processing overlay — shown while backend analyzes */}
        {isProcessing && (
          <div className="lv-processing">
            <div className="lv-processing-spinner" />
            <p className="lv-processing-text">{t('liveness.processing')}</p>
            <p className="lv-processing-sub">{t(appAppearance ? 'identityFace.processingHint' : 'liveness.processingSub')}</p>
          </div>
        )}

        {/* Cancel pill — top-left */}
        {!isProcessing && (
          <button onClick={onCancel} className="lv-cancel">
            {appAppearance ? t('identityFace.cancel') : phase === 'completed' ? 'Done' : 'Skip'}
          </button>
        )}
      </div>

      {/* Instructions sit below the preview, even when translation wraps. */}
      {!isProcessing && (
        <div className="lv-bar">
          <p className="lv-bar-text" aria-live="polite" style={{
            color: phase === 'completed' ? (appAppearance ? '#198367' : '#00d4b4') : phase === 'failed' ? '#ff3b5c' : appAppearance ? 'var(--ink)' : '#e8f4f8',
          }}>
            {phase === 'ready' ? t('liveness.instructionReady')
              : phase === 'turn' ? (direction === 'left' ? t('liveness.instructionTurnLeft') : t('liveness.instructionTurnRight'))
              : phase === 'return_center' ? t('liveness.instructionReturn')
              : phase === 'capturing' ? t('liveness.instructionCapturing')
              : phase === 'completed' ? t('liveness.instructionCaptured')
              : t('liveness.instructionFailed')}
          </p>

          {error && <p role="alert" className="lv-bar-error">{t(error)}</p>}
          {streamReady && !['failed', 'capturing', 'completed'].includes(phase) &&
            <p className="lv-pose-feedback" role="status">{t(`liveness.${feedback}`)}</p>}
          <ol className="lv-steps" aria-label={t('liveness.stepsLabel')}>
            {steps.map((key, i) => (
              <li key={i} aria-current={i === step ? 'step' : undefined}
                className={i < step ? 'lv-step--done' : i === step ? 'lv-step--current' : undefined}>
                <span aria-hidden="true">{i < step ? '✓' : i + 1}</span>
                {t(`liveness.${key}`)}
              </li>
            ))}
          </ol>

          {/* Retry button */}
          {phase === 'failed' && (
            <button onClick={retry} className="lv-btn-retry">
              {t('liveness.tryAgain')}
            </button>
          )}
        </div>
      )}
    </div>
  );
});

// ─── Injected CSS ──────────────────────────────────────

const LIVENESS_CSS = `
.lv-frame--app { display: flex; flex-direction: column; max-height: 100%; }
.lv-frame--app .lv-preview { min-height: 0; overflow: hidden; }
.lv-frame--app .lv-preview video { position: absolute; inset: 0; }
.lv-frame--app .lv-bar { flex: none; }

/* ── Pre-camera intro + camera-error screens ── */
.lv-intro {
  display: flex; flex-direction: column; align-items: center;
  text-align: center; gap: 14px;
  padding: 48px 28px;
}
.lv-intro-title {
  margin: 0;
  font-family: var(--sans);
  font-size: 20px; font-weight: 600;
  letter-spacing: -0.01em;
  color: var(--ink);
}
.lv-intro-title--err { color: #ff3b5c; }
.lv-intro-body {
  margin: 0;
  max-width: 360px;
  font-family: var(--sans);
  font-size: 14px; line-height: 1.5;
  color: var(--mid);
}
.lv-btn-primary {
  margin-top: 10px;
  padding: 12px 32px;
  border: 1px solid var(--ink);
  background: var(--ink);
  color: var(--paper);
  font-family: var(--mono);
  font-size: 13px; font-weight: 500;
  letter-spacing: 0.05em; text-transform: uppercase;
  cursor: pointer;
  transition: transform 0.18s;
}
.lv-btn-primary:hover { transform: translateY(-1px); }
.lv-btn-ghost {
  padding: 8px 20px;
  border: 1px solid var(--rule);
  background: transparent;
  color: var(--mid);
  font-family: var(--mono);
  font-size: 11px;
  letter-spacing: 0.07em;
  cursor: pointer;
  transition: all 0.18s;
}
.lv-btn-ghost:hover { border-color: var(--ink); color: var(--ink); }

/* ── Ambient Glow (removed for v2 -- kept as invisible placeholder) ── */
.lv-glow {
  position: absolute; pointer-events: none; z-index: 0; display: none;
}
.lv-glow-tl { display: none; }

/* ── Scan Line ── */
.lv-scan {
  position: absolute; left: 18%; right: 18%;
  height: 1px; z-index: 3; pointer-events: none;
  background: linear-gradient(90deg, transparent, var(--accent), transparent);
  animation: lv-fscan 2s ease-in-out infinite;
}
.lv-scan--fast { animation-duration: 0.9s; }

/* ── Oval Border Animations ── */
.lv-oval { transition: stroke 0.3s, filter 0.3s; }
.lv-oval--idle   { animation: lv-borderIdle 2.4s ease infinite; }
.lv-oval--active { animation: lv-borderActive 0.8s ease infinite; }
.lv-oval--success { animation: lv-borderSuccess 0.6s ease forwards; }
.lv-oval--fail   { filter: drop-shadow(0 0 30px rgba(255,59,92,0.35)); }

/* ── Direction Arrow ── */
.lv-arrow-pulse { animation: lv-arrowPulse 1.2s ease-in-out infinite; }

/* ── Cancel Pill ── */
.lv-cancel {
  position: absolute; top: 12px; left: 12px; z-index: 10;
  padding: 6px 14px;
  border: 1px solid var(--rule);
  background: var(--panel);
  color: var(--mid);
  font-family: var(--mono);
  font-size: 11px; letter-spacing: 0.07em;
  cursor: pointer; transition: all 0.2s;
}
.lv-cancel:hover { border-color: var(--ink); color: var(--ink); }

/* ── Instructions below the camera preview ── */
.lv-bar {
  padding: 14px 20px 18px;
  background: var(--panel);
  border-top: 1px solid var(--rule);
  display: flex; flex-direction: column; align-items: center; gap: 8px;
}
.lv-bar-text {
  margin: 0;
  font-family: var(--sans);
  font-size: 15px; font-weight: 600; letter-spacing: -0.01em;
}
.lv-bar-error {
  margin: 0;
  font-family: var(--mono);
  font-size: 11px; color: #ff3b5c; letter-spacing: 0.04em;
}

.lv-pose-feedback { margin: 0; color: var(--mid); font-size: 13px; text-align: center; }
.lv-steps {
  display: grid; grid-template-columns: repeat(5, minmax(0, 1fr));
  width: 100%; gap: 3px; padding: 0; margin: 0; list-style: none;
  color: var(--mid); font-size: 11px; text-align: center;
}
.lv-steps li { display: grid; justify-items: center; align-content: start; gap: 4px; overflow-wrap: anywhere; }
.lv-steps li span {
  display: grid; place-items: center; width: 20px; height: 20px; border-radius: 50%;
  border: 1px solid currentColor; font-size: 11px;
}
.lv-steps .lv-step--current { color: var(--ink); font-weight: 700; }
.lv-step--current span { box-shadow: 0 0 0 2px var(--accent); }
.lv-steps .lv-step--done { color: var(--ink); }

/* ── Retry Button ── */
.lv-btn-retry {
  margin-top: 2px; padding: 10px 28px; border: 1px solid var(--ink);
  background: var(--ink); color: var(--paper);
  font-family: var(--mono);
  font-size: 13px; font-weight: 500;
  letter-spacing: 0.05em; text-transform: uppercase;
  cursor: pointer; position: relative; overflow: hidden;
  transition: all 0.18s;
}
.lv-btn-retry:hover { transform: translateY(-1px); }

/* ── Processing Overlay ── */
.lv-processing {
  position: absolute; inset: 0; z-index: 20;
  display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 16px;
  background: var(--panel);
  border: 1px solid var(--rule);
}
.lv-processing-spinner {
  width: 48px; height: 48px; border-radius: 50%;
  border: 3px solid var(--rule);
  border-top-color: var(--accent);
  animation: lv-spin 0.8s linear infinite;
}
.lv-processing-text {
  margin: 0;
  font-family: var(--sans);
  font-size: 16px; font-weight: 600; color: var(--ink);
  letter-spacing: -0.01em;
}
.lv-processing-sub {
  margin: 0;
  font-family: var(--mono);
  font-size: 11px; color: var(--soft);
  letter-spacing: 0.04em;
}

/* ── Keyframes ── */
@keyframes lv-fscan {
  0%   { top: 18%; opacity: 0; }
  8%   { opacity: 1; }
  92%  { opacity: 1; }
  100% { top: 66%; opacity: 0; }
}
@keyframes lv-borderIdle {
  0%, 100% { filter: drop-shadow(0 0 18px rgba(0,212,180,0.15)); }
  50%      { filter: drop-shadow(0 0 36px rgba(0,212,180,0.32)); }
}
@keyframes lv-borderActive {
  0%, 100% { filter: drop-shadow(0 0 24px rgba(0,255,223,0.3)); }
  50%      { filter: drop-shadow(0 0 50px rgba(0,255,223,0.55)); }
}
@keyframes lv-borderSuccess {
  from { filter: drop-shadow(0 0 20px rgba(0,212,180,0.3)); }
  to   { filter: drop-shadow(0 0 70px rgba(0,212,180,0.7)); }
}
@keyframes lv-arrowPulse {
  0%, 100% { opacity: 0.6; transform: scale(1); }
  50%      { opacity: 1; transform: scale(1.15); }
}
@keyframes lv-spin {
  to { transform: rotate(360deg); }
}
`;
