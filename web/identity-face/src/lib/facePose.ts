import { detectAllFaces, nets, tf, TinyFaceDetectorOptions } from '@vladmandic/face-api'
import detectorManifest from '@vladmandic/face-api/model/tiny_face_detector_model-weights_manifest.json'
import detectorWeights from '@vladmandic/face-api/model/tiny_face_detector_model.bin?url'
import landmarksManifest from '@vladmandic/face-api/model/face_landmark_68_model-weights_manifest.json'
import landmarksWeights from '@vladmandic/face-api/model/face_landmark_68_model.bin?url'
import type { FacePose } from './actionCapture'

type WeightSpecs = Parameters<typeof tf.io.decodeWeights>[1]

let loading: Promise<void> | undefined
export function loadFacePoseModels(): Promise<void> {
  loading ??= (async () => {
    await (tf as typeof tf & { ready(): Promise<void> }).ready()
    const load = async (url: string, manifest: { weights: unknown }[], net: typeof nets.tinyFaceDetector | typeof nets.faceLandmark68Net) => {
      if (net.isLoaded) return
      const response = await fetch(url)
      if (!response.ok) throw new Error('Could not load face pose weights')
      const weights = tf.io.decodeWeights(await response.arrayBuffer(), manifest[0].weights as WeightSpecs)
      net.loadFromWeightMap(weights)
    }
    await Promise.all([
      load(detectorWeights, detectorManifest, nets.tinyFaceDetector),
      load(landmarksWeights, landmarksManifest, nets.faceLandmark68Net),
    ])
  })().catch(error => {
    loading = undefined
    throw error
  })
  return loading
}

const detector = new TinyFaceDetectorOptions({ inputSize: 224, scoreThreshold: 0.45 })

export async function detectFacePose(frame: HTMLCanvasElement, preview: HTMLVideoElement): Promise<FacePose> {
  const faces = await detectAllFaces(frame, detector).withFaceLandmarks()
  if (!faces.length) return { issue: 'noFace' }
  if (faces.length > 1) return { issue: 'multipleFaces' }

  const { detection, landmarks } = faces[0]
  const { x, y, width, height } = detection.box
  const previewWidth = preview.clientWidth
  const previewHeight = preview.clientHeight
  const scale = Math.max(previewWidth / frame.width, previewHeight / frame.height)
  const centerX = ((x + width / 2 - frame.width / 2) * scale) / previewWidth + 0.5
  const centerY = ((y + height / 2 - frame.height / 2) * scale) / previewHeight + 0.5
  const visibleWidth = width * scale / previewWidth
  if (!Number.isFinite(centerX) || !Number.isFinite(centerY) || Math.abs(centerX - 0.5) > 0.24 ||
      Math.abs(centerY - 0.42) > 0.24 || visibleWidth < 0.19 || visibleWidth > 0.88) {
    return { issue: 'alignFace' }
  }
  const positions = landmarks.positions
  const [nose, eyeA, eyeB] = [positions[30], positions[36], positions[45]]
  const eyeDistance = Math.hypot(eyeA.x - eyeB.x, eyeA.y - eyeB.y)
  if (eyeDistance < 1) return { issue: 'alignFace' }
  const yaw = (nose.x - (eyeA.x + eyeB.x) / 2) / eyeDistance * 90
  const mouthMidX = (positions[48].x + positions[54].x) / 2
  const mouthMidY = (positions[48].y + positions[54].y) / 2
  const mouthRatio = Math.hypot(nose.x - mouthMidX, nose.y - mouthMidY) / eyeDistance
  if (!Number.isFinite(yaw) || !Number.isFinite(mouthRatio)) return { issue: 'alignFace' }
  return { yaw: Math.max(-90, Math.min(90, yaw)), mouth: mouthRatio }
}
