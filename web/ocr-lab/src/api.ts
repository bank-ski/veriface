export interface StepMeta { key: string; title: string; desc: string }
export interface CropOut { idx: number; text: string; conf: number; image: string }

export interface SideOut {
  image: string
  image2?: string
  crops?: CropOut[]
  data?: Record<string, any>
}

export interface StepResult {
  step: string
  title: string
  desc: string
  index: number
  total: number
  sides: Record<string, SideOut | undefined>
  data: Record<string, any>
  done: boolean
  durationMs: number
}

export interface UploadResponse {
  id: string
  steps: StepMeta[]
  result: StepResult
  originals: Record<string, string>
  frontPath?: string
  backPath?: string
}

export interface TreeNode {
  name: string
  path: string
  dir: boolean
  children?: TreeNode[]
}

async function unwrap<T>(res: Response): Promise<T> {
  const json = await res.json()
  if (!res.ok) throw new Error(json.error || String(res.status))
  return json as T
}

export async function uploadImages(front: File, back?: File | null): Promise<UploadResponse> {
  const fd = new FormData()
  fd.append('front', front)
  if (back) fd.append('back', back)
  return unwrap(await fetch('/api/upload', { method: 'POST', body: fd }))
}

export async function browseDir(path: string): Promise<{ root: TreeNode }> {
  return unwrap(await fetch('/api/browse', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path }),
  }))
}

export async function openSample(front: string): Promise<UploadResponse> {
  return unwrap(await fetch('/api/open', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ front }),
  }))
}

export async function nextStep(id: string): Promise<StepResult> {
  return unwrap(await fetch('/api/next', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ id }),
  }))
}
