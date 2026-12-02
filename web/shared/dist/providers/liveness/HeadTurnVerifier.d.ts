import type { HeadTurnLivenessMetadata } from '../../verification/models/headTurnLivenessSchema.js';
import type { FaceLandmarksDetectionResult } from '../../types/faceRecognition.js';
export interface HeadTurnLivenessResult {
    passed: boolean;
    score: number;
    peakFrameIndices: number[];
    checks: Record<string, {
        passed: boolean;
        weight: number;
        detail?: string;
    }>;
    reason?: string;
}
/** Minimal interface for the face detection dependency (makes testing easy).
 *  The head-turn path uses the lighter landmarks-only detection — it never needs
 *  the face embedding or age/gender, so those are not computed (community #51). */
export interface FaceDetectionService {
    detectFaceLandmarksFromBuffer(buffer: Buffer): Promise<FaceLandmarksDetectionResult | null>;
}
export declare function verifyHeadTurnLiveness(metadata: HeadTurnLivenessMetadata, faceService: FaceDetectionService): Promise<HeadTurnLivenessResult>;
