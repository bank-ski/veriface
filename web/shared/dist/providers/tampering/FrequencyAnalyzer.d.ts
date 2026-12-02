/**
 * Pure-JS 2D FFT for GAN/AI-generated document artifact detection.
 *
 * GANs produce characteristic spectral fingerprints: periodic peaks from
 * upsampling layers (checkerboard artifacts) and abnormal high-frequency
 * energy ratios from neural-network texture synthesis.
 *
 * Uses radix-2 Cooley-Tukey FFT -- O(N log N) per row/column.
 * Operates on grayscale pixels only; center-crops to max 1024x1024.
 */
export interface FrequencyAnalysisResult {
    /** 0 = likely AI-generated, 1 = likely real photo */
    ganScore: number;
    /** Ratio of high-frequency energy to total energy */
    spectralEnergyRatio: number;
    /** Detected anomaly types */
    spectralAnomalies: string[];
}
export declare class FrequencyAnalyzer {
    /** Max dimension (power of 2) -- keeps inference under ~100ms */
    private static readonly MAX_DIM;
    /**
     * Analyze grayscale pixel buffer for GAN artifacts.
     * @param grayscalePixels  Raw 8-bit grayscale pixel data
     * @param width            Image width in pixels
     * @param height           Image height in pixels
     */
    analyze(grayscalePixels: Buffer, width: number, height: number): Promise<FrequencyAnalysisResult>;
    /**
     * In-place iterative radix-2 FFT. Length MUST be a power of 2.
     * Operates on interleaved real/imaginary Float64Arrays.
     */
    private fft1d;
    private fft2d;
    /**
     * Shift zero-frequency component to center of spectrum.
     * Standard for spectral visualization and radial analysis.
     */
    private fftShift;
    /**
     * Compute ratio of high-frequency energy to total energy.
     * Real photos: ~0.15-0.40. GAN images: often >0.45 or <0.10.
     */
    private computeSpectralEnergyRatio;
    /**
     * Detect spectral anomalies indicative of synthetic generation:
     * - PERIODIC_PEAKS: Regular spikes from GAN upsampling checkerboard
     * - HIGH_FREQ_EXCESS: Too much high-frequency energy (neural texture)
     * - LOW_FREQ_DEFICIT: Unnaturally low mid-frequency content
     * - SPECTRAL_SYMMETRY: Unnatural 4-fold symmetry from convolutional layers
     */
    private detectSpectralAnomalies;
    /**
     * Center-crop image to a square of size `n` and convert to Float64.
     */
    private centerCropToSquare;
    /** Next power of 2 >= n */
    static nextPow2(n: number): number;
}
