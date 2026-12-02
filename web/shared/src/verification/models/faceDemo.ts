import { z } from 'zod';
import { FaceMatchResultSchema } from './schemas.js';

export const FaceDemoSessionSchema = z.object({
  enrollment_id: z.string().uuid(),
  expires_at: z.string().datetime(),
  liveness_score: z.number().min(0).max(1),
});
export const FaceDemoVerificationSchema = z.object({
  matched: z.boolean(),
  failure_code: z.enum(['IDENTITY_CALLBACK_FAILED', 'IDENTITY_DOCUMENT_FACE_MISMATCH', 'IDENTITY_CAPTURE_FACE_INCONSISTENT']).optional(),
  expires_at: z.string().datetime(),
  liveness: z.object({ passed: z.boolean(), score: z.number().min(0).max(1) }),
  face_match: FaceMatchResultSchema.nullable(),
});
export const FaceDemoSessionIdSchema = z.object({ enrollment_id: z.string().uuid() });
export type FaceDemoSession = z.infer<typeof FaceDemoSessionSchema>;
export type FaceDemoVerification = z.infer<typeof FaceDemoVerificationSchema>;

export const FaceEmbedCreateSchema = z.object({ parent_origin: z.string().url().max(256) });
export const FaceEmbedInfoSchema = z.object({
  embed_session_id: z.string().uuid(), parent_origin: z.string().url(), expires_at: z.string().datetime(),
});
export const FaceEmbedCreatedSchema = FaceEmbedInfoSchema.extend({ embed_url: z.string().url() });
export const FaceEmbedResultSchema = FaceEmbedInfoSchema.extend({
  enrollment_id: z.string().uuid().nullable(), result: FaceDemoVerificationSchema.nullable(),
});
export type FaceEmbedInfo = z.infer<typeof FaceEmbedInfoSchema>;
export type FaceEmbedEvent = {
  source: 'idswyft-face'; version: 1; embed_session_id: string;
} & (
  | { type: 'ready' | 'cleared' | 'expired' }
  | { type: 'enrolled'; payload: FaceDemoSession }
  | { type: 'verified'; payload: FaceDemoVerification }
  | { type: 'error'; payload: { code: string } }
);
