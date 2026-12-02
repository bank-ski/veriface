/**
 * Deepfake Detection Factory
 *
 * Provides a singleton OnnxDeepfakeDetector instance.
 * Uses lazy initialization -- the model only loads on first use.
 */
import { OnnxDeepfakeDetector } from './OnnxDeepfakeDetector.js';
export type { DeepfakeDetectionResult, BoundingBox } from './OnnxDeepfakeDetector.js';
/**
 * Get the singleton deepfake detector instance.
 * The model is lazily loaded on first `detect()` call.
 */
export declare function createDeepfakeDetector(): OnnxDeepfakeDetector;
