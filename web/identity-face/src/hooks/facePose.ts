import { detectAllFaces, nets, tf, TinyFaceDetectorOptions } from '@vladmandic/face-api';
import detectorManifest from '@vladmandic/face-api/model/tiny_face_detector_model-weights_manifest.json';
import detectorWeights from '@vladmandic/face-api/model/tiny_face_detector_model.bin?url';
import landmarksManifest from '@vladmandic/face-api/model/face_landmark_68_model-weights_manifest.json';
import landmarksWeights from '@vladmandic/face-api/model/face_landmark_68_model.bin?url';
import type { FacePose } from './turnCapture';

type WeightSpecs = Parameters<typeof tf.io.decodeWeights>[1];

let loading: Promise<void> | undefined;
export function loadFacePoseModels(): Promise<void> {
  loading ??= (async () => {
    // The bundled TFJS runtime exposes ready(), which is omitted by its typings.
    await (tf as typeof tf & { ready(): Promise<void> }).ready();
    const load = async (url: string, manifest: { weights: unknown }[], net: typeof nets.tinyFaceDetector | typeof nets.faceLandmark68Net) => {
      if (net.isLoaded) return;
      const response = await fetch(url);
      if (!response.ok) throw new Error('Could not load face pose weights');
      const weights = tf.io.decodeWeights(await response.arrayBuffer(), manifest[0].weights as WeightSpecs);
      net.loadFromWeightMap(weights);
    };
    await Promise.all([
      load(detectorWeights, detectorManifest, nets.tinyFaceDetector),
      load(landmarksWeights, landmarksManifest, nets.faceLandmark68Net),
    ]);
  })().catch(error => {
    loading = undefined;
    throw error;
  });
  return loading;
}

const detector = new TinyFaceDetectorOptions({ inputSize: 224, scoreThreshold: 0.45 });

export async function detectFacePose(frame: HTMLCanvasElement, preview: HTMLVideoElement): Promise<FacePose> {
  const faces = await detectAllFaces(frame, detector).withFaceLandmarks();
  if (!faces.length) return { issue: 'noFace' };
  if (faces.length > 1) return { issue: 'multipleFaces' };

  const { detection, landmarks } = faces[0];
  const { x, y, width, height } = detection.box;
  // Convert the raw frame box to the visible object-fit: cover viewport.
  const previewWidth = preview.clientWidth;
  const previewHeight = preview.clientHeight;
  const scale = Math.max(previewWidth / frame.width, previewHeight / frame.height);
  const centerX = ((x + width / 2 - frame.width / 2) * scale) / previewWidth + 0.5;
  const centerY = ((y + height / 2 - frame.height / 2) * scale) / previewHeight + 0.5;
  const visibleWidth = width * scale / previewWidth;
  if (!Number.isFinite(centerX) || !Number.isFinite(centerY) || Math.abs(centerX - 0.5) > 0.24 ||
      Math.abs(centerY - 0.42) > 0.24 || visibleWidth < 0.19 || visibleWidth > 0.88) {
    return { issue: 'alignFace' };
  }
  // Match the server's 68-landmark yaw proxy.
  const [nose, eyeA, eyeB] = [landmarks.positions[30], landmarks.positions[36], landmarks.positions[45]];
  const eyeDistance = Math.abs(eyeA.x - eyeB.x);
  const yaw = (nose.x - (eyeA.x + eyeB.x) / 2) / eyeDistance * 90;
  if (eyeDistance < 1 || !Number.isFinite(yaw)) return { issue: 'alignFace' };
  return { yaw: Math.max(-90, Math.min(90, yaw)) };
}
