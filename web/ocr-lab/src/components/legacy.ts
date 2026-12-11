// 兼容旧引用的类型占位（Check/Field 不再直接使用，保留以防外部导入）。
export interface Check { key: string; label: string; pass: boolean; warn: boolean; detail: string }
export interface Field { key: string; label: string; value: string; method: string; conf: number; lines: number[] }
