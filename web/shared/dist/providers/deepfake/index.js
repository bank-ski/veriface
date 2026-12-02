/**
 * Deepfake Detection Factory
 *
 * Provides a singleton OnnxDeepfakeDetector instance.
 * Uses lazy initialization -- the model only loads on first use.
 */
import { OnnxDeepfakeDetector } from './OnnxDeepfakeDetector.js';
let instance = null;
/**
 * Get the singleton deepfake detector instance.
 * The model is lazily loaded on first `detect()` call.
 */
export function createDeepfakeDetector() {
    if (!instance) {
        instance = new OnnxDeepfakeDetector();
    }
    return instance;
}
