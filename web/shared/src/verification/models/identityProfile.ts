import { z } from 'zod';
import { FaceDemoVerificationSchema, FaceEmbedInfoSchema } from './faceDemo.js';

// Business identifiers are opaque strings, never database UUIDs or credentials.
export const BusinessUserIdSchema = z.string().min(1).max(256).refine(v => v === v.trim() && !/[\x00-\x1f\x7f]/.test(v));
export const IdentityUserSchema = z.object({ user_id: BusinessUserIdSchema }).strict();
export const IdentityDocumentTypeSchema = z.enum(['passport', 'br_cin', 'br_rg', 'national_id', 'cn_resident_id', 'br_cnh']);
export type IdentityDocumentType = z.infer<typeof IdentityDocumentTypeSchema>;
export const normalizeIdentityDocumentNumber = (value: string) =>
  value.normalize('NFKC').replace(/[\s.\-]/g, '').toUpperCase();
export const IdentityDocumentNumberSchema = z.string().max(128).transform(normalizeIdentityDocumentNumber)
  .pipe(z.string().regex(/^[A-Z0-9]{1,64}$/));
// 签发国 ISO 3166-1 alpha-2；可选透传，激活引擎的国家格式注册表。
export const IdentityIssuingCountrySchema = z.string().length(2).transform(v => v.trim().toUpperCase())
  .pipe(z.string().regex(/^[A-Z]{2}$/));
export const IdentityDocumentBindSchema = IdentityUserSchema.extend({
  document_type: IdentityDocumentTypeSchema,
  issuing_country: IdentityIssuingCountrySchema.optional(),
});
// 证件预识别请求：仅识别不建档，不携带业务用户标识。
export const IdentityDocumentPreviewRequestSchema = z.object({
  document_type: IdentityDocumentTypeSchema,
  issuing_country: IdentityIssuingCountrySchema.optional(),
}).strict();
// 证件预识别响应；未识别项为空字符串。
export const IdentityDocumentPreviewSchema = z.object({
  full_name: z.string(), document_number: z.string(), cpf: z.string(),
}).strict();
export type IdentityDocumentPreview = z.infer<typeof IdentityDocumentPreviewSchema>;
export const IdentityModeSchema = z.enum(['authenticate', 'verify']);
export const IdentitySessionCreateSchema = IdentityUserSchema.extend({
  mode: IdentityModeSchema, parent_origin: z.string().url().max(256),
  // Older clients still send this field. Callback routing uses server configuration.
  callback_host: z.unknown().optional(),
});
// 卡面印刷 CPF 仅巴西证件可提取；br_rg 老版卡面无 CPF 时缺省。
export const IdentityEnrollmentFieldsSchema = z.object({
  full_name: z.string().trim().min(1).max(100),
  document_number: IdentityDocumentNumberSchema.pipe(z.string().max(50)),
  cpf: z.string().regex(/^\d{11}$/).optional(),
}).strict();
export const IDENTITY_ENROLLMENT_FIELDS_HEADER = 'X-Identity-Include-Document-Fields';
export const IdentityProfileSchema = z.object({
  profile_id: z.string().uuid(), user_id: BusinessUserIdSchema,
  status: z.enum(['passport_saved', 'document_saved', 'verified', 'empty']), created_at: z.string(), authenticated_at: z.string().nullable(),
  retention: z.literal('permanent'), document_type: IdentityDocumentTypeSchema.nullable().optional(),
  document_bound: z.boolean().optional(), face_bound: z.boolean().optional(),
  face_photo_count: z.number().int().min(0).max(4).optional(),
});
export const IdentityDocumentEnrollmentSchema = IdentityProfileSchema.extend({ document_fields: IdentityEnrollmentFieldsSchema });
export type IdentityDocumentEnrollment = z.infer<typeof IdentityDocumentEnrollmentSchema>;
// Server-to-server image retrieval; never exposed through iframe session tokens.
export const IdentityFacePhotoSchema = z.object({
  type: z.enum(['reference', 'turn_start', 'turn_peak', 'turn_return']),
  mime_type: z.enum(['image/jpeg', 'image/png']),
  timestamp: z.number().finite().nullable(),
  base64: z.string().min(1).max(14_000_000),
});
export const IdentityProfileDetailsSchema = IdentityProfileSchema.extend({
  face_photo_count: z.number().int().min(0).max(4),
  photos: z.array(IdentityFacePhotoSchema).max(4),
}).refine(value => value.face_photo_count === value.photos.length);
export type IdentityProfileDetails = z.infer<typeof IdentityProfileDetailsSchema>;

