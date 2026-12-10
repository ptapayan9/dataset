// Thin wrappers over the generated client (src/api/mes.ts, from `make swagger`):
// they turn non-2xx responses into errors for usePolling.
import {
  getV1AnalyticsJobsJobId,
  getV1AnalyticsService,
  getV1AnalyticsShopfloor,
  getV1Cycles,
  getV1CyclesSummary,
  getV1FaultsSummary,
  type GetV1CyclesParams,
  type ModelCyclePage,
  type ModelFaultCount,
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
