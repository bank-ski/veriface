/**
 * US State Driver's License Number Format Registry
 *
 * Comprehensive map of all 50 states + DC DL number formats.
 * Sources: NTSI, AAMVA, state DMV sites, usdl-regex (GitHub).
 *
 * Shared between OCR extraction (PaddleOCRProvider) and
 * cross-validation (dlNumberValidator).
 */
export declare const STATE_DL_FORMATS: Record<string, {
    regex: RegExp;
    description: string;
}>;