export const IdentityFacePhotosSchema = z.object({
  profile_id: z.string().uuid(), user_id: BusinessUserIdSchema,
  authenticated_at: z.string().nullable(),
  face_photo_count: z.number().int().min(0).max(4),
  photos: z.array(IdentityFacePhotoSchema).max(4),
}).refine(value => value.face_photo_count === value.photos.length);
export type IdentityFacePhotos = z.infer<typeof IdentityFacePhotosSchema>;

export const IdentitySessionInfoSchema = FaceEmbedInfoSchema.extend({
  profile_id: z.string().uuid(), user_id: BusinessUserIdSchema, mode: IdentityModeSchema,
});
export const IdentitySessionCreatedSchema = IdentitySessionInfoSchema.extend({ embed_url: z.string().url(), callback_enabled: z.boolean().optional() });
export const IdentitySessionResultSchema = IdentitySessionInfoSchema.extend({ result: FaceDemoVerificationSchema.nullable() });
export const FaceReferenceSchema = z.object({ face_embedding: z.array(z.number().finite()).length(128).nullable(), face_confidence: z.number().min(0).max(1) });
export type FaceReference = z.infer<typeof FaceReferenceSchema>;
export type IdentityMode = z.infer<typeof IdentityModeSchema>;
export type IdentityProfile = z.infer<typeof IdentityProfileSchema>;
export type IdentitySessionInfo = z.infer<typeof IdentitySessionInfoSchema>;
export type IdentitySessionResult = z.infer<typeof IdentitySessionResultSchema>;
export type IdentityEvent = { source: 'idswyft-identity'; version: 1; embed_session_id: string } & (
  | { type: 'ready' | 'expired' }
  | { type: 'result'; payload: IdentitySessionResult }
  | { type: 'error'; payload: { code: string } }
);


export const IdentityCallbackEventSchema = z.object({
  event_id: z.string().uuid(), version: z.literal(1),
  type: z.enum(['identity.face.authenticated','identity.face.verified']), occurred_at: z.string().datetime(),
  embed_session_id: z.string().uuid(), profile_id: z.string().uuid(), user_id: BusinessUserIdSchema,
  mode: IdentityModeSchema, result: FaceDemoVerificationSchema.extend({matched:z.literal(true)}),
});
export const IdentityCallbackStatusSchema = z.object({
  event_id:z.string().uuid(),embed_session_id:z.string().uuid(),
  status:z.enum(['pending','delivering','delivered','failed']),attempts:z.number().int().min(0).max(8),
  next_attempt_at:z.string().nullable(),last_http_status:z.number().int().nullable(),
  created_at:z.string(),completed_at:z.string().nullable(),failure_code:z.string().nullable().optional(),
});

const HistoryCursorSchema = z.string().regex(/^[1-9]\d{0,18}$/).refine(value => value.length < 19 || value <= '9223372036854775807');
export const IdentityHistoryListRequestSchema = IdentityUserSchema.extend({ before: HistoryCursorSchema.optional() });
export const IdentityHistoryDetailRequestSchema = IdentityUserSchema.extend({ record_id: z.string().uuid() });
const IdentityHistoryRecordSchema = z.object({
  record_id: z.string().uuid(),
  operation: z.enum(['document', 'authenticate', 'verify']),
  document_type: IdentityDocumentTypeSchema.nullable(),
  status: z.enum(['pending', 'passed', 'failed']),
  failure_code: z.string().nullable(),
  liveness_score: z.number().min(0).max(1).nullable(),
  face_distance: z.number().finite().nonnegative().nullable(),
  photo_count: z.number().int().min(1).max(4),
  created_at: z.string(),
  completed_at: z.string().nullable(),
});
export const IdentityHistoryPhotoSchema = IdentityFacePhotoSchema.extend({
  type: z.enum(['document_front', 'document_back', 'selfie', 'turn_start', 'turn_peak', 'turn_return']),
});
export const IdentityHistoryListSchema = IdentityUserSchema.extend({
  records: z.array(IdentityHistoryRecordSchema).max(20),
  next_cursor: HistoryCursorSchema.nullable(),
});
export const IdentityHistoryDetailSchema = IdentityUserSchema.extend({
  record: IdentityHistoryRecordSchema,
  photos: z.array(IdentityHistoryPhotoSchema).min(1).max(4),
}).refine(value => value.photos.length === value.record.photo_count);
export type IdentityHistoryRecord = z.infer<typeof IdentityHistoryRecordSchema>;
export type IdentityHistoryPhoto = z.infer<typeof IdentityHistoryPhotoSchema>;
export type IdentityHistoryList = z.infer<typeof IdentityHistoryListSchema>;
export type IdentityHistoryDetail = z.infer<typeof IdentityHistoryDetailSchema>;
