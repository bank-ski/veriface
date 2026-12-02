export type ChallengeDirection = 'left' | 'right';
export type PoseFeedback = 'noFace' | 'multipleFaces' | 'alignFace' | 'lookStraight' | 'turnFurther' | 'wrongDirection' | 'holdStill';
export type FacePose = { yaw: number } | { issue: 'noFace' | 'multipleFaces' | 'alignFace' };

const HOLD_MS = [850, 1250, 1000, 1400, 1100] as const;
const MIN_CHALLENGE_DURATION_MS = 8100;
const MAX_SAMPLE_GAP_MS = 850;
const PEAK_SAMPLE_INTERVAL_MS = 420;
const MAX_PENDING_PEAKS = 3;

export function opposite(direction: ChallengeDirection): ChallengeDirection {
  return direction === 'left' ? 'right' : 'left';
}

export function poseFeedback(pose: FacePose, step: number, firstDirection: ChallengeDirection, baseline: number): PoseFeedback {
  if ('issue' in pose) return pose.issue;
  if (step === 0) return Math.abs(pose.yaw) <= 12 ? 'holdStill' : 'lookStraight';
  if (step === 2 || step === 4) {
    return Math.abs(pose.yaw - baseline) <= 7 && Math.abs(pose.yaw) <= 14 ? 'holdStill' : 'lookStraight';
  }
  const direction = step === 1 ? firstDirection : opposite(firstDirection);
  // Analyze the raw, unmirrored image, using the same sign as the server verifier.
  const shift = (pose.yaw - baseline) * (direction === 'left' ? 1 : -1);
  if (shift <= -8) return 'wrongDirection';
  return shift >= 15 ? 'holdStill' : 'turnFurther';
}

export type PoseHold = { since: number; last: number };

export function updatePoseHold(previous: PoseHold | null, feedback: PoseFeedback, now: number): PoseHold | null {
  if (feedback !== 'holdStill') return null;
  return {
    since: previous && now - previous.last <= MAX_SAMPLE_GAP_MS ? previous.since : now,
    last: now,
  };
}

export function stepConfirmed(step: number, hold: PoseHold, challengeStart: number): boolean {
  return hold.last - hold.since >= HOLD_MS[step]
    && (step !== 4 || hold.last - challengeStart >= MIN_CHALLENGE_DURATION_MS);
}

/** Retain the first qualifying turn before the user moves into a deeper profile. */
export function shouldCaptureTurnPeak(step: number, timestamps: readonly number[], now: number): boolean {
  if (step !== 3 || timestamps.length >= MAX_PENDING_PEAKS) return false;
  return timestamps.length === 0 || now - timestamps[timestamps.length - 1] >= PEAK_SAMPLE_INTERVAL_MS;
}
