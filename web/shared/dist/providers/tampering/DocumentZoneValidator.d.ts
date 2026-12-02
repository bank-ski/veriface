/**
 * Document Zone Validator
 *
 * Validates that detected elements (face, text, MRZ) appear in expected
 * spatial zones for each document type. Uses normalized coordinates (0-1)
 * so validation is resolution-independent.
 *
 * Supported layouts:
 *   - US Driver's License (AAMVA standard)
 *   - Passport (ICAO 9303 TD3 -- universal)
 *   - National ID (ICAO TD1 -- generic)
 *
 * Zone definitions use generous margins to accommodate scanning angles,
 * cropping variations, and country-specific layout differences.
 */
import type { FaceBufferDetectionResult } from '../../types/faceRecognition.js';
/** Reuse the canonical bounding box shape from face detection */
export type BoundingBox = FaceBufferDetectionResult['boundingBox'];
/** A rectangular zone defined in normalized (0-1) coordinates */
interface NormalizedZone {
    /** Zone label for reporting */
    name: string;
    /** Left edge (0-1) */
    x: number;
    /** Top edge (0-1) */
    y: number;
    /** Width (0-1) */
    w: number;
    /** Height (0-1) */
    h: number;
}
interface DocumentLayout {
    /** Document type identifier */
    type: string;
    /** Expected photo zone -- where the face should appear */
    photoZone: NormalizedZone;
    /** Minimum face area as fraction of document area (prevents tiny/fake faces) */
    minFaceAreaRatio: number;
    /** Maximum face area as fraction of document area (prevents full-image face) */
    maxFaceAreaRatio: number;
}
export interface ZoneValidationResult {
    /** Number of zone constraints checked */
    zonesChecked: number;
    /** Number of constraints that passed */
    zonesPassed: number;
    /** Specific violations found */
    violations: string[];
    /** Overall score (0-1) */
    score: number;
}
/**
 * Document layout definitions.
 *
 * US Driver's License: photo on left side (~left 35%, vertically centered).
 * Passport (ICAO TD3): photo in upper-left quadrant.
 * National ID (TD1): photo typically left side, similar to DL.
 *
 * Zones use generous margins (+/-10-15%) to handle:
 * - Different US state DL layouts
 * - Camera angle variation
 * - Post-crop alignment shifts
 */
export declare const DOCUMENT_LAYOUTS: Record<string, DocumentLayout>;
export declare class DocumentZoneValidator {
    /**
     * Validate detected face position against expected document layout.
     *
     * @param faceBBox       Pixel-coordinate bounding box from face detection
     * @param imageWidth     Full image width in pixels
     * @param imageHeight    Full image height in pixels
     * @param documentType   Document type key (drivers_license, passport, national_id)
     * @param country        ISO 3166-1 alpha-2 country code (for future per-country layouts)
     */
    validate(faceBBox: BoundingBox, imageWidth: number, imageHeight: number, documentType: string, country?: string): ZoneValidationResult;
}
export {};
