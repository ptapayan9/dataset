const pad = (n: number) => String(n).padStart(2, '0')

/** 1694 → "28m14s"; 3725 → "1h02m05s". */
export function formatDuration(seconds: number): string {
  const s = Math.round(seconds)
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const sec = s % 60
  return h > 0 ? `${h}h${pad(m)}m${pad(sec)}s` : `${m}m${pad(sec)}s`
}

/** Time outside the 5–15 min window: 794 → "+13m14s", 0 → "—". */
export function formatDeviation(seconds: number): string {
  return seconds > 0 ? `+${formatDuration(seconds)}` : '—'
}

export interface Segment {
  key: string
  seconds: number
  pct: number
}

/** Breakdown buckets largest first, each with its share of the total. */
export function breakdownSegments(b: Record<string, number>): Segment[] {
  const total = Object.values(b).reduce((a, v) => a + v, 0)
  if (total <= 0) return []
  return Object.entries(b)
    .map(([key, seconds]) => ({ key, seconds, pct: (seconds / total) * 100 }))
    .sort((a, b) => b.seconds - a.seconds)
}

export function formatPercent(ratio: number): string {
  return `${Math.round(ratio * 100)}%`
}

/** "material_wait_overrun" → "material wait overrun". */
export function humanize(code: string): string {
  return code.replaceAll('_', ' ')
}

/** A failed cycle's breakdown, as the simulator and dummy dataset send it. */
export interface Failure {
  reason_code: string
  breakdown_seconds: Record<string, number>
}

/** The API types failure as free-form JSON; return it only if it has the expected shape. */
export function parseFailure(v: unknown): Failure | null {
  if (typeof v !== 'object' || v === null) return null
  const { reason_code, breakdown_seconds } = v as Record<string, unknown>
  if (typeof reason_code !== 'string' || typeof breakdown_seconds !== 'object' || breakdown_seconds === null) return null
  if (!Object.values(breakdown_seconds).every((n) => typeof n === 'number')) return null
  return { reason_code, breakdown_seconds: breakdown_seconds as Record<string, number> }
}

const TIMELINE_FLOOR_SECONDS = 30 * 60
const TIMELINE_STEP_SECONDS = 5 * 60

/** Shared timeline length for a page of cycles: ≥ 30 min, rounded up to 5 min. */
export function timelineMax(durations: number[]): number {
  const longest = Math.max(0, ...durations)
  return Math.max(TIMELINE_FLOOR_SECONDS, Math.ceil(longest / TIMELINE_STEP_SECONDS) * TIMELINE_STEP_SECONDS)
}
