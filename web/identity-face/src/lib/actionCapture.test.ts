import { describe, expect, it } from 'bun:test'
import { actionFeedback, CLIENT_MOUTH_OPEN_RATIO, CLIENT_STRAIGHT_YAW, CLIENT_TURN_YAW } from './actionCapture'

describe('multi-step action feedback', () => {
  it('handles pose issues and straight pose', () => {
    expect(actionFeedback('straight', { issue: 'noFace' }, null)).toBe('noFace')
    expect(actionFeedback('straight', { issue: 'multipleFaces' }, null)).toBe('multipleFaces')
    expect(actionFeedback('straight', { issue: 'alignFace' }, null)).toBe('alignFace')
    expect(actionFeedback('straight', { yaw: CLIENT_STRAIGHT_YAW + 1, mouth: 0.5 }, null)).toBe('lookStraight')
    expect(actionFeedback('straight', { yaw: -CLIENT_STRAIGHT_YAW, mouth: 0.5 }, null)).toBe('holdStill')
  })

  it('matches left/right turn signs and rejects the opposite direction', () => {
    expect(actionFeedback('turn_left', { yaw: CLIENT_TURN_YAW, mouth: 0.5 }, null)).toBe('holdStill')
    expect(actionFeedback('turn_left', { yaw: 5, mouth: 0.5 }, null)).toBe('turnFurther')
    expect(actionFeedback('turn_left', { yaw: -CLIENT_TURN_YAW, mouth: 0.5 }, null)).toBe('wrongDirection')
    expect(actionFeedback('turn_right', { yaw: -CLIENT_TURN_YAW, mouth: 0.5 }, null)).toBe('holdStill')
    expect(actionFeedback('turn_right', { yaw: 5, mouth: 0.5 }, null)).toBe('turnFurther')
    expect(actionFeedback('turn_right', { yaw: CLIENT_TURN_YAW, mouth: 0.5 }, null)).toBe('wrongDirection')
  })

  it('requires mouth opening relative to the straight baseline', () => {
    const baseline = 0.5
    expect(actionFeedback('mouth_open', { yaw: 0, mouth: baseline * CLIENT_MOUTH_OPEN_RATIO }, baseline)).toBe('holdStill')
    expect(actionFeedback('mouth_open', { yaw: 0, mouth: baseline * 1.05 }, baseline)).toBe('openMouth')
    expect(actionFeedback('mouth_open', { yaw: 0, mouth: 0.9 }, null)).toBe('openMouth')
  })
})
