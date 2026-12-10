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
