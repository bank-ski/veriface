// 语音提示：预生成的 TTS 片段，按当前语言目录播放；播放失败保持静默（无浏览器 TTS 回退）。
const clips = new Map<string, HTMLAudioElement>();
let current: HTMLAudioElement | null = null;

function langDir(locale: string): string {
  const base = (locale || 'en').toLowerCase();
  if (base.startsWith('zh')) return 'zh';
  if (base.startsWith('pt')) return 'pt';
  return 'en';
}

function clipSrc(locale: string, key: string): string {
  return `/audio/${langDir(locale)}/${key}.wav`;
}

export function preloadVoicePrompts(locale: string, keys: string[]): void {
  for (const key of keys) {
    const src = clipSrc(locale, key);
    if (clips.has(src)) continue;
    const el = new Audio(src);
    el.preload = 'auto';
    clips.set(src, el);
  }
}

export function playVoicePrompt(locale: string, key: string): void {
  const src = clipSrc(locale, key);
  let el = clips.get(src);
  if (!el) {
    el = new Audio(src);
    el.preload = 'auto';
    clips.set(src, el);
  }
  if (current && current !== el) {
    try {
      current.pause();
      current.currentTime = 0;
    } catch (e) {
      // 已卸载的片段忽略
    }
  }
  current = el;
  try {
    el.currentTime = 0;
  } catch (e) {
    // 未加载完成时直接从头播放
  }
  const promise = el.play();
  if (promise && typeof promise.catch === 'function') {
    promise.catch(() => {
      // 自动播放被拦截或解码失败：保持静默
    });
  }
}

export function stopVoicePrompt(): void {
  if (!current) return;
  try {
    current.pause();
    current.currentTime = 0;
  } catch (e) {
    // 忽略
  }
  current = null;
}
