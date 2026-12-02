import { useEffect, useRef, useState, useCallback } from 'react';
import { opposite, poseFeedback, shouldCaptureTurnPeak, stepConfirmed, updatePoseHold, type ChallengeDirection, type PoseFeedback, type PoseHold } from './turnCapture';

export type LivenessPhase = 'ready' | 'turn' | 'return_center' | 'capturing' | 'completed' | 'failed';

interface AnalysisFrame {
  frame_base64: string;
  timestamp: number;
  phase: 'turn1_start' | 'turn1_peak' | 'turn1_return' | 'turn_start' | 'turn_peak' | 'turn_return';
}

export interface LivenessMetadata {
  challenge_type: 'head_turn';
  challenge_direction: ChallengeDirection;
  frames: AnalysisFrame[];
  start_timestamp: number;
  end_timestamp: number;
  screen_width?: number;
  screen_height?: number;
  virtual_camera_check?: { label: string; suspected_virtual: boolean };
}

interface UseActiveLivenessOptions {
  videoElement: HTMLVideoElement | null;
  canvasElement: HTMLCanvasElement | null;
  enabled: boolean;
  onComplete: (bestFrame: Blob, metadata: LivenessMetadata) => void;
}

const PHASES: LivenessPhase[] = ['ready', 'turn', 'return_center', 'turn', 'return_center'];
const FRAME_PHASES: AnalysisFrame['phase'][] = ['turn1_start', 'turn1_peak', 'turn1_return', 'turn_peak', 'turn_return'];
const CHALLENGE_TIMEOUT_MS = 35000;
const MODEL_TIMEOUT_MS = 20000;
const SAMPLE_INTERVAL_MS = 100;
const VIRTUAL_CAMERA_REGEX = /obs|virtual|manycam|snap camera|fake|xsplit|streamlabs/i;

function pickDirection(): ChallengeDirection {
  return Math.random() < 0.5 ? 'left' : 'right';
}

function encodeAnalysisFrame(source: HTMLCanvasElement, canvas: HTMLCanvasElement): string {
  const scale = Math.min(1, 640 / source.width, 480 / source.height);
  canvas.width = Math.round(source.width * scale);
  canvas.height = Math.round(source.height * scale);
  const context = canvas.getContext('2d');
  if (!context) throw new Error('Canvas unavailable');
  context.drawImage(source, 0, 0, canvas.width, canvas.height);
  const encoded = canvas.toDataURL('image/jpeg', 0.7).replace(/^data:image\/jpeg;base64,/, '');
  if (!encoded || encoded.length > 200_000) throw new Error('Invalid capture');
  return encoded;
}

