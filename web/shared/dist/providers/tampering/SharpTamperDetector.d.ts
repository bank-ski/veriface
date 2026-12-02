import type { FrequencyAnalysisResult } from './FrequencyAnalyzer.js';
export interface TamperDetectionDetails {
    ela: {
        diff: number;
        flagged: boolean;
    };
    entropy: {
        value: number;
        flagged: boolean;
    };
    exif: {
        present: boolean;
        flagged: boolean;
    };
    frequency: FrequencyAnalysisResult | null;
    colorAnomaly: {
        score: number;
        anomalies: string[];
    } | null;
    doubleCompression: {
        detected: boolean;
        regionVariance: number;
    } | null;
}
export interface TamperDetectionResult {
    /** 0 = likely tampered, 1 = likely authentic */
    score: number;
    flags: string[];
    isAuthentic: boolean;
    /** Detailed per-check results for admin visibility */
    details?: TamperDetectionDetails;
}
/**
 * Document authenticity checks using Sharp (libvips) + pure-JS FFT.
 *
 * 6 checks performed:
 *  1. ELA (Error Level Analysis) -- re-encodes at 85% and measures mean pixel diff
 *  2. Low entropy -- solid-colour regions suggest digital text replacement
 *  3. EXIF presence -- missing EXIF on JPEG is a weak tamper signal
 *  4. Color histogram anomaly -- printed/digital copies have abnormal channel stats
 *  5. Enhanced double compression -- inconsistent ELA across image regions
 *  6. Frequency/GAN analysis -- spectral analysis for AI-generated artifacts
 *
 * Penalty weights (rebalanced for 6 signals):
 *   ELA: -0.25 | Entropy: -0.15 | EXIF: -0.08 | Color: -0.15 | DblComp: -0.20 | FFT: -0.25
 */
export declare class SharpTamperDetector {
    private frequencyAnalyzer;
    analyze(imageBuffer: Buffer): Promise<TamperDetectionResult>;
    /**
     * Detect abnormal color channel statistics.
     *
     * Printed/scanned copies: abnormal uniformity (stdev < 20 per channel)
     * Digital copies: decorrelated RGB channels (stdev ratios far from 1.0)
     */
    private analyzeColorHistogram;
    /**
     * Detect localized editing by comparing ELA at two quality levels.
     *
     * Uniformly compressed images show consistent ELA across regions.
     * Edited images show different ELA patterns in tampered vs. original regions.
     *
     * Method: split image into a 4x4 grid, compute per-region ELA at 85% and 50%
     * quality, then measure the variance of per-region ELA diffs. High variance =
     * inconsistent compression history = localized editing.
     */
    private detectDoubleCompression;
    /**
     * Run spectral analysis on grayscale version of the image.
     * Delegates to FrequencyAnalyzer for the heavy FFT math.
     */
    private runFrequencyAnalysis;
}
