// Thin wrappers over the generated client (src/api/mes.ts, from `make swagger`):
// they turn non-2xx responses into errors for usePolling.
import {
  getV1Traces,
  getV1TracesId,
  getV1TracesSummary,
  type GetV1TracesParams,
  type ModelTrace,
  type ModelTracePage,
  type ModelTraceSummary,
  getV1BenchmarkLive,
  getV1BenchmarkRuns,
  postV1BenchmarkRuns,
  getV1AnalyticsJobsJobId,
  getV1AnalyticsService,
  getV1AnalyticsShopfloor,
  getV1Cycles,
  getV1CyclesSummary,
  getV1FaultsSummary,
  type GetV1CyclesParams,
  type ModelCyclePage,
  type ModelBenchmarkParams,
  type ModelBenchmarkRun,
  type ModelFaultCount,
  type ModelLiveMetrics,
  type ModelJobAnalytics,
  type ModelServiceMetrics,
  type ModelShopFloor,
  type ModelSummary,
} from './api/mes'

export async function fetchSummary(signal?: AbortSignal): Promise<ModelSummary> {
  const res = await getV1CyclesSummary({ signal })
  if (res.status !== 200) throw new Error(`/v1/cycles/summary: HTTP ${res.status}`)
  return res.data
}

export async function fetchFaults(signal?: AbortSignal): Promise<ModelFaultCount[]> {
  const res = await getV1FaultsSummary({ signal })
  if (res.status !== 200) throw new Error(`/v1/faults/summary: HTTP ${res.status}`)
  return res.data
}

export async function fetchCycles(params: GetV1CyclesParams, signal?: AbortSignal): Promise<ModelCyclePage> {
  const clean = Object.fromEntries(Object.entries(params).filter(([, v]) => v !== undefined && v !== '')) as GetV1CyclesParams
  const res = await getV1Cycles(clean, { signal })
  if (res.status !== 200) throw new Error(`/v1/cycles: HTTP ${res.status}`)
  return res.data
}

export async function fetchShopFloor(signal?: AbortSignal): Promise<ModelShopFloor> {
  const res = await getV1AnalyticsShopfloor({ signal })
  if (res.status !== 200) throw new Error(`/v1/analytics/shopfloor: HTTP ${res.status}`)
  return res.data
}

export async function fetchServiceMetrics(signal?: AbortSignal): Promise<ModelServiceMetrics> {
  const res = await getV1AnalyticsService({ signal })
  if (res.status !== 200) throw new Error(`/v1/analytics/service: HTTP ${res.status}`)
  return res.data
}

export async function fetchJob(jobID: string, signal?: AbortSignal): Promise<ModelJobAnalytics> {
  const res = await getV1AnalyticsJobsJobId(jobID, { signal })
  if (res.status !== 200) throw new Error(`/v1/analytics/jobs/${jobID}: HTTP ${res.status}`)
  return res.data
}

export async function fetchLive(signal?: AbortSignal): Promise<ModelLiveMetrics> {
  const res = await getV1BenchmarkLive({ signal })
  if (res.status !== 200) throw new Error(`/v1/benchmark/live: HTTP ${res.status}`)
  return res.data
}

export async function fetchBenchmarkRuns(signal?: AbortSignal): Promise<ModelBenchmarkRun[]> {
  const res = await getV1BenchmarkRuns({ signal })
  if (res.status !== 200) throw new Error(`/v1/benchmark/runs: HTTP ${res.status}`)
  return res.data
}

/** Starts a capacity test; resolves when it finishes (seconds to tens of seconds). */
export async function runBenchmark(params: ModelBenchmarkParams): Promise<ModelBenchmarkRun> {
  const res = await postV1BenchmarkRuns(params)
  if (res.status !== 201) {
    const msg = (res.data as { message?: string }).message ?? `HTTP ${res.status}`
    throw new Error(msg)
  }
  return res.data
}

export async function fetchTraces(params: GetV1TracesParams, signal?: AbortSignal): Promise<ModelTracePage> {
  const clean = Object.fromEntries(Object.entries(params).filter(([, v]) => v !== undefined && v !== '')) as GetV1TracesParams
  const res = await getV1Traces(clean, { signal })
  if (res.status !== 200) throw new Error(`/v1/traces: HTTP ${res.status}`)
  return res.data
}

export async function fetchTraceSummary(minutes: number, signal?: AbortSignal): Promise<ModelTraceSummary> {
  const res = await getV1TracesSummary({ minutes }, { signal })
  if (res.status !== 200) throw new Error(`/v1/traces/summary: HTTP ${res.status}`)
  return res.data
}

export async function fetchTrace(id: string, signal?: AbortSignal): Promise<ModelTrace> {
  const res = await getV1TracesId(id, { signal })
  if (res.status !== 200) throw new Error(`/v1/traces/${id}: HTTP ${res.status}`)
  return res.data
}
