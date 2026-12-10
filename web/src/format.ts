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

/** A PLC alarm raised during a phase. */
export interface Alarm {
  code: string
  message: string
  at: string
}

/** One phase of a cycle as the PLC reports it. */
export interface Phase {
  phase: string
  seconds: number
  started_at: string
  ended_at: string
  details: Record<string, unknown>
  alarms: Alarm[]
}

/** A failed cycle's breakdown, as the simulator and dummy dataset send it. */
export interface Failure {
  reason_code: string
  breakdown_seconds: Record<string, number>
  phases?: Phase[]
}

const isObject = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v)

function parsePhase(v: unknown): Phase | null {
  if (!isObject(v) || typeof v.phase !== 'string' || typeof v.seconds !== 'number') return null
  const alarms = Array.isArray(v.alarms)
    ? v.alarms.filter((a): a is Alarm => isObject(a) && typeof a.code === 'string').map((a) => ({
        code: a.code,
        message: typeof a.message === 'string' ? a.message : '',
        at: typeof a.at === 'string' ? a.at : '',
      }))
    : []
  return {
    phase: v.phase,
    seconds: v.seconds,
    started_at: typeof v.started_at === 'string' ? v.started_at : '',
    ended_at: typeof v.ended_at === 'string' ? v.ended_at : '',
    details: isObject(v.details) ? v.details : {},
    alarms,
  }
}

/** The API types failure as free-form JSON; return it only if it has the expected shape. */
export function parseFailure(v: unknown): Failure | null {
  if (!isObject(v)) return null
  const { reason_code, breakdown_seconds, phases } = v
  if (typeof reason_code !== 'string' || !isObject(breakdown_seconds)) return null
  if (!Object.values(breakdown_seconds).every((n) => typeof n === 'number')) return null
  const out: Failure = { reason_code, breakdown_seconds: breakdown_seconds as Record<string, number> }
  if (Array.isArray(phases)) out.phases = phases.map(parsePhase).filter((p): p is Phase => p !== null)
  return out
}

/** A detail key/value as [label, display value]; units come from the key's suffix. */
export function formatDetail(key: string, value: unknown): [string, string] {
  const strip = (suffix: string) => humanize(key.slice(0, -suffix.length))
  if (key.endsWith('_seconds') && typeof value === 'number') return [strip('_seconds'), formatDuration(value)]
  if (key.endsWith('_c') && typeof value === 'number') return [strip('_c'), `${value} °C`]
  if (key.endsWith('_bar') && typeof value === 'number') return [strip('_bar'), `${value} bar`]
  if (key.endsWith('_at') && typeof value === 'string') return [strip('_at'), formatTime(value)]
  return [humanize(key), String(value)]
}

/** "2026-07-05T19:12:57Z" → local "Jul 5, 19:12:57". */
export function formatTime(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false })
}

const TIMELINE_FLOOR_SECONDS = 30 * 60
const TIMELINE_STEP_SECONDS = 5 * 60

/** Shared timeline length for a page of cycles: ≥ 30 min, rounded up to 5 min. */
export function timelineMax(durations: number[]): number {
  const longest = Math.max(0, ...durations)
  return Math.max(TIMELINE_FLOOR_SECONDS, Math.ceil(longest / TIMELINE_STEP_SECONDS) * TIMELINE_STEP_SECONDS)
}

const BYTE_UNITS = ['B', 'kB', 'MB', 'GB', 'TB']

/** 2_340_000 → "2.3 MB" (decimal units, like network throughput). */
export function formatBytes(n: number): string {
  let v = n
  let u = 0
  while (v >= 1000 && u < BYTE_UNITS.length - 1) {
    v /= 1000
    u++
  }
  return u === 0 ? `${Math.round(v)} B` : `${v.toFixed(1)} ${BYTE_UNITS[u]}`
}

/** 35.2 → "35 µs", 2140 → "2.1 ms". */
export function formatMicros(us: number): string {
  if (!us) return '—'
  return us >= 1000 ? `${(us / 1000).toFixed(1)} ms` : `${Math.round(us)} µs`
}

export interface SpanLike {
  name: string
  start_us: number
  duration_us: number
  status: string
  error: string
}

const MIN_SPAN_PCT = 0.4

/** Lays spans out on a 0–100% axis of the trace's duration (for a waterfall). */
export function waterfall<T extends SpanLike>(spans: T[], totalUs: number): (T & { left: number; width: number })[] {
  const total = Math.max(totalUs, 1, ...spans.map((s) => s.start_us + s.duration_us))
  return spans.map((s) => ({
    ...s,
    left: (s.start_us / total) * 100,
    width: Math.max((s.duration_us / total) * 100, MIN_SPAN_PCT),
  }))
}

/** Indents a JSON payload; a line that isn't valid JSON is shown exactly as received. */
export function prettyPayload(raw: string): string {
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}
