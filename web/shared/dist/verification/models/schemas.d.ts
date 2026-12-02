import { z } from 'zod';
export declare const RejectionReason: {
    readonly FRONT_OCR_FAILED: "FRONT_OCR_FAILED";
    readonly FRONT_LOW_CONFIDENCE: "FRONT_LOW_CONFIDENCE";
    readonly BACK_BARCODE_NOT_FOUND: "BACK_BARCODE_NOT_FOUND";
    readonly BACK_MRZ_CHECKSUM_FAILED: "BACK_MRZ_CHECKSUM_FAILED";
    readonly BACK_MRZ_BARCODE_MISMATCH: "BACK_MRZ_BARCODE_MISMATCH";
    readonly CROSS_VALIDATION_FAILED: "CROSS_VALIDATION_FAILED";
    readonly DOCUMENT_EXPIRED: "DOCUMENT_EXPIRED";
    readonly LIVENESS_FAILED: "LIVENESS_FAILED";
    readonly FACE_NOT_DETECTED: "FACE_NOT_DETECTED";
    readonly FACE_MATCH_FAILED: "FACE_MATCH_FAILED";
    readonly AML_MATCH_FOUND: "AML_MATCH_FOUND";
    readonly AML_POTENTIAL_MATCH: "AML_POTENTIAL_MATCH";
    readonly DOCUMENT_TAMPERED: "DOCUMENT_TAMPERED";
    readonly DEEPFAKE_DETECTED: "DEEPFAKE_DETECTED";
    readonly VOICE_MATCH_FAILED: "VOICE_MATCH_FAILED";
    readonly VOICE_CHALLENGE_FAILED: "VOICE_CHALLENGE_FAILED";
};
export type RejectionReasonType = typeof RejectionReason[keyof typeof RejectionReason];
export declare const VerificationStatus: {
    readonly AWAITING_FRONT: "AWAITING_FRONT";
    readonly FRONT_PROCESSING: "FRONT_PROCESSING";
    readonly AWAITING_BACK: "AWAITING_BACK";
    readonly BACK_PROCESSING: "BACK_PROCESSING";
    readonly CROSS_VALIDATING: "CROSS_VALIDATING";
    readonly AWAITING_LIVE: "AWAITING_LIVE";
    readonly LIVE_PROCESSING: "LIVE_PROCESSING";
    readonly FACE_MATCHING: "FACE_MATCHING";
    readonly AWAITING_VOICE: "AWAITING_VOICE";
    readonly VOICE_MATCHING: "VOICE_MATCHING";
    readonly COMPLETE: "COMPLETE";
    readonly HARD_REJECTED: "HARD_REJECTED";
};
export type VerificationStatusType = typeof VerificationStatus[keyof typeof VerificationStatus];
export declare const FrontExtractionResultSchema: z.ZodObject<{
    ocr: z.ZodObject<{
        full_name: z.ZodString;
        date_of_birth: z.ZodString;
        id_number: z.ZodString;
        expiry_date: z.ZodString;
        nationality: z.ZodOptional<z.ZodString>;
        issuing_country: z.ZodOptional<z.ZodString>;
    }, "passthrough", z.ZodTypeAny, z.objectOutputType<{
        full_name: z.ZodString;
        date_of_birth: z.ZodString;
        id_number: z.ZodString;
        expiry_date: z.ZodString;
        nationality: z.ZodOptional<z.ZodString>;
        issuing_country: z.ZodOptional<z.ZodString>;
    }, z.ZodTypeAny, "passthrough">, z.objectInputType<{
        full_name: z.ZodString;
        date_of_birth: z.ZodString;
        id_number: z.ZodString;
        expiry_date: z.ZodString;
        nationality: z.ZodOptional<z.ZodString>;
        issuing_country: z.ZodOptional<z.ZodString>;
    }, z.ZodTypeAny, "passthrough">>;
    face_embedding: z.ZodNullable<z.ZodArray<z.ZodNumber, "many">>;
    face_confidence: z.ZodNumber;
    ocr_confidence: z.ZodNumber;
    mrz_from_front: z.ZodNullable<z.ZodArray<z.ZodString, "many">>;
    authenticity: z.ZodOptional<z.ZodObject<{
        score: z.ZodNumber;
        flags: z.ZodArray<z.ZodString, "many">;
        isAuthentic: z.ZodBoolean;
        ganScore: z.ZodOptional<z.ZodNumber>;
        zoneScore: z.ZodOptional<z.ZodNumber>;
        faceAreaRatio: z.ZodOptional<z.ZodNumber>;
    }, "strip", z.ZodTypeAny, {
        score: number;
        flags: string[];
        isAuthentic: boolean;
        ganScore?: number | undefined;
        zoneScore?: number | undefined;
        faceAreaRatio?: number | undefined;
    }, {
        score: number;
        flags: string[];
        isAuthentic: boolean;
        ganScore?: number | undefined;
        zoneScore?: number | undefined;
        faceAreaRatio?: number | undefined;
    }>>;
    face_age: z.ZodOptional<z.ZodNumber>;
    face_gender: z.ZodOptional<z.ZodString>;
}, "strip", z.ZodTypeAny, {
    face_embedding: number[] | null;
    ocr: {
        full_name: string;
        date_of_birth: string;
        id_number: string;
        expiry_date: string;
        nationality?: string | undefined;
        issuing_country?: string | undefined;
    } & {
        [k: string]: unknown;
    };
    face_confidence: number;
    ocr_confidence: number;
    mrz_from_front: string[] | null;
    authenticity?: {
        score: number;
        flags: string[];
        isAuthentic: boolean;
        ganScore?: number | undefined;
        zoneScore?: number | undefined;
        faceAreaRatio?: number | undefined;
    } | undefined;
    face_age?: number | undefined;
    face_gender?: string | undefined;
}, {
    face_embedding: number[] | null;
    ocr: {
        full_name: string;
        date_of_birth: string;
        id_number: string;
        expiry_date: string;
        nationality?: string | undefined;
        issuing_country?: string | undefined;
    } & {
        [k: string]: unknown;
    };
    face_confidence: number;
    ocr_confidence: number;
    mrz_from_front: string[] | null;
    authenticity?: {
        score: number;
        flags: string[];
        isAuthentic: boolean;
        ganScore?: number | undefined;
        zoneScore?: number | undefined;
        faceAreaRatio?: number | undefined;
    } | undefined;
    face_age?: number | undefined;
    face_gender?: string | undefined;
}>;
export type FrontExtractionResult = z.infer<typeof FrontExtractionResultSchema>;
export declare const BackExtractionResultSchema: z.ZodObject<{
    qr_payload: z.ZodNullable<z.ZodObject<{
        first_name: z.ZodOptional<z.ZodString>;
        last_name: z.ZodOptional<z.ZodString>;
        full_name: z.ZodOptional<z.ZodString>;
        date_of_birth: z.ZodOptional<z.ZodString>;
        id_number: z.ZodOptional<z.ZodString>;
        expiry_date: z.ZodOptional<z.ZodString>;
        nationality: z.ZodOptional<z.ZodString>;
    }, "passthrough", z.ZodTypeAny, z.objectOutputType<{
        first_name: z.ZodOptional<z.ZodString>;
        last_name: z.ZodOptional<z.ZodString>;
        full_name: z.ZodOptional<z.ZodString>;
        date_of_birth: z.ZodOptional<z.ZodString>;
        id_number: z.ZodOptional<z.ZodString>;
        expiry_date: z.ZodOptional<z.ZodString>;
        nationality: z.ZodOptional<z.ZodString>;
    }, z.ZodTypeAny, "passthrough">, z.objectInputType<{
        first_name: z.ZodOptional<z.ZodString>;
        last_name: z.ZodOptional<z.ZodString>;
        full_name: z.ZodOptional<z.ZodString>;
        date_of_birth: z.ZodOptional<z.ZodString>;
        id_number: z.ZodOptional<z.ZodString>;
        expiry_date: z.ZodOptional<z.ZodString>;
        nationality: z.ZodOptional<z.ZodString>;
    }, z.ZodTypeAny, "passthrough">>>;
    mrz_result: z.ZodNullable<z.ZodObject<{
        raw_lines: z.ZodArray<z.ZodString, "many">;
        fields: z.ZodOptional<z.ZodRecord<z.ZodString, z.ZodString>>;
        checksums_valid: z.ZodBoolean;
    }, "passthrough", z.ZodTypeAny, z.objectOutputType<{
        raw_lines: z.ZodArray<z.ZodString, "many">;
        fields: z.ZodOptional<z.ZodRecord<z.ZodString, z.ZodString>>;
        checksums_valid: z.ZodBoolean;
    }, z.ZodTypeAny, "passthrough">, z.objectInputType<{
        raw_lines: z.ZodArray<z.ZodString, "many">;
        fields: z.ZodOptional<z.ZodRecord<z.ZodString, z.ZodString>>;
        checksums_valid: z.ZodBoolean;
    }, z.ZodTypeAny, "passthrough">>>;
    barcode_format: z.ZodNullable<z.ZodEnum<["PDF417", "QR_CODE", "DATA_MATRIX", "CODE_128", "MRZ_TD1", "MRZ_TD2", "MRZ_TD3"]>>;
    raw_barcode_data: z.ZodNullable<z.ZodString>;
}, "strip", z.ZodTypeAny, {
    qr_payload: z.objectOutputType<{
        first_name: z.ZodOptional<z.ZodString>;
        last_name: z.ZodOptional<z.ZodString>;
        full_name: z.ZodOptional<z.ZodString>;
        date_of_birth: z.ZodOptional<z.ZodString>;
        id_number: z.ZodOptional<z.ZodString>;
        expiry_date: z.ZodOptional<z.ZodString>;
        nationality: z.ZodOptional<z.ZodString>;
    }, z.ZodTypeAny, "passthrough"> | null;
    mrz_result: z.objectOutputType<{
        raw_lines: z.ZodArray<z.ZodString, "many">;
        fields: z.ZodOptional<z.ZodRecord<z.ZodString, z.ZodString>>;
        checksums_valid: z.ZodBoolean;
    }, z.ZodTypeAny, "passthrough"> | null;
    barcode_format: "PDF417" | "QR_CODE" | "DATA_MATRIX" | "CODE_128" | "MRZ_TD1" | "MRZ_TD2" | "MRZ_TD3" | null;
    raw_barcode_data: string | null;
}, {
    qr_payload: z.objectInputType<{
        first_name: z.ZodOptional<z.ZodString>;
        last_name: z.ZodOptional<z.ZodString>;
        full_name: z.ZodOptional<z.ZodString>;
        date_of_birth: z.ZodOptional<z.ZodString>;
        id_number: z.ZodOptional<z.ZodString>;
        expiry_date: z.ZodOptional<z.ZodString>;
        nationality: z.ZodOptional<z.ZodString>;
    }, z.ZodTypeAny, "passthrough"> | null;
    mrz_result: z.objectInputType<{
        raw_lines: z.ZodArray<z.ZodString, "many">;
        fields: z.ZodOptional<z.ZodRecord<z.ZodString, z.ZodString>>;
        checksums_valid: z.ZodBoolean;
    }, z.ZodTypeAny, "passthrough"> | null;
    barcode_format: "PDF417" | "QR_CODE" | "DATA_MATRIX" | "CODE_128" | "MRZ_TD1" | "MRZ_TD2" | "MRZ_TD3" | null;
    raw_barcode_data: string | null;
}>;
export type BackExtractionResult = z.infer<typeof BackExtractionResultSchema>;
export declare const CrossValidationResultSchema: z.ZodObject<{
    overall_score: z.ZodNumber;
    field_scores: z.ZodRecord<z.ZodString, z.ZodObject<{
        score: z.ZodNumber;
        passed: z.ZodBoolean;
        weight: z.ZodNumber;
    }, "strip", z.ZodTypeAny, {
        weight: number;
        score: number;
        passed: boolean;
    }, {
        weight: number;
        score: number;
        passed: boolean;
    }>>;
    has_critical_failure: z.ZodBoolean;
    document_expired: z.ZodBoolean;
    verdict: z.ZodEnum<["PASS", "REVIEW", "REJECT"]>;
    dl_format_validation: z.ZodOptional<z.ZodObject<{
        valid: z.ZodBoolean;
        verdict: z.ZodEnum<["PASS", "FAIL", "REVIEW", "SKIP"]>;
        matched_pattern: z.ZodNullable<z.ZodString>;
        issuing_state: z.ZodNullable<z.ZodString>;
        detail: z.ZodString;
    }, "strip", z.ZodTypeAny, {
        valid: boolean;
        verdict: "PASS" | "FAIL" | "REVIEW" | "SKIP";
        matched_pattern: string | null;
        issuing_state: string | null;
        detail: string;
    }, {
        valid: boolean;
        verdict: "PASS" | "FAIL" | "REVIEW" | "SKIP";
        matched_pattern: string | null;
        issuing_state: string | null;
        detail: string;
    }>>;
    address_validation: z.ZodOptional<z.ZodObject<{
        score: z.ZodNumber;
        verdict: z.ZodEnum<["PASS", "REVIEW", "FAIL"]>;
        front_address: z.ZodString;
        back_address: z.ZodString;
    }, "strip", z.ZodTypeAny, {
        score: number;
        verdict: "PASS" | "FAIL" | "REVIEW";
        front_address: string;
        back_address: string;
    }, {
        score: number;
        verdict: "PASS" | "FAIL" | "REVIEW";
        front_address: string;
        back_address: string;
    }>>;
}, "strip", z.ZodTypeAny, {
    verdict: "PASS" | "REVIEW" | "REJECT";
    overall_score: number;
    field_scores: Record<string, {
        weight: number;
        score: number;
        passed: boolean;
    }>;
    has_critical_failure: boolean;
    document_expired: boolean;
    dl_format_validation?: {
        valid: boolean;
        verdict: "PASS" | "FAIL" | "REVIEW" | "SKIP";
        matched_pattern: string | null;
        issuing_state: string | null;
        detail: string;
    } | undefined;
    address_validation?: {
        score: number;
        verdict: "PASS" | "FAIL" | "REVIEW";
        front_address: string;
        back_address: string;
    } | undefined;
}, {
    verdict: "PASS" | "REVIEW" | "REJECT";
    overall_score: number;
    field_scores: Record<string, {
        weight: number;
        score: number;
        passed: boolean;
    }>;
    has_critical_failure: boolean;
    document_expired: boolean;
    dl_format_validation?: {
        valid: boolean;
        verdict: "PASS" | "FAIL" | "REVIEW" | "SKIP";
        matched_pattern: string | null;
        issuing_state: string | null;
        detail: string;
    } | undefined;
    address_validation?: {
        score: number;
        verdict: "PASS" | "FAIL" | "REVIEW";
        front_address: string;
        back_address: string;
    } | undefined;
}>;
export type CrossValidationResult = z.infer<typeof CrossValidationResultSchema>;
export declare const LiveCaptureResultSchema: z.ZodObject<{
    face_embedding: z.ZodNullable<z.ZodArray<z.ZodNumber, "many">>;
    face_confidence: z.ZodNumber;
    liveness_passed: z.ZodBoolean;
    liveness_score: z.ZodNumber;
    /** Explicit active challenge outcome; absent on older engines. Never inferred from passive fallback. */
    active_liveness_passed: z.ZodOptional<z.ZodBoolean>;
    head_turn_peak_frame_indices: z.ZodOptional<z.ZodArray<z.ZodNumber, "many">>;
    deepfake_check: z.ZodOptional<z.ZodObject<{
        isReal: z.ZodBoolean;
        realProbability: z.ZodNumber;
        fakeProbability: z.ZodNumber;
    }, "strip", z.ZodTypeAny, {
        isReal: boolean;
        realProbability: number;
        fakeProbability: number;
    }, {
        isReal: boolean;
        realProbability: number;
        fakeProbability: number;
    }>>;
    face_age: z.ZodOptional<z.ZodNumber>;
    face_gender: z.ZodOptional<z.ZodString>;
}, "strip", z.ZodTypeAny, {
    face_embedding: number[] | null;
    face_confidence: number;
    liveness_passed: boolean;
    liveness_score: number;
    face_age?: number | undefined;
    face_gender?: string | undefined;
    active_liveness_passed?: boolean | undefined;
    head_turn_peak_frame_indices?: number[] | undefined;
    deepfake_check?: {
        isReal: boolean;
        realProbability: number;
        fakeProbability: number;
    } | undefined;
}, {
    face_embedding: number[] | null;
    face_confidence: number;
    liveness_passed: boolean;
    liveness_score: number;
    face_age?: number | undefined;
    face_gender?: string | undefined;
    active_liveness_passed?: boolean | undefined;
    head_turn_peak_frame_indices?: number[] | undefined;
    deepfake_check?: {
        isReal: boolean;
        realProbability: number;
        fakeProbability: number;
    } | undefined;
}>;
export type LiveCaptureResult = z.infer<typeof LiveCaptureResultSchema>;
export declare const FaceMatchResultSchema: z.ZodObject<{
    similarity_score: z.ZodNumber;
    passed: z.ZodBoolean;
    threshold_used: z.ZodNumber;
    /** Optional for compatibility with saved results from before the distance guard. */
    comparison_metric: z.ZodOptional<z.ZodLiteral<"euclidean_and_cosine">>;
    euclidean_distance: z.ZodOptional<z.ZodNumber>;
    distance_threshold_used: z.ZodOptional<z.ZodNumber>;
    failure_reason: z.ZodOptional<z.ZodEnum<["INVALID_DESCRIPTOR", "INVALID_THRESHOLD", "DISTANCE_EXCEEDED", "SIMILARITY_BELOW_THRESHOLD"]>>;
    /** Set when face match could not be performed (missing embedding). */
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
}>;
export type FaceMatchResult = z.infer<typeof FaceMatchResultSchema>;
export declare const VoiceMatchResultSchema: z.ZodObject<{
    similarity_score: z.ZodNumber;
    passed: z.ZodBoolean;
    threshold_used: z.ZodNumber;
    challenge_verified: z.ZodBoolean;
    challenge_digits: z.ZodString;
    /** Set when voice match could not be performed (e.g., first verification — enrollment only). */
    skipped_reason: z.ZodOptional<z.ZodString>;
}, "strip", z.ZodTypeAny, {
    passed: boolean;
    similarity_score: number;
    threshold_used: number;
    challenge_verified: boolean;
    challenge_digits: string;
    skipped_reason?: string | undefined;
}, {
    passed: boolean;
    similarity_score: number;
    threshold_used: number;
    challenge_verified: boolean;
    challenge_digits: string;
    skipped_reason?: string | undefined;
}>;
export type VoiceMatchResult = z.infer<typeof VoiceMatchResultSchema>;
export declare const GateResultSchema: z.ZodObject<{
    passed: z.ZodBoolean;
    rejection_reason: z.ZodNullable<z.ZodEnum<["FRONT_OCR_FAILED", "FRONT_LOW_CONFIDENCE", "BACK_BARCODE_NOT_FOUND", "BACK_MRZ_CHECKSUM_FAILED", "BACK_MRZ_BARCODE_MISMATCH", "CROSS_VALIDATION_FAILED", "DOCUMENT_EXPIRED", "LIVENESS_FAILED", "FACE_NOT_DETECTED", "FACE_MATCH_FAILED", "AML_MATCH_FOUND", "AML_POTENTIAL_MATCH", "DOCUMENT_TAMPERED", "DEEPFAKE_DETECTED", "VOICE_MATCH_FAILED", "VOICE_CHALLENGE_FAILED"]>>;
    rejection_detail: z.ZodNullable<z.ZodString>;
    user_message: z.ZodNullable<z.ZodString>;
}, "strip", z.ZodTypeAny, {
    passed: boolean;
    rejection_reason: "FRONT_OCR_FAILED" | "FRONT_LOW_CONFIDENCE" | "BACK_BARCODE_NOT_FOUND" | "BACK_MRZ_CHECKSUM_FAILED" | "BACK_MRZ_BARCODE_MISMATCH" | "CROSS_VALIDATION_FAILED" | "DOCUMENT_EXPIRED" | "LIVENESS_FAILED" | "FACE_NOT_DETECTED" | "FACE_MATCH_FAILED" | "AML_MATCH_FOUND" | "AML_POTENTIAL_MATCH" | "DOCUMENT_TAMPERED" | "DEEPFAKE_DETECTED" | "VOICE_MATCH_FAILED" | "VOICE_CHALLENGE_FAILED" | null;
    rejection_detail: string | null;
    user_message: string | null;
}, {
    passed: boolean;
    rejection_reason: "FRONT_OCR_FAILED" | "FRONT_LOW_CONFIDENCE" | "BACK_BARCODE_NOT_FOUND" | "BACK_MRZ_CHECKSUM_FAILED" | "BACK_MRZ_BARCODE_MISMATCH" | "CROSS_VALIDATION_FAILED" | "DOCUMENT_EXPIRED" | "LIVENESS_FAILED" | "FACE_NOT_DETECTED" | "FACE_MATCH_FAILED" | "AML_MATCH_FOUND" | "AML_POTENTIAL_MATCH" | "DOCUMENT_TAMPERED" | "DEEPFAKE_DETECTED" | "VOICE_MATCH_FAILED" | "VOICE_CHALLENGE_FAILED" | null;
    rejection_detail: string | null;
    user_message: string | null;
}>;
export type GateResult = z.infer<typeof GateResultSchema>;
export interface AMLScreeningSessionResult {
    risk_level: 'clear' | 'potential_match' | 'confirmed_match';
    match_found: boolean;
    match_count: number;
    matches: Array<{
        listed_name: string;
        list_source: string;
        score: number;
        match_type: string;
    }>;
    lists_checked: string[];
    screened_name: string;
    screened_dob: string | null;
    screened_at: string;
}
export type VerificationMode = 'full' | 'document_only' | 'identity' | 'liveness_only' | 'age_only';
export interface FlowConfig {
    preset: VerificationMode;
    requiresBack: boolean;
    requiresLiveness: boolean;
    requiresFaceMatch: boolean;
    totalSteps: number;
    /** Step to transition to after Gate 1 passes */
    afterFront: VerificationStatusType;
    /** Step to transition to after Gate 3 passes (crossval) — only if requiresBack */
    afterCrossVal: VerificationStatusType;
}
export declare const FLOW_PRESETS: Record<VerificationMode, FlowConfig>;
/**
 * Passports are single-sided — skip back document + cross-validation.
 * Returns a new FlowConfig with requiresBack=false and afterFront pointing
 * to the next step after cross-validation (AWAITING_LIVE or COMPLETE).
 */
