import { z } from 'zod';
export declare const BusinessUserIdSchema: z.ZodEffects<z.ZodString, string, string>;
export declare const IdentityUserSchema: z.ZodObject<{
    user_id: z.ZodEffects<z.ZodString, string, string>;
}, "strict", z.ZodTypeAny, {
    user_id: string;
}, {
    user_id: string;
}>;
export declare const IdentityDocumentTypeSchema: z.ZodEnum<["passport", "br_cin", "br_rg", "national_id", "cn_resident_id", "br_cnh"]>;
export type IdentityDocumentType = z.infer<typeof IdentityDocumentTypeSchema>;
export declare const normalizeIdentityDocumentNumber: (value: string) => string;
export declare const IdentityDocumentNumberSchema: z.ZodPipeline<z.ZodEffects<z.ZodString, string, string>, z.ZodString>;
export declare const IdentityIssuingCountrySchema: z.ZodPipeline<z.ZodEffects<z.ZodString, string, string>, z.ZodString>;
export declare const IdentityDocumentBindSchema: z.ZodObject<{
    user_id: z.ZodEffects<z.ZodString, string, string>;
} & {
    document_type: z.ZodEnum<["passport", "br_cin", "br_rg", "national_id", "cn_resident_id", "br_cnh"]>;
    issuing_country: z.ZodOptional<z.ZodPipeline<z.ZodEffects<z.ZodString, string, string>, z.ZodString>>;
}, "strict", z.ZodTypeAny, {
    user_id: string;
    document_type: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh";
    issuing_country?: string | undefined;
}, {
    user_id: string;
    document_type: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh";
    issuing_country?: string | undefined;
}>;
export declare const IdentityDocumentPreviewRequestSchema: z.ZodObject<{
    document_type: z.ZodEnum<["passport", "br_cin", "br_rg", "national_id", "cn_resident_id", "br_cnh"]>;
    issuing_country: z.ZodOptional<z.ZodPipeline<z.ZodEffects<z.ZodString, string, string>, z.ZodString>>;
}, "strict", z.ZodTypeAny, {
    document_type: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh";
    issuing_country?: string | undefined;
}, {
    document_type: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh";
    issuing_country?: string | undefined;
}>;
export declare const IdentityDocumentPreviewSchema: z.ZodObject<{
    full_name: z.ZodString;
    document_number: z.ZodString;
    cpf: z.ZodString;
}, "strict", z.ZodTypeAny, {
    full_name: string;
    document_number: string;
    cpf: string;
}, {
    full_name: string;
    document_number: string;
    cpf: string;
}>;
export type IdentityDocumentPreview = z.infer<typeof IdentityDocumentPreviewSchema>;
export declare const IdentityModeSchema: z.ZodEnum<["authenticate", "verify"]>;
export declare const IdentitySessionCreateSchema: z.ZodObject<{
    user_id: z.ZodEffects<z.ZodString, string, string>;
} & {
    mode: z.ZodEnum<["authenticate", "verify"]>;
    parent_origin: z.ZodString;
    callback_host: z.ZodOptional<z.ZodUnknown>;
}, "strict", z.ZodTypeAny, {
    parent_origin: string;
    user_id: string;
    mode: "authenticate" | "verify";
    callback_host?: unknown;
}, {
    parent_origin: string;
    user_id: string;
    mode: "authenticate" | "verify";
    callback_host?: unknown;
}>;
export declare const IdentityEnrollmentFieldsSchema: z.ZodObject<{
    full_name: z.ZodString;
    document_number: z.ZodPipeline<z.ZodPipeline<z.ZodEffects<z.ZodString, string, string>, z.ZodString>, z.ZodString>;
    cpf: z.ZodOptional<z.ZodString>;
}, "strict", z.ZodTypeAny, {
    full_name: string;
    document_number: string;
    cpf?: string | undefined;
}, {
    full_name: string;
    document_number: string;
    cpf?: string | undefined;
}>;
export declare const IDENTITY_ENROLLMENT_FIELDS_HEADER = "X-Identity-Include-Document-Fields";
export declare const IdentityProfileSchema: z.ZodObject<{
    profile_id: z.ZodString;
    user_id: z.ZodEffects<z.ZodString, string, string>;
    status: z.ZodEnum<["passport_saved", "document_saved", "verified", "empty"]>;
    created_at: z.ZodString;
    authenticated_at: z.ZodNullable<z.ZodString>;
    retention: z.ZodLiteral<"permanent">;
    document_type: z.ZodOptional<z.ZodNullable<z.ZodEnum<["passport", "br_cin", "br_rg", "national_id", "cn_resident_id", "br_cnh"]>>>;
    document_bound: z.ZodOptional<z.ZodBoolean>;
    face_bound: z.ZodOptional<z.ZodBoolean>;
    face_photo_count: z.ZodOptional<z.ZodNumber>;
}, "strip", z.ZodTypeAny, {
    status: "verified" | "passport_saved" | "document_saved" | "empty";
    user_id: string;
    profile_id: string;
    created_at: string;
    authenticated_at: string | null;
    retention: "permanent";
    document_type?: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null | undefined;
    document_bound?: boolean | undefined;
    face_bound?: boolean | undefined;
    face_photo_count?: number | undefined;
}, {
    status: "verified" | "passport_saved" | "document_saved" | "empty";
    user_id: string;
    profile_id: string;
    created_at: string;
    authenticated_at: string | null;
    retention: "permanent";
    document_type?: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null | undefined;
    document_bound?: boolean | undefined;
    face_bound?: boolean | undefined;
    face_photo_count?: number | undefined;
}>;
export declare const IdentityDocumentEnrollmentSchema: z.ZodObject<{
    profile_id: z.ZodString;
    user_id: z.ZodEffects<z.ZodString, string, string>;
    status: z.ZodEnum<["passport_saved", "document_saved", "verified", "empty"]>;
    created_at: z.ZodString;
    authenticated_at: z.ZodNullable<z.ZodString>;
    retention: z.ZodLiteral<"permanent">;
    document_type: z.ZodOptional<z.ZodNullable<z.ZodEnum<["passport", "br_cin", "br_rg", "national_id", "cn_resident_id", "br_cnh"]>>>;
    document_bound: z.ZodOptional<z.ZodBoolean>;
    face_bound: z.ZodOptional<z.ZodBoolean>;
    face_photo_count: z.ZodOptional<z.ZodNumber>;
} & {
    document_fields: z.ZodObject<{
        full_name: z.ZodString;
        document_number: z.ZodPipeline<z.ZodPipeline<z.ZodEffects<z.ZodString, string, string>, z.ZodString>, z.ZodString>;
        cpf: z.ZodOptional<z.ZodString>;
    }, "strict", z.ZodTypeAny, {
        full_name: string;
        document_number: string;
        cpf?: string | undefined;
    }, {
        full_name: string;
        document_number: string;
        cpf?: string | undefined;
    }>;
}, "strip", z.ZodTypeAny, {
    status: "verified" | "passport_saved" | "document_saved" | "empty";
    user_id: string;
    profile_id: string;
    created_at: string;
    authenticated_at: string | null;
    retention: "permanent";
    document_fields: {
        full_name: string;
        document_number: string;
        cpf?: string | undefined;
    };
    document_type?: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null | undefined;
    document_bound?: boolean | undefined;
    face_bound?: boolean | undefined;
    face_photo_count?: number | undefined;
}, {
    status: "verified" | "passport_saved" | "document_saved" | "empty";
    user_id: string;
    profile_id: string;
    created_at: string;
    authenticated_at: string | null;
    retention: "permanent";
    document_fields: {
        full_name: string;
        document_number: string;
        cpf?: string | undefined;
    };
    document_type?: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null | undefined;
    document_bound?: boolean | undefined;
    face_bound?: boolean | undefined;
    face_photo_count?: number | undefined;
}>;
export type IdentityDocumentEnrollment = z.infer<typeof IdentityDocumentEnrollmentSchema>;
export declare const IdentityFacePhotoSchema: z.ZodObject<{
    type: z.ZodEnum<["reference", "turn_start", "turn_peak", "turn_return"]>;
    mime_type: z.ZodEnum<["image/jpeg", "image/png"]>;
    timestamp: z.ZodNullable<z.ZodNumber>;
    base64: z.ZodString;
}, "strip", z.ZodTypeAny, {
    base64: string;
    type: "turn_start" | "turn_peak" | "turn_return" | "reference";
    timestamp: number | null;
    mime_type: "image/jpeg" | "image/png";
}, {
    base64: string;
    type: "turn_start" | "turn_peak" | "turn_return" | "reference";
    timestamp: number | null;
    mime_type: "image/jpeg" | "image/png";
}>;
export declare const IdentityProfileDetailsSchema: z.ZodEffects<z.ZodObject<{
    profile_id: z.ZodString;
    user_id: z.ZodEffects<z.ZodString, string, string>;
    status: z.ZodEnum<["passport_saved", "document_saved", "verified", "empty"]>;
    created_at: z.ZodString;
    authenticated_at: z.ZodNullable<z.ZodString>;
    retention: z.ZodLiteral<"permanent">;
    document_type: z.ZodOptional<z.ZodNullable<z.ZodEnum<["passport", "br_cin", "br_rg", "national_id", "cn_resident_id", "br_cnh"]>>>;
    document_bound: z.ZodOptional<z.ZodBoolean>;
    face_bound: z.ZodOptional<z.ZodBoolean>;
} & {
    face_photo_count: z.ZodNumber;
    photos: z.ZodArray<z.ZodObject<{
        type: z.ZodEnum<["reference", "turn_start", "turn_peak", "turn_return"]>;
        mime_type: z.ZodEnum<["image/jpeg", "image/png"]>;
        timestamp: z.ZodNullable<z.ZodNumber>;
        base64: z.ZodString;
    }, "strip", z.ZodTypeAny, {
        base64: string;
        type: "turn_start" | "turn_peak" | "turn_return" | "reference";
        timestamp: number | null;
        mime_type: "image/jpeg" | "image/png";
    }, {
        base64: string;
        type: "turn_start" | "turn_peak" | "turn_return" | "reference";
        timestamp: number | null;
        mime_type: "image/jpeg" | "image/png";
    }>, "many">;
}, "strip", z.ZodTypeAny, {
    status: "verified" | "passport_saved" | "document_saved" | "empty";
    user_id: string;
    profile_id: string;
    created_at: string;
    authenticated_at: string | null;
    retention: "permanent";
    face_photo_count: number;
    photos: {
        base64: string;
        type: "turn_start" | "turn_peak" | "turn_return" | "reference";
        timestamp: number | null;
        mime_type: "image/jpeg" | "image/png";
    }[];
    document_type?: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null | undefined;
    document_bound?: boolean | undefined;
    face_bound?: boolean | undefined;
}, {
    status: "verified" | "passport_saved" | "document_saved" | "empty";
    user_id: string;
    profile_id: string;
    created_at: string;
    authenticated_at: string | null;
    retention: "permanent";
    face_photo_count: number;
    photos: {
        base64: string;
        type: "turn_start" | "turn_peak" | "turn_return" | "reference";
        timestamp: number | null;
        mime_type: "image/jpeg" | "image/png";
    }[];
    document_type?: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null | undefined;
    document_bound?: boolean | undefined;
    face_bound?: boolean | undefined;
}>, {
    status: "verified" | "passport_saved" | "document_saved" | "empty";
    user_id: string;
    profile_id: string;
    created_at: string;
    authenticated_at: string | null;
    retention: "permanent";
    face_photo_count: number;
    photos: {
        base64: string;
        type: "turn_start" | "turn_peak" | "turn_return" | "reference";
        timestamp: number | null;
        mime_type: "image/jpeg" | "image/png";
    }[];
    document_type?: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null | undefined;
    document_bound?: boolean | undefined;
    face_bound?: boolean | undefined;
}, {
    status: "verified" | "passport_saved" | "document_saved" | "empty";
    user_id: string;
    profile_id: string;
    created_at: string;
    authenticated_at: string | null;
    retention: "permanent";
    face_photo_count: number;
    photos: {
        base64: string;
        type: "turn_start" | "turn_peak" | "turn_return" | "reference";
        timestamp: number | null;
        mime_type: "image/jpeg" | "image/png";
    }[];
    document_type?: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null | undefined;
    document_bound?: boolean | undefined;
    face_bound?: boolean | undefined;
}>;
export type IdentityProfileDetails = z.infer<typeof IdentityProfileDetailsSchema>;
export declare const IdentityFacePhotosSchema: z.ZodEffects<z.ZodObject<{
    profile_id: z.ZodString;
    user_id: z.ZodEffects<z.ZodString, string, string>;
    authenticated_at: z.ZodNullable<z.ZodString>;
    face_photo_count: z.ZodNumber;
    photos: z.ZodArray<z.ZodObject<{
        type: z.ZodEnum<["reference", "turn_start", "turn_peak", "turn_return"]>;
        mime_type: z.ZodEnum<["image/jpeg", "image/png"]>;
        timestamp: z.ZodNullable<z.ZodNumber>;
        base64: z.ZodString;
    }, "strip", z.ZodTypeAny, {
        base64: string;
        type: "turn_start" | "turn_peak" | "turn_return" | "reference";
        timestamp: number | null;
        mime_type: "image/jpeg" | "image/png";
    }, {
        base64: string;
        type: "turn_start" | "turn_peak" | "turn_return" | "reference";
        timestamp: number | null;
        mime_type: "image/jpeg" | "image/png";
    }>, "many">;
}, "strip", z.ZodTypeAny, {
    user_id: string;
    profile_id: string;
    authenticated_at: string | null;
    face_photo_count: number;
    photos: {
        base64: string;
        type: "turn_start" | "turn_peak" | "turn_return" | "reference";
        timestamp: number | null;
        mime_type: "image/jpeg" | "image/png";
    }[];
}, {
    user_id: string;
    profile_id: string;
    authenticated_at: string | null;
    face_photo_count: number;
    photos: {
        base64: string;
        type: "turn_start" | "turn_peak" | "turn_return" | "reference";
        timestamp: number | null;
        mime_type: "image/jpeg" | "image/png";
    }[];
}>, {
    user_id: string;
    profile_id: string;
    authenticated_at: string | null;
    face_photo_count: number;
    photos: {
        base64: string;
        type: "turn_start" | "turn_peak" | "turn_return" | "reference";
        timestamp: number | null;
        mime_type: "image/jpeg" | "image/png";
    }[];
}, {
    user_id: string;
    profile_id: string;
    authenticated_at: string | null;
    face_photo_count: number;
    photos: {
        base64: string;
        type: "turn_start" | "turn_peak" | "turn_return" | "reference";
        timestamp: number | null;
        mime_type: "image/jpeg" | "image/png";
    }[];
}>;
export type IdentityFacePhotos = z.infer<typeof IdentityFacePhotosSchema>;
export declare const IdentitySessionInfoSchema: z.ZodObject<{
    embed_session_id: z.ZodString;
    parent_origin: z.ZodString;
    expires_at: z.ZodString;
} & {
    profile_id: z.ZodString;
    user_id: z.ZodEffects<z.ZodString, string, string>;
    mode: z.ZodEnum<["authenticate", "verify"]>;
}, "strip", z.ZodTypeAny, {
    expires_at: string;
    parent_origin: string;
    embed_session_id: string;
    user_id: string;
    mode: "authenticate" | "verify";
    profile_id: string;
}, {
    expires_at: string;
    parent_origin: string;
    embed_session_id: string;
    user_id: string;
    mode: "authenticate" | "verify";
    profile_id: string;
}>;
export declare const IdentitySessionCreatedSchema: z.ZodObject<{
    embed_session_id: z.ZodString;
    parent_origin: z.ZodString;
    expires_at: z.ZodString;
} & {
    profile_id: z.ZodString;
    user_id: z.ZodEffects<z.ZodString, string, string>;
    mode: z.ZodEnum<["authenticate", "verify"]>;
} & {
    embed_url: z.ZodString;
    callback_enabled: z.ZodOptional<z.ZodBoolean>;
}, "strip", z.ZodTypeAny, {
    expires_at: string;
    parent_origin: string;
    embed_session_id: string;
    embed_url: string;
    user_id: string;
    mode: "authenticate" | "verify";
    profile_id: string;
    callback_enabled?: boolean | undefined;
}, {
    expires_at: string;
    parent_origin: string;
    embed_session_id: string;
    embed_url: string;
    user_id: string;
    mode: "authenticate" | "verify";
    profile_id: string;
    callback_enabled?: boolean | undefined;
}>;
export declare const IdentitySessionResultSchema: z.ZodObject<{
    embed_session_id: z.ZodString;
    parent_origin: z.ZodString;
    expires_at: z.ZodString;
} & {
    profile_id: z.ZodString;
    user_id: z.ZodEffects<z.ZodString, string, string>;
    mode: z.ZodEnum<["authenticate", "verify"]>;
} & {
    result: z.ZodNullable<z.ZodObject<{
        matched: z.ZodBoolean;
        failure_code: z.ZodOptional<z.ZodEnum<["IDENTITY_CALLBACK_FAILED", "IDENTITY_DOCUMENT_FACE_MISMATCH", "IDENTITY_CAPTURE_FACE_INCONSISTENT"]>>;
        expires_at: z.ZodString;
        liveness: z.ZodObject<{
            passed: z.ZodBoolean;
            score: z.ZodNumber;
        }, "strip", z.ZodTypeAny, {
            score: number;
            passed: boolean;
        }, {
            score: number;
            passed: boolean;
        }>;
        face_match: z.ZodNullable<z.ZodObject<{
            similarity_score: z.ZodNumber;
            passed: z.ZodBoolean;
            threshold_used: z.ZodNumber;
            comparison_metric: z.ZodOptional<z.ZodLiteral<"euclidean_and_cosine">>;
            euclidean_distance: z.ZodOptional<z.ZodNumber>;
            distance_threshold_used: z.ZodOptional<z.ZodNumber>;
            failure_reason: z.ZodOptional<z.ZodEnum<["INVALID_DESCRIPTOR", "INVALID_THRESHOLD", "DISTANCE_EXCEEDED", "SIMILARITY_BELOW_THRESHOLD"]>>;
            skipped_reason: z.ZodOptional<z.ZodString>;
        }, "strip", z.ZodTypeAny, {
            passed: boolean;
            similarity_score: number;
            threshold_used: number;
            comparison_metric?: "euclidean_and_cosine" | undefined;
            euclidean_distance?: number | undefined;
            distance_threshold_used?: number | undefined;
            failure_reason?: "INVALID_DESCRIPTOR" | "INVALID_THRESHOLD" | "DISTANCE_EXCEEDED" | "SIMILARITY_BELOW_THRESHOLD" | undefined;
            skipped_reason?: string | undefined;
        }, {
            passed: boolean;
            similarity_score: number;
            threshold_used: number;
            comparison_metric?: "euclidean_and_cosine" | undefined;
            euclidean_distance?: number | undefined;
            distance_threshold_used?: number | undefined;
            failure_reason?: "INVALID_DESCRIPTOR" | "INVALID_THRESHOLD" | "DISTANCE_EXCEEDED" | "SIMILARITY_BELOW_THRESHOLD" | undefined;
            skipped_reason?: string | undefined;
        }>>;
    }, "strip", z.ZodTypeAny, {
        expires_at: string;
        matched: boolean;
        liveness: {
            score: number;
            passed: boolean;
        };
        face_match: {
            passed: boolean;
            similarity_score: number;
            threshold_used: number;
            comparison_metric?: "euclidean_and_cosine" | undefined;
            euclidean_distance?: number | undefined;
            distance_threshold_used?: number | undefined;
            failure_reason?: "INVALID_DESCRIPTOR" | "INVALID_THRESHOLD" | "DISTANCE_EXCEEDED" | "SIMILARITY_BELOW_THRESHOLD" | undefined;
            skipped_reason?: string | undefined;
        } | null;
        failure_code?: "IDENTITY_CALLBACK_FAILED" | "IDENTITY_DOCUMENT_FACE_MISMATCH" | "IDENTITY_CAPTURE_FACE_INCONSISTENT" | undefined;
    }, {
        expires_at: string;
        matched: boolean;
        liveness: {
            score: number;
            passed: boolean;
        };
        face_match: {
            passed: boolean;
            similarity_score: number;
            threshold_used: number;
            comparison_metric?: "euclidean_and_cosine" | undefined;
            euclidean_distance?: number | undefined;
            distance_threshold_used?: number | undefined;
            failure_reason?: "INVALID_DESCRIPTOR" | "INVALID_THRESHOLD" | "DISTANCE_EXCEEDED" | "SIMILARITY_BELOW_THRESHOLD" | undefined;
            skipped_reason?: string | undefined;
        } | null;
        failure_code?: "IDENTITY_CALLBACK_FAILED" | "IDENTITY_DOCUMENT_FACE_MISMATCH" | "IDENTITY_CAPTURE_FACE_INCONSISTENT" | undefined;
    }>>;
}, "strip", z.ZodTypeAny, {
    expires_at: string;
    parent_origin: string;
    embed_session_id: string;
    result: {
        expires_at: string;
        matched: boolean;
        liveness: {
            score: number;
            passed: boolean;
        };
        face_match: {
            passed: boolean;
            similarity_score: number;
            threshold_used: number;
            comparison_metric?: "euclidean_and_cosine" | undefined;
            euclidean_distance?: number | undefined;
            distance_threshold_used?: number | undefined;
            failure_reason?: "INVALID_DESCRIPTOR" | "INVALID_THRESHOLD" | "DISTANCE_EXCEEDED" | "SIMILARITY_BELOW_THRESHOLD" | undefined;
            skipped_reason?: string | undefined;
        } | null;
        failure_code?: "IDENTITY_CALLBACK_FAILED" | "IDENTITY_DOCUMENT_FACE_MISMATCH" | "IDENTITY_CAPTURE_FACE_INCONSISTENT" | undefined;
    } | null;
    user_id: string;
    mode: "authenticate" | "verify";
    profile_id: string;
}, {
    expires_at: string;
    parent_origin: string;
    embed_session_id: string;
    result: {
        expires_at: string;
        matched: boolean;
        liveness: {
            score: number;
            passed: boolean;
        };
        face_match: {
            passed: boolean;
            similarity_score: number;
            threshold_used: number;
            comparison_metric?: "euclidean_and_cosine" | undefined;
            euclidean_distance?: number | undefined;
            distance_threshold_used?: number | undefined;
            failure_reason?: "INVALID_DESCRIPTOR" | "INVALID_THRESHOLD" | "DISTANCE_EXCEEDED" | "SIMILARITY_BELOW_THRESHOLD" | undefined;
            skipped_reason?: string | undefined;
        } | null;
        failure_code?: "IDENTITY_CALLBACK_FAILED" | "IDENTITY_DOCUMENT_FACE_MISMATCH" | "IDENTITY_CAPTURE_FACE_INCONSISTENT" | undefined;
    } | null;
    user_id: string;
    mode: "authenticate" | "verify";
    profile_id: string;
}>;
export declare const FaceReferenceSchema: z.ZodObject<{
    face_embedding: z.ZodNullable<z.ZodArray<z.ZodNumber, "many">>;
    face_confidence: z.ZodNumber;
}, "strip", z.ZodTypeAny, {
    face_embedding: number[] | null;
    face_confidence: number;
}, {
    face_embedding: number[] | null;
    face_confidence: number;
}>;
export type FaceReference = z.infer<typeof FaceReferenceSchema>;
export type IdentityMode = z.infer<typeof IdentityModeSchema>;
export type IdentityProfile = z.infer<typeof IdentityProfileSchema>;
export type IdentitySessionInfo = z.infer<typeof IdentitySessionInfoSchema>;
export type IdentitySessionResult = z.infer<typeof IdentitySessionResultSchema>;
export type IdentityEvent = {
    source: 'idswyft-identity';
    version: 1;
    embed_session_id: string;
} & ({
    type: 'ready' | 'expired';
} | {
    type: 'result';
    payload: IdentitySessionResult;
} | {
    type: 'error';
    payload: {
        code: string;
    };
});
export declare const IdentityCallbackEventSchema: z.ZodObject<{
    event_id: z.ZodString;
    version: z.ZodLiteral<1>;
    type: z.ZodEnum<["identity.face.authenticated", "identity.face.verified"]>;
    occurred_at: z.ZodString;
    embed_session_id: z.ZodString;
    profile_id: z.ZodString;
    user_id: z.ZodEffects<z.ZodString, string, string>;
    mode: z.ZodEnum<["authenticate", "verify"]>;
    result: z.ZodObject<{
        failure_code: z.ZodOptional<z.ZodEnum<["IDENTITY_CALLBACK_FAILED", "IDENTITY_DOCUMENT_FACE_MISMATCH", "IDENTITY_CAPTURE_FACE_INCONSISTENT"]>>;
        expires_at: z.ZodString;
        liveness: z.ZodObject<{
            passed: z.ZodBoolean;
            score: z.ZodNumber;
        }, "strip", z.ZodTypeAny, {
            score: number;
            passed: boolean;
        }, {
            score: number;
            passed: boolean;
        }>;
        face_match: z.ZodNullable<z.ZodObject<{
            similarity_score: z.ZodNumber;
            passed: z.ZodBoolean;
            threshold_used: z.ZodNumber;
            comparison_metric: z.ZodOptional<z.ZodLiteral<"euclidean_and_cosine">>;
            euclidean_distance: z.ZodOptional<z.ZodNumber>;
            distance_threshold_used: z.ZodOptional<z.ZodNumber>;
            failure_reason: z.ZodOptional<z.ZodEnum<["INVALID_DESCRIPTOR", "INVALID_THRESHOLD", "DISTANCE_EXCEEDED", "SIMILARITY_BELOW_THRESHOLD"]>>;
            skipped_reason: z.ZodOptional<z.ZodString>;
        }, "strip", z.ZodTypeAny, {
            passed: boolean;
            similarity_score: number;
            threshold_used: number;
            comparison_metric?: "euclidean_and_cosine" | undefined;
            euclidean_distance?: number | undefined;
            distance_threshold_used?: number | undefined;
            failure_reason?: "INVALID_DESCRIPTOR" | "INVALID_THRESHOLD" | "DISTANCE_EXCEEDED" | "SIMILARITY_BELOW_THRESHOLD" | undefined;
            skipped_reason?: string | undefined;
        }, {
            passed: boolean;
            similarity_score: number;
            threshold_used: number;
            comparison_metric?: "euclidean_and_cosine" | undefined;
            euclidean_distance?: number | undefined;
            distance_threshold_used?: number | undefined;
            failure_reason?: "INVALID_DESCRIPTOR" | "INVALID_THRESHOLD" | "DISTANCE_EXCEEDED" | "SIMILARITY_BELOW_THRESHOLD" | undefined;
            skipped_reason?: string | undefined;
        }>>;
    } & {
        matched: z.ZodLiteral<true>;
    }, "strip", z.ZodTypeAny, {
        expires_at: string;
        matched: true;
        liveness: {
            score: number;
            passed: boolean;
        };
        face_match: {
            passed: boolean;
            similarity_score: number;
            threshold_used: number;
            comparison_metric?: "euclidean_and_cosine" | undefined;
            euclidean_distance?: number | undefined;
            distance_threshold_used?: number | undefined;
            failure_reason?: "INVALID_DESCRIPTOR" | "INVALID_THRESHOLD" | "DISTANCE_EXCEEDED" | "SIMILARITY_BELOW_THRESHOLD" | undefined;
            skipped_reason?: string | undefined;
        } | null;
        failure_code?: "IDENTITY_CALLBACK_FAILED" | "IDENTITY_DOCUMENT_FACE_MISMATCH" | "IDENTITY_CAPTURE_FACE_INCONSISTENT" | undefined;
    }, {
        expires_at: string;
        matched: true;
        liveness: {
            score: number;
            passed: boolean;
        };
        face_match: {
            passed: boolean;
            similarity_score: number;
            threshold_used: number;
            comparison_metric?: "euclidean_and_cosine" | undefined;
            euclidean_distance?: number | undefined;
            distance_threshold_used?: number | undefined;
            failure_reason?: "INVALID_DESCRIPTOR" | "INVALID_THRESHOLD" | "DISTANCE_EXCEEDED" | "SIMILARITY_BELOW_THRESHOLD" | undefined;
            skipped_reason?: string | undefined;
        } | null;
        failure_code?: "IDENTITY_CALLBACK_FAILED" | "IDENTITY_DOCUMENT_FACE_MISMATCH" | "IDENTITY_CAPTURE_FACE_INCONSISTENT" | undefined;
    }>;
}, "strip", z.ZodTypeAny, {
    type: "identity.face.authenticated" | "identity.face.verified";
    embed_session_id: string;
    result: {
        expires_at: string;
        matched: true;
        liveness: {
            score: number;
            passed: boolean;
        };
        face_match: {
            passed: boolean;
            similarity_score: number;
            threshold_used: number;
            comparison_metric?: "euclidean_and_cosine" | undefined;
            euclidean_distance?: number | undefined;
            distance_threshold_used?: number | undefined;
            failure_reason?: "INVALID_DESCRIPTOR" | "INVALID_THRESHOLD" | "DISTANCE_EXCEEDED" | "SIMILARITY_BELOW_THRESHOLD" | undefined;
            skipped_reason?: string | undefined;
        } | null;
        failure_code?: "IDENTITY_CALLBACK_FAILED" | "IDENTITY_DOCUMENT_FACE_MISMATCH" | "IDENTITY_CAPTURE_FACE_INCONSISTENT" | undefined;
    };
    user_id: string;
    mode: "authenticate" | "verify";
    profile_id: string;
    event_id: string;
    version: 1;
    occurred_at: string;
}, {
    type: "identity.face.authenticated" | "identity.face.verified";
    embed_session_id: string;
    result: {
        expires_at: string;
        matched: true;
        liveness: {
            score: number;
            passed: boolean;
        };
        face_match: {
            passed: boolean;
            similarity_score: number;
            threshold_used: number;
            comparison_metric?: "euclidean_and_cosine" | undefined;
            euclidean_distance?: number | undefined;
            distance_threshold_used?: number | undefined;
            failure_reason?: "INVALID_DESCRIPTOR" | "INVALID_THRESHOLD" | "DISTANCE_EXCEEDED" | "SIMILARITY_BELOW_THRESHOLD" | undefined;
            skipped_reason?: string | undefined;
        } | null;
        failure_code?: "IDENTITY_CALLBACK_FAILED" | "IDENTITY_DOCUMENT_FACE_MISMATCH" | "IDENTITY_CAPTURE_FACE_INCONSISTENT" | undefined;
    };
    user_id: string;
    mode: "authenticate" | "verify";
    profile_id: string;
    event_id: string;
    version: 1;
    occurred_at: string;
}>;
export declare const IdentityCallbackStatusSchema: z.ZodObject<{
    event_id: z.ZodString;
    embed_session_id: z.ZodString;
    status: z.ZodEnum<["pending", "delivering", "delivered", "failed"]>;
    attempts: z.ZodNumber;
    next_attempt_at: z.ZodNullable<z.ZodString>;
    last_http_status: z.ZodNullable<z.ZodNumber>;
    created_at: z.ZodString;
    completed_at: z.ZodNullable<z.ZodString>;
    failure_code: z.ZodOptional<z.ZodNullable<z.ZodString>>;
}, "strip", z.ZodTypeAny, {
    status: "failed" | "pending" | "delivering" | "delivered";
    embed_session_id: string;
    created_at: string;
    event_id: string;
    attempts: number;
    next_attempt_at: string | null;
    last_http_status: number | null;
    completed_at: string | null;
    failure_code?: string | null | undefined;
}, {
    status: "failed" | "pending" | "delivering" | "delivered";
    embed_session_id: string;
    created_at: string;
    event_id: string;
    attempts: number;
    next_attempt_at: string | null;
    last_http_status: number | null;
    completed_at: string | null;
    failure_code?: string | null | undefined;
}>;
export declare const IdentityHistoryListRequestSchema: z.ZodObject<{
    user_id: z.ZodEffects<z.ZodString, string, string>;
} & {
    before: z.ZodOptional<z.ZodEffects<z.ZodString, string, string>>;
}, "strict", z.ZodTypeAny, {
    user_id: string;
    before?: string | undefined;
}, {
    user_id: string;
    before?: string | undefined;
}>;
export declare const IdentityHistoryDetailRequestSchema: z.ZodObject<{
    user_id: z.ZodEffects<z.ZodString, string, string>;
} & {
    record_id: z.ZodString;
}, "strict", z.ZodTypeAny, {
    user_id: string;
    record_id: string;
}, {
    user_id: string;
    record_id: string;
}>;
declare const IdentityHistoryRecordSchema: z.ZodObject<{
    record_id: z.ZodString;
    operation: z.ZodEnum<["document", "authenticate", "verify"]>;
    document_type: z.ZodNullable<z.ZodEnum<["passport", "br_cin", "br_rg", "national_id", "cn_resident_id", "br_cnh"]>>;
    status: z.ZodEnum<["pending", "passed", "failed"]>;
    failure_code: z.ZodNullable<z.ZodString>;
    liveness_score: z.ZodNullable<z.ZodNumber>;
    face_distance: z.ZodNullable<z.ZodNumber>;
    photo_count: z.ZodNumber;
    created_at: z.ZodString;
    completed_at: z.ZodNullable<z.ZodString>;
}, "strip", z.ZodTypeAny, {
    status: "failed" | "passed" | "pending";
    liveness_score: number | null;
    failure_code: string | null;
    document_type: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null;
    created_at: string;
    completed_at: string | null;
    record_id: string;
    operation: "authenticate" | "verify" | "document";
    face_distance: number | null;
    photo_count: number;
}, {
    status: "failed" | "passed" | "pending";
    liveness_score: number | null;
    failure_code: string | null;
    document_type: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null;
    created_at: string;
    completed_at: string | null;
    record_id: string;
    operation: "authenticate" | "verify" | "document";
    face_distance: number | null;
    photo_count: number;
}>;
export declare const IdentityHistoryPhotoSchema: z.ZodObject<{
    mime_type: z.ZodEnum<["image/jpeg", "image/png"]>;
    timestamp: z.ZodNullable<z.ZodNumber>;
    base64: z.ZodString;
} & {
    type: z.ZodEnum<["document_front", "document_back", "selfie", "turn_start", "turn_peak", "turn_return"]>;
}, "strip", z.ZodTypeAny, {
    base64: string;
    type: "turn_start" | "turn_peak" | "turn_return" | "document_front" | "document_back" | "selfie";
    timestamp: number | null;
    mime_type: "image/jpeg" | "image/png";
}, {
    base64: string;
    type: "turn_start" | "turn_peak" | "turn_return" | "document_front" | "document_back" | "selfie";
    timestamp: number | null;
    mime_type: "image/jpeg" | "image/png";
}>;
export declare const IdentityHistoryListSchema: z.ZodObject<{
    user_id: z.ZodEffects<z.ZodString, string, string>;
} & {
    records: z.ZodArray<z.ZodObject<{
        record_id: z.ZodString;
        operation: z.ZodEnum<["document", "authenticate", "verify"]>;
        document_type: z.ZodNullable<z.ZodEnum<["passport", "br_cin", "br_rg", "national_id", "cn_resident_id", "br_cnh"]>>;
        status: z.ZodEnum<["pending", "passed", "failed"]>;
        failure_code: z.ZodNullable<z.ZodString>;
        liveness_score: z.ZodNullable<z.ZodNumber>;
        face_distance: z.ZodNullable<z.ZodNumber>;
        photo_count: z.ZodNumber;
        created_at: z.ZodString;
        completed_at: z.ZodNullable<z.ZodString>;
    }, "strip", z.ZodTypeAny, {
        status: "failed" | "passed" | "pending";
        liveness_score: number | null;
        failure_code: string | null;
        document_type: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null;
        created_at: string;
        completed_at: string | null;
        record_id: string;
        operation: "authenticate" | "verify" | "document";
        face_distance: number | null;
        photo_count: number;
    }, {
        status: "failed" | "passed" | "pending";
        liveness_score: number | null;
        failure_code: string | null;
        document_type: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null;
        created_at: string;
        completed_at: string | null;
        record_id: string;
        operation: "authenticate" | "verify" | "document";
        face_distance: number | null;
        photo_count: number;
    }>, "many">;
    next_cursor: z.ZodNullable<z.ZodEffects<z.ZodString, string, string>>;
}, "strict", z.ZodTypeAny, {
    user_id: string;
    records: {
        status: "failed" | "passed" | "pending";
        liveness_score: number | null;
        failure_code: string | null;
        document_type: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null;
        created_at: string;
        completed_at: string | null;
        record_id: string;
        operation: "authenticate" | "verify" | "document";
        face_distance: number | null;
        photo_count: number;
    }[];
    next_cursor: string | null;
}, {
    user_id: string;
    records: {
        status: "failed" | "passed" | "pending";
        liveness_score: number | null;
        failure_code: string | null;
        document_type: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null;
        created_at: string;
        completed_at: string | null;
        record_id: string;
        operation: "authenticate" | "verify" | "document";
        face_distance: number | null;
        photo_count: number;
    }[];
    next_cursor: string | null;
}>;
export declare const IdentityHistoryDetailSchema: z.ZodEffects<z.ZodObject<{
    user_id: z.ZodEffects<z.ZodString, string, string>;
} & {
    record: z.ZodObject<{
        record_id: z.ZodString;
        operation: z.ZodEnum<["document", "authenticate", "verify"]>;
        document_type: z.ZodNullable<z.ZodEnum<["passport", "br_cin", "br_rg", "national_id", "cn_resident_id", "br_cnh"]>>;
        status: z.ZodEnum<["pending", "passed", "failed"]>;
        failure_code: z.ZodNullable<z.ZodString>;
        liveness_score: z.ZodNullable<z.ZodNumber>;
        face_distance: z.ZodNullable<z.ZodNumber>;
        photo_count: z.ZodNumber;
        created_at: z.ZodString;
        completed_at: z.ZodNullable<z.ZodString>;
    }, "strip", z.ZodTypeAny, {
        status: "failed" | "passed" | "pending";
        liveness_score: number | null;
        failure_code: string | null;
        document_type: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null;
        created_at: string;
        completed_at: string | null;
        record_id: string;
        operation: "authenticate" | "verify" | "document";
        face_distance: number | null;
        photo_count: number;
    }, {
        status: "failed" | "passed" | "pending";
        liveness_score: number | null;
        failure_code: string | null;
        document_type: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null;
        created_at: string;
        completed_at: string | null;
        record_id: string;
        operation: "authenticate" | "verify" | "document";
        face_distance: number | null;
        photo_count: number;
    }>;
    photos: z.ZodArray<z.ZodObject<{
        mime_type: z.ZodEnum<["image/jpeg", "image/png"]>;
        timestamp: z.ZodNullable<z.ZodNumber>;
        base64: z.ZodString;
    } & {
        type: z.ZodEnum<["document_front", "document_back", "selfie", "turn_start", "turn_peak", "turn_return"]>;
    }, "strip", z.ZodTypeAny, {
        base64: string;
        type: "turn_start" | "turn_peak" | "turn_return" | "document_front" | "document_back" | "selfie";
        timestamp: number | null;
        mime_type: "image/jpeg" | "image/png";
    }, {
        base64: string;
        type: "turn_start" | "turn_peak" | "turn_return" | "document_front" | "document_back" | "selfie";
        timestamp: number | null;
        mime_type: "image/jpeg" | "image/png";
    }>, "many">;
}, "strict", z.ZodTypeAny, {
    user_id: string;
    photos: {
        base64: string;
        type: "turn_start" | "turn_peak" | "turn_return" | "document_front" | "document_back" | "selfie";
        timestamp: number | null;
        mime_type: "image/jpeg" | "image/png";
    }[];
    record: {
        status: "failed" | "passed" | "pending";
        liveness_score: number | null;
        failure_code: string | null;
        document_type: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null;
        created_at: string;
        completed_at: string | null;
        record_id: string;
        operation: "authenticate" | "verify" | "document";
        face_distance: number | null;
        photo_count: number;
    };
}, {
    user_id: string;
    photos: {
        base64: string;
        type: "turn_start" | "turn_peak" | "turn_return" | "document_front" | "document_back" | "selfie";
        timestamp: number | null;
        mime_type: "image/jpeg" | "image/png";
    }[];
    record: {
        status: "failed" | "passed" | "pending";
        liveness_score: number | null;
        failure_code: string | null;
        document_type: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null;
        created_at: string;
        completed_at: string | null;
        record_id: string;
        operation: "authenticate" | "verify" | "document";
        face_distance: number | null;
        photo_count: number;
    };
}>, {
    user_id: string;
    photos: {
        base64: string;
        type: "turn_start" | "turn_peak" | "turn_return" | "document_front" | "document_back" | "selfie";
        timestamp: number | null;
        mime_type: "image/jpeg" | "image/png";
    }[];
    record: {
        status: "failed" | "passed" | "pending";
        liveness_score: number | null;
        failure_code: string | null;
        document_type: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null;
        created_at: string;
        completed_at: string | null;
        record_id: string;
        operation: "authenticate" | "verify" | "document";
        face_distance: number | null;
        photo_count: number;
    };
}, {
    user_id: string;
    photos: {
        base64: string;
        type: "turn_start" | "turn_peak" | "turn_return" | "document_front" | "document_back" | "selfie";
        timestamp: number | null;
        mime_type: "image/jpeg" | "image/png";
    }[];
    record: {
        status: "failed" | "passed" | "pending";
        liveness_score: number | null;
        failure_code: string | null;
        document_type: "national_id" | "passport" | "br_cin" | "br_rg" | "cn_resident_id" | "br_cnh" | null;
        created_at: string;
        completed_at: string | null;
        record_id: string;
        operation: "authenticate" | "verify" | "document";
        face_distance: number | null;
        photo_count: number;
    };
}>;
export type IdentityHistoryRecord = z.infer<typeof IdentityHistoryRecordSchema>;
export type IdentityHistoryPhoto = z.infer<typeof IdentityHistoryPhotoSchema>;
export type IdentityHistoryList = z.infer<typeof IdentityHistoryListSchema>;
export type IdentityHistoryDetail = z.infer<typeof IdentityHistoryDetailSchema>;
export {};
