import type { ChallengeDirection } from './turnCapture'

export type IdentityMode = 'authenticate' | 'verify'
export type LivenessPhase = 'ready' | 'turn' | 'return_center' | 'capturing' | 'completed' | 'failed'
export type AnalysisFramePhase = 'turn1_start' | 'turn1_peak' | 'turn1_return' | 'turn_start' | 'turn_peak' | 'turn_return'

export interface FaceMatchResult {
  similarity_score: number
  passed: boolean
  threshold_used?: number
  comparison_metric?: string
  euclidean_distance?: number
  distance_threshold_used?: number
  failure_reason?: string
}

export interface FaceDemoVerification {
  matched: boolean
  failure_code?: string
  expires_at: string
  liveness: { passed: boolean; score: number }
  face_match: FaceMatchResult | null
}

export interface IdentitySessionResult {
  embed_session_id: string
  parent_origin: string
  expires_at: string
  profile_id: string
  user_id: string
  mode: IdentityMode
  result: FaceDemoVerification | null
}

export type IdentityEvent = { source: 'idswyft-identity'; version: 1; embed_session_id: string } & (
  | { type: 'ready' | 'expired' }
  | { type: 'result'; payload: IdentitySessionResult }
  | { type: 'error'; payload: { code: string } }
)

export interface AnalysisFrame {
  frame_base64: string
  timestamp: number
  phase: AnalysisFramePhase
}

export interface LivenessMetadata {
  challenge_type: 'head_turn'
  challenge_direction: ChallengeDirection
  frames: AnalysisFrame[]
  start_timestamp: number
  end_timestamp: number
  screen_width?: number
  screen_height?: number
  virtual_camera_check?: { label: string; suspected_virtual: boolean }
}
