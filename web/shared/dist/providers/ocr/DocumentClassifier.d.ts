/**
 * Document Auto-Classification
 *
 * Pure function that classifies a document type from raw OCR text.
 * Uses MRZ patterns, keyword matching, and field-pattern heuristics.
 * No external dependencies — deterministic and fully auditable.
 */
export interface ClassificationResult {
    type: 'passport' | 'drivers_license' | 'national_id';
    confidence: number;
    signals: string[];
}
/**
 * Classify document type from raw OCR text.
 *
 * Priority order:
 * 1. MRZ detection (highest confidence)
 * 2. Keyword matching
 * 3. Field-pattern matching (AAMVA codes, DL tokens)
 * 4. Default fallback to drivers_license
 */
export declare function classifyDocument(rawText: string): ClassificationResult;