export declare function applyPassportOverride(flow: FlowConfig, detectedDocType?: string): FlowConfig;
export interface AgeEstimationResult {
    document_face_age: number | null;
    live_face_age: number | null;
    declared_age: number | null;
    age_discrepancy: number | null;
}
export type VelocityFlag = 'rapid_ip_reuse' | 'high_user_frequency' | 'bot_like_timing' | 'burst_activity';
export interface VelocityAnalysisResult {
    ip_verifications_1h: number;
    ip_verifications_24h: number;
    user_verifications_24h: number;
    avg_step_duration_ms: number | null;
    fastest_step_ms: number | null;
    flags: VelocityFlag[];
    score: number;
}
export type GeoRiskFlag = 'country_mismatch' | 'tor_exit_node' | 'datacenter_ip' | 'high_risk_country';
export interface GeoAnalysisResult {
    ip_country: string | null;
    ip_region: string | null;
    ip_city: string | null;
    document_country: string | null;
    is_tor: boolean;
    is_datacenter: boolean;
    flags: GeoRiskFlag[];
    score: number;
    geoip_data_version?: string | null;
}
export interface SessionState {
    session_id: string;
    current_step: VerificationStatusType;
    issuing_country: string | null;
    rejection_reason: RejectionReasonType | null;
    rejection_detail: string | null;
    front_extraction: FrontExtractionResult | null;
    back_extraction: BackExtractionResult | null;
    cross_validation: CrossValidationResult | null;
    face_match: FaceMatchResult | null;
    liveness: {
        passed: boolean;
        score: number;
    } | null;
    deepfake_check: {
        isReal: boolean;
        realProbability: number;
        fakeProbability: number;
    } | null;
    aml_screening: AMLScreeningSessionResult | null;
    age_estimation: AgeEstimationResult | null;
    velocity_analysis: VelocityAnalysisResult | null;
    geo_analysis: GeoAnalysisResult | null;
    voice_match: VoiceMatchResult | null;
    created_at: string;
    updated_at: string;
    completed_at: string | null;
}