export function useActiveLiveness({ videoElement, canvasElement, enabled, onComplete }: UseActiveLivenessOptions) {
  const [firstDirection, setFirstDirection] = useState<ChallengeDirection>(pickDirection);
  const [step, setStep] = useState(0);
  const [phase, setPhase] = useState<LivenessPhase>('ready');
  const [feedback, setFeedback] = useState<PoseFeedback | 'loadingPose'>('loadingPose');
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);
  const complete = useRef(onComplete);
  useEffect(() => { complete.current = onComplete; }, [onComplete]);

  useEffect(() => {
    if (!enabled || !videoElement || !canvasElement) return;

    let stopped = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let deadline: ReturnType<typeof setTimeout>;
    let currentStep = 0;
    let hold: PoseHold | null = null;
    let baseline = 0;
    let lastVideoTime = -1;
    let startedAt = 0;
    let pendingPeaks: AnalysisFrame[] = [];
    const frames: AnalysisFrame[] = [];
    const analysisCanvas = document.createElement('canvas');
    const label = (videoElement.srcObject as MediaStream | null)?.getVideoTracks()[0]?.label;
    const context = canvasElement.getContext('2d');
    const fail = (key: string) => {
      if (stopped) return;
      stopped = true;
      clearTimeout(timer);
      clearTimeout(deadline);
      setError(key);
      setPhase('failed');
    };
    if (!context) {
      fail('liveness.canvasContextUnavailable');
      return;
    }

    deadline = setTimeout(() => fail('liveness.poseUnavailable'), MODEL_TIMEOUT_MS);
    void import('./facePose').then(async model => {
      await model.loadFacePoseModels();
      if (stopped) return;
      clearTimeout(deadline);
      startedAt = performance.now();
      deadline = setTimeout(() => fail('liveness.challengeTimeout'), CHALLENGE_TIMEOUT_MS);
      setFeedback('noFace');

      const sample = async () => {
        if (stopped) return;
        if (videoElement.readyState >= 2 && videoElement.currentTime !== lastVideoTime && videoElement.videoWidth > 0) {
          lastVideoTime = videoElement.currentTime;
          const timestamp = performance.now();
          const scale = Math.min(1, 1280 / Math.max(videoElement.videoWidth, videoElement.videoHeight));
          const width = Math.round(videoElement.videoWidth * scale);
          const height = Math.round(videoElement.videoHeight * scale);
          if (canvasElement.width !== width) canvasElement.width = width;
          if (canvasElement.height !== height) canvasElement.height = height;
          context.drawImage(videoElement, 0, 0, width, height);
          const pose = await model.detectFacePose(canvasElement, videoElement);
          if (stopped) return;
          const indication = poseFeedback(pose, currentStep, firstDirection, baseline);
          setFeedback(indication);
          const lastHold = hold;
          hold = updatePoseHold(hold, indication, timestamp);
          if (!hold || lastHold?.since !== hold.since) pendingPeaks = [];

          if (hold && 'yaw' in pose) {
            const capture = (phase: AnalysisFrame['phase']): AnalysisFrame => ({
              phase, timestamp, frame_base64: encodeAnalysisFrame(canvasElement, analysisCanvas),
            });
            if (stepConfirmed(currentStep, hold, startedAt)) {
              frames.push(...pendingPeaks, capture(FRAME_PHASES[currentStep]));
              pendingPeaks = [];
              if (currentStep === 0 || currentStep === 2) baseline = pose.yaw;
              if (currentStep === 2) frames.push({ ...frames[frames.length - 1], phase: 'turn_start' });
              currentStep += 1;
              hold = null;
              setStep(currentStep);
              if (currentStep === FRAME_PHASES.length) {
                clearTimeout(deadline);
                setPhase('capturing');
                // The selfie and final analysis frame come from the same exposure.
                canvasElement.toBlob(blob => {
                  if (stopped) return;
                  if (!blob) { fail('liveness.frameCaptureFailed'); return; }
                  stopped = true;
                  setPhase('completed');
                  complete.current(blob, {
                    challenge_type: 'head_turn', challenge_direction: opposite(firstDirection), frames,
                    start_timestamp: startedAt, end_timestamp: timestamp,
                    screen_width: window.innerWidth, screen_height: window.innerHeight,
                    virtual_camera_check: label ? { label, suspected_virtual: VIRTUAL_CAMERA_REGEX.test(label) } : undefined,
                  });
                }, 'image/jpeg', 0.92);
                return;
              }
              setPhase(PHASES[currentStep]);
              setFeedback(currentStep === 1 || currentStep === 3 ? 'turnFurther' : 'lookStraight');
            } else if (shouldCaptureTurnPeak(currentStep, pendingPeaks.map(frame => frame.timestamp), timestamp)) {
              pendingPeaks.push(capture('turn_peak'));
            }
          }
        }
        timer = setTimeout(() => { void sample().catch(() => fail('liveness.poseUnavailable')); }, SAMPLE_INTERVAL_MS);
      };
      await sample();
    }).catch(() => fail('liveness.poseUnavailable'));

    return () => {
      stopped = true;
      clearTimeout(timer);
      clearTimeout(deadline);
    };
  }, [enabled, videoElement, canvasElement, firstDirection, attempt]);

  const retry = useCallback(() => {
    setFirstDirection(pickDirection());
    setStep(0);
    setPhase('ready');
    setFeedback('loadingPose');
    setError(null);
    setAttempt(value => value + 1);
  }, []);

  return { phase, step, firstDirection, feedback, error, retry };
}
