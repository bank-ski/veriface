import { z } from 'zod';
export declare const FaceDemoSessionSchema: z.ZodObject<{
    enrollment_id: z.ZodString;
    expires_at: z.ZodString;
    liveness_score: z.ZodNumber;
}, "strip", z.ZodTypeAny, {
    liveness_score: number;
    enrollment_id: string;
    expires_at: string;
}, {
    liveness_score: number;
    enrollment_id: string;
    expires_at: string;
}>;
export declare const FaceDemoVerificationSchema: z.ZodObject<{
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
}>;
export declare const FaceDemoSessionIdSchema: z.ZodObject<{
    enrollment_id: z.ZodString;
}, "strip", z.ZodTypeAny, {
    enrollment_id: string;
}, {
    enrollment_id: string;
}>;
export type FaceDemoSession = z.infer<typeof FaceDemoSessionSchema>;
export type FaceDemoVerification = z.infer<typeof FaceDemoVerificationSchema>;
export declare const FaceEmbedCreateSchema: z.ZodObject<{
    parent_origin: z.ZodString;
}, "strip", z.ZodTypeAny, {
    parent_origin: string;
}, {
    parent_origin: string;
}>;
export declare const FaceEmbedInfoSchema: z.ZodObject<{
    embed_session_id: z.ZodString;
    parent_origin: z.ZodString;
    expires_at: z.ZodString;
}, "strip", z.ZodTypeAny, {
    expires_at: string;
    parent_origin: string;
    embed_session_id: string;
}, {
    expires_at: string;
    parent_origin: string;
    embed_session_id: string;
}>;
export declare const FaceEmbedCreatedSchema: z.ZodObject<{
    embed_session_id: z.ZodString;
    parent_origin: z.ZodString;
    expires_at: z.ZodString;
} & {
    embed_url: z.ZodString;
}, "strip", z.ZodTypeAny, {
    expires_at: string;
    parent_origin: string;
    embed_session_id: string;
    embed_url: string;
}, {
    expires_at: string;
    parent_origin: string;
    embed_session_id: string;
    embed_url: string;
}>;
export declare const FaceEmbedResultSchema: z.ZodObject<{
    embed_session_id: z.ZodString;
    parent_origin: z.ZodString;
    expires_at: z.ZodString;
} & {
    enrollment_id: z.ZodNullable<z.ZodString>;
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
    enrollment_id: string | null;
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
}, {
    enrollment_id: string | null;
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
}>;
export type FaceEmbedInfo = z.infer<typeof FaceEmbedInfoSchema>;
export type FaceEmbedEvent = {
    source: 'idswyft-face';
    version: 1;
    embed_session_id: string;
} & ({
    type: 'ready' | 'cleared' | 'expired';
} | {
    type: 'enrolled';
    payload: FaceDemoSession;
} | {
    type: 'verified';
    payload: FaceDemoVerification;
} | {
    type: 'error';
    payload: {
        code: string;
    };
});
