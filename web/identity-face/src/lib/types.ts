export type IdentityMode = 'authenticate' | 'verify'
export type LivenessAction = 'straight' | 'turn_left' | 'turn_right' | 'mouth_open'
export type LivenessPhase = 'ready' | 'action' | 'capturing' | 'completed' | 'failed'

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

export interface LivenessChallenge {
  challenge_id: string
  actions: LivenessAction[]
  frames_per_action: number
  frame_count: number
  nonce: string
  expires_at: string
}

export interface IdentitySessionResult {
  embed_session_id: string
  parent_origin: string
  expires_at: string
  profile_id: string
  user_id: string
  mode: IdentityMode
  challenge?: LivenessChallenge | null
  result: FaceDemoVerification | null
}

export type IdentityEvent = { source: 'idswyft-identity'; version: 1; embed_session_id: string } & (
  | { type: 'ready' | 'expired' }
  | { type: 'result'; payload: IdentitySessionResult }
  | { type: 'error'; payload: { code: string } }
)
