/**
 * ONNX-based Deepfake Detector
 *
 * Uses an EfficientNet-B0 binary classifier (trained on FaceForensics++)
 * to detect AI-generated or manipulated face images.
 *
 * The model expects a 224x224 face crop with ImageNet normalization.
 * Runs ~50-150ms on CPU via onnxruntime-node.
 *
 * Lazy-init singleton pattern -- model loads once on first call, reused after.
 */
import type { FaceBufferDetectionResult } from '../../types/faceRecognition.js';
export interface DeepfakeDetectionResult {
    /** Whether the face is likely real */
    isReal: boolean;
    /** Probability that the face is real (0-1) */
    realProbability: number;
    /** Probability that the face is fake/generated (0-1) */
    fakeProbability: number;
}
/** Reuse the canonical bounding box shape from face detection */
export type BoundingBox = FaceBufferDetectionResult['boundingBox'];
export declare class OnnxDeepfakeDetector {
    private session;
    private initPromise;
    private available;
    private modelPath;
    constructor(modelPath?: string);
    /**
     * Lazily initialize the ONNX runtime and load the model.
     */
    private initialize;
    /**
     * Detect whether a face crop is real or AI-generated.
     *
     * @param faceCropBuffer  Buffer containing a face-cropped image
     * @returns Detection result with real/fake probabilities
     */
    detect(faceCropBuffer: Buffer): Promise<DeepfakeDetectionResult>;
    /**
     * Extract a face crop from a full image using the detected bounding box.
     * Adds 20% margin around the face for context.
     */
    extractFaceCrop(fullImage: Buffer, bbox: BoundingBox): Promise<Buffer>;
    /**
     * Preprocess a face crop to an NCHW tensor with ImageNet normalization.
     *
     * Pipeline: resize 224x224 -> raw RGB -> normalize per-channel -> [1,3,224,224]
     */
    private preprocessToTensor;
    /** Check if the model is loaded and ready */
    isAvailable(): boolean;
}
