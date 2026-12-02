import { describe, expect, it } from 'vitest';
import { poseFeedback, shouldCaptureTurnPeak, stepConfirmed, updatePoseHold } from './turnCapture';

describe('sequential head-turn capture', () => {
  it('requires a single centered face before prompting for a turn', () => {
    expect(poseFeedback({ issue: 'noFace' }, 0, 'left', 0)).toBe('noFace');
    expect(poseFeedback({ issue: 'multipleFaces' }, 0, 'left', 0)).toBe('multipleFaces');
    expect(poseFeedback({ issue: 'alignFace' }, 0, 'left', 0)).toBe('alignFace');
    expect(poseFeedback({ yaw: -17 }, 0, 'left', 0)).toBe('lookStraight');
    expect(poseFeedback({ yaw: 4 }, 0, 'left', 0)).toBe('holdStill');
  });

  it.each(['left', 'right'] as const)('keeps the requested %s turn pending until the right movement is detected', (direction) => {
    const sign = direction === 'left' ? 1 : -1;
    const baseline = 3;
    expect(poseFeedback({ yaw: baseline }, 1, direction, baseline)).toBe('turnFurther');
    expect(poseFeedback({ yaw: baseline - 20 * sign }, 1, direction, baseline)).toBe('wrongDirection');
    const turned = { yaw: baseline + 18 * sign };
    expect(poseFeedback(turned, 1, direction, baseline)).toBe('holdStill');
    expect(poseFeedback(turned, 2, direction, baseline)).toBe('lookStraight');
    expect(poseFeedback({ yaw: baseline - 18 * sign }, 3, direction, baseline)).toBe('holdStill');
    expect(poseFeedback({ yaw: baseline - 18 * sign }, 4, direction, baseline)).toBe('lookStraight');
    expect(poseFeedback({ yaw: baseline + 1 }, 4, direction, baseline)).toBe('holdStill');
  });

  it('resets the hold on a wrong pose, missing face, or a stale sample', () => {
    let hold = updatePoseHold(null, 'holdStill', 0);
    hold = updatePoseHold(hold, 'holdStill', 700);
    expect(stepConfirmed(1, hold!, 0)).toBe(false);
    expect(updatePoseHold(hold, 'wrongDirection', 800)).toBeNull();
    expect(updatePoseHold(hold, 'noFace', 800)).toBeNull();
    hold = updatePoseHold(hold, 'holdStill', 1650);
    expect(hold).toEqual({ since: 1650, last: 1650 });
    hold = updatePoseHold(hold, 'holdStill', 2200);
    hold = updatePoseHold(hold, 'holdStill', 2920);
    expect(stepConfirmed(1, hold!, 0)).toBe(true);
  });

  it('only submits once the last center pose and minimum challenge time are satisfied', () => {
    expect(stepConfirmed(4, { since: 6600, last: 7900 }, 0)).toBe(false);
    expect(stepConfirmed(4, { since: 7850, last: 8200 }, 0)).toBe(false);
    expect(stepConfirmed(4, { since: 6850, last: 8200 }, 0)).toBe(true);
  });

  it.each(['left', 'right'] as const)('retains the first qualifying %s pose before deeper turn frames', (direction) => {
    const sign = direction === 'left' ? 1 : -1;
    const captures: number[] = [];
    const capturedYaw: number[] = [];
    let hold = null as ReturnType<typeof updatePoseHold>;
    for (const [timestamp, yaw] of [[0, 10], [100, 16], [300, 40], [520, 60], [940, 65], [1400, 60]]) {
      const feedback = poseFeedback({ yaw: sign * yaw }, 3, direction === 'left' ? 'right' : 'left', 0);
      hold = updatePoseHold(hold, feedback, timestamp);
      if (hold && shouldCaptureTurnPeak(3, captures, timestamp)) {
        captures.push(timestamp);
        capturedYaw.push(yaw);
      }
    }
    expect(captures).toEqual([100, 520, 940]);
    expect(capturedYaw).toEqual([16, 60, 65]);
    // Candidate collection must not complete the required sustained turn early.
    expect(stepConfirmed(3, hold!, 0)).toBe(false);
    expect(stepConfirmed(3, updatePoseHold(hold, 'holdStill', 1500)!, 0)).toBe(true);
  });

  it('does not sample other steps and can sample immediately after a hold resets', () => {
    for (const step of [0, 1, 2, 4]) expect(shouldCaptureTurnPeak(step, [], 1000)).toBe(false);
    expect(updatePoseHold({ since: 100, last: 300 }, 'wrongDirection', 400)).toBeNull();
    // The hook discards pending candidates when the hold resets.
    const hold = updatePoseHold(null, 'holdStill', 500)!;
    expect(shouldCaptureTurnPeak(3, [], hold.last)).toBe(true);
    expect(shouldCaptureTurnPeak(3, [500], 600)).toBe(false);
  });
});
