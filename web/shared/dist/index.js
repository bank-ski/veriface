// Logger
export { logger, configureSharedLogger } from './utils/logger.js';
// Encryption
export { encryptSecret, decryptSecret, maskApiKey } from './utils/encryption.js';
// Sentry scrubbing — used by both backend and engine instrument.ts
export { scrubSentryEvent, redactPII, scrubText, PII_FIELDS } from './utils/sentryScrub.js';
export { FaceDemoSessionSchema, FaceDemoVerificationSchema, FaceDemoSessionIdSchema } from './verification/models/faceDemo.js';
// Liveness
export { EnhancedHeuristicProvider } from './providers/liveness/EnhancedHeuristicProvider.js';
export { verifyHeadTurnLiveness } from './providers/liveness/HeadTurnVerifier.js';
export { createLivenessProvider } from './providers/liveness/index.js';
// Tampering
export { SharpTamperDetector } from './providers/tampering/SharpTamperDetector.js';
export { FrequencyAnalyzer } from './providers/tampering/FrequencyAnalyzer.js';
export { DocumentZoneValidator, DOCUMENT_LAYOUTS } from './providers/tampering/DocumentZoneValidator.js';
// Deepfake
export { OnnxDeepfakeDetector } from './providers/deepfake/OnnxDeepfakeDetector.js';
export { createDeepfakeDetector } from './providers/deepfake/index.js';
// OCR — Document classification
export { classifyDocument } from './providers/ocr/DocumentClassifier.js';
// OCR
export { STATE_DL_FORMATS } from './providers/ocr/dlFormats.js';
export { INTERNATIONAL_ID_FORMATS, INTERNATIONAL_HEADER_NOISE, GENERIC_EU_FORMATS, getCountryFormat, getGenericEUFormat, validateIdNumber, } from './providers/ocr/internationalIdFormats.js';
export { decodeUkDlNumber, applyUkDlCrossCheck, findUkDlNumber, normalizeUkDlNumber, isLikelyUkDl, findDatesInText, UK_DL_NUMBER_RE } from './providers/ocr/ukDlNumber.js';
export { extractFieldsWithLLM, findLowConfidenceFields, mergeLLMResults, } from './providers/ocr/LLMFieldExtractor.js';
export { OpenAIProvider } from './providers/ocr/OpenAIProvider.js';
// Verification models
export { RejectionReason, VerificationStatus, FrontExtractionResultSchema, BackExtractionResultSchema, CrossValidationResultSchema, LiveCaptureResultSchema, FaceMatchResultSchema, VoiceMatchResultSchema, GateResultSchema, FLOW_PRESETS, applyPassportOverride, } from './verification/models/schemas.js';
export { HeadTurnLivenessMetadataSchema, AnalysisFrameSchema } from './verification/models/headTurnLivenessSchema.js';
export { FaceEmbedCreateSchema, FaceEmbedInfoSchema, FaceEmbedCreatedSchema, FaceEmbedResultSchema } from './verification/models/faceDemo.js';
export * from "./verification/models/identityProfile.js";
export { extractBrazilIdentitySide, extractBrazilDriverLicenseSide, findBrazilIdentityTitle, conflictsWithBrazilDocumentType, mergeBrazilRgBackOcr, validateBrazilIdentity, validateBrazilDriverLicense, validCPF, BrazilIdentityError, repairOcrNameDigits } from './verification/models/brazilIdentity.js';
