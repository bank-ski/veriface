/**
 * LLM Field Extractor -- Vision-based fallback for low-confidence OCR fields.
 *
 * When PaddleOCR heuristic extraction produces low-confidence or empty fields,
 * this module sends the document image to the developer's configured LLM provider
 * (OpenAI GPT-4o Vision, Anthropic Claude Vision, or a custom endpoint) for
 * structured extraction.
 *
 * Developers configure their own API key and provider choice in the portal.
 * The platform never stores plaintext keys -- they're AES-256-GCM encrypted at rest.
 */
import { OCRData } from '../../types/index.js';
export interface LLMProviderConfig {
    provider: 'openai' | 'anthropic' | 'custom';
    apiKey: string;
    endpointUrl?: string;
    /** Model name. Optional for openai/anthropic (each has a default below);
     *  required for custom endpoints, which reject a request without it. */
    model?: string;
}
/** Defaults used when the developer didn't pin a model. */
export declare const DEFAULT_LLM_MODELS: {
    readonly openai: "gpt-4o";
    readonly anthropic: "claude-sonnet-4-20250514";
};
export interface LLMExtractionRequest {
    imageBuffer: Buffer;
    documentType: 'drivers_license' | 'passport' | 'national_id' | string;
    fieldsNeeded: string[];
    ocrContext?: string;
    llmConfig: LLMProviderConfig;
}
export declare function extractFieldsWithLLM(req: LLMExtractionRequest): Promise<Partial<OCRData>>;
/**
 * Identify low-confidence or empty fields that need LLM fallback.
 */
export declare function findLowConfidenceFields(ocrData: OCRData): string[];
/**
 * Merge LLM results into OCR data, only overriding low-confidence fields.
 */
export declare function mergeLLMResults(ocrData: OCRData, llmResult: Partial<OCRData>): void;
