import type { LivenessAction } from './types'

export type PoseIssue = 'noFace' | 'multipleFaces' | 'alignFace'
export type PoseFeedback =
  | PoseIssue
  | 'lookStraight'
  | 'turnFurther'
  | 'wrongDirection'
  | 'holdStill'
  | 'openMouth'

export type FacePose = { yaw: number; mouth: number } | { issue: PoseIssue }

// 未镜像图像的关键点几何：与服务端一致，鼻尖相对双眼中点向右偏移为正值，
// 即用户向自己的左侧转头时 yaw 为正；数值按度表示（服务端 0.15/0.20 比值 ×90）。
export const CLIENT_STRAIGHT_YAW = 12
export const CLIENT_TURN_YAW = 20
export const CLIENT_MOUTH_OPEN_RATIO = 1.08

export function actionFeedback(action: LivenessAction, pose: FacePose, mouthBaseline: number | null): PoseFeedback {
  if ('issue' in pose) return pose.issue
  switch (action) {
    case 'straight':
      return Math.abs(pose.yaw) <= CLIENT_STRAIGHT_YAW ? 'holdStill' : 'lookStraight'
    case 'turn_left':
      if (pose.yaw >= CLIENT_TURN_YAW) return 'holdStill'
      return pose.yaw <= -CLIENT_TURN_YAW / 2 ? 'wrongDirection' : 'turnFurther'
    case 'turn_right':
      if (pose.yaw <= -CLIENT_TURN_YAW) return 'holdStill'
      return pose.yaw >= CLIENT_TURN_YAW / 2 ? 'wrongDirection' : 'turnFurther'
    case 'mouth_open':
      return mouthBaseline !== null && pose.mouth >= mouthBaseline * CLIENT_MOUTH_OPEN_RATIO ? 'holdStill' : 'openMouth'
  }
}
