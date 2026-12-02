import { LivenessProvider } from '../types.js';
/**
 * EnhancedHeuristicProvider -- Multi-signal anti-spoofing liveness detection.
 *
 * Analyzes 8 independent signals from the image buffer to distinguish
 * real camera photos from screenshots, printed photos, and digital fakes.
 * Each signal produces a sub-score (0-1) that is combined via weighted average.
 *
 * Signals:
 *  1. File size heuristic -- screens/prints cluster at specific sizes
 *  2. Byte entropy -- natural photos have entropy > 7.0 bits/byte
 *  3. Pixel variance -- natural texture/lighting variance > 1000
 *  4. EXIF metadata -- real cameras embed focal length, aperture, etc.
 *  5. JPEG compression artifacts -- screen-captured photos have different DCT patterns
 *  6. Color histogram analysis -- screens show saturated, bimodal distributions
 *  7. Edge density / moire detection -- re-photographed screens produce moire
 *  8. Aspect ratio check -- camera sensors vs cropped screenshots differ
 */
export declare class EnhancedHeuristicProvider implements LivenessProvider {
    readonly name = "enhanced-heuristic";
    /** Signal weights -- sum to 1.0 */
    private readonly weights;
    assessLiveness(imageData: {
        buffer: Buffer;
        width?: number;
        height?: number;
        pixelData?: number[];
    }): Promise<number>;
    private scoreFileSize;
    private scoreEntropy;
    private scorePixelVariance;
    private scoreExifMetadata;
    private scoreJpegCompression;
    private scoreColorHistogram;
    private scoreEdgeDensity;
    private scoreAspectRatio;
    private computeByteEntropy;
    private computePixelVariance;
    private analyzeJpegQuantization;
    private countJpegMarkers;
    private detectMoirePattern;
}
