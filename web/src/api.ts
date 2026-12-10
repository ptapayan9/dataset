// Types mirror the Go service's JSON (internal/store/query.go).

export interface MachineSummary {
  machine_id: string
  passed: number
  failed: number
  open: number
  missing_start: number
  avg_seconds: number
  p95_seconds: number
}

export interface Summary {
  total: number
  passed: number
  failed: number
  open: number
  missing_start: number
  pass_rate: number
  machines: MachineSummary[]
}

export interface Failure {
  reason_code: string
  breakdown_seconds: Record<string, number>
}

export interface Cycle {
  cycle_id: string
  job_id: string
  component_id: string
  machine_id: string
  status: 'open' | 'missing_start' | 'passed' | 'failed'
  started_at: string | null
  completed_at: string | null
  duration_seconds: number | null
  deviation_seconds: number | null
  quantity: number | null
  failure: Failure | null
}

export interface CyclePage {
  cycles: Cycle[]
  next_cursor: string
}

export interface FaultCount {
  code: string
  count: number
}

export interface CycleQuery {
  status?: string
  machine_id?: string
  job_id?: string
  limit?: number
}

async function getJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
  const res = await fetch(path, { signal })
  if (!res.ok) throw new Error(`${path}: HTTP ${res.status}`)
  return res.json() as Promise<T>
}

export const fetchSummary = (signal?: AbortSignal) => getJSON<Summary>('/v1/cycles/summary', signal)

export const fetchFaults = (signal?: AbortSignal) => getJSON<FaultCount[]>('/v1/faults/summary', signal)

export function fetchCycles(q: CycleQuery, signal?: AbortSignal) {
  const params = new URLSearchParams()
  for (const [k, v] of Object.entries(q)) {
    if (v !== undefined && v !== '') params.set(k, String(v))
  }
  return getJSON<CyclePage>(`/v1/cycles?${params}`, signal)
}
