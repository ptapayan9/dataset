import { useCallback, useEffect, useState } from 'react'
import { fetchCycles, fetchFaults, fetchServiceMetrics, fetchShopFloor, fetchSummary } from './fetchers'
import { AnalyticsPanel } from './components/AnalyticsPanel'
import { JobDrawer } from './components/JobDrawer'
import { BenchmarkPage } from './components/BenchmarkPage'
import { TracingPage } from './components/TracingPage'
import { FailedCycles } from './components/FailedCycles'
import { FaultSummary } from './components/FaultSummary'
import { MachineTable } from './components/MachineTable'
import { SummaryTiles } from './components/SummaryTiles'
import { usePolling } from './usePolling'

const POLL_MS = 5000
const PAGE = 50
const MAX_ROWS = 500 // service's max page size

export default function App() {
  const [view, setView] = useViewParam()
  return (
    <>
      <nav className="topbar">
        <span className="brand">MES</span>
        <div className="tabs" role="tablist">
          <button type="button" role="tab" aria-selected={view === 'cycles'} className={view === 'cycles' ? 'tab tab-on' : 'tab'} onClick={() => setView('cycles')}>
            Cycle Observability
          </button>
          <button type="button" role="tab" aria-selected={view === 'benchmark'} className={view === 'benchmark' ? 'tab tab-on' : 'tab'} onClick={() => setView('benchmark')}>
            Software Benchmark
          </button>
          <button type="button" role="tab" aria-selected={view === 'tracing'} className={view === 'tracing' ? 'tab tab-on' : 'tab'} onClick={() => setView('tracing')}>
            Tracing
          </button>
        </div>
        <span className="live"><i className="dot" />Live</span>
      </nav>
      {view === 'benchmark' ? <BenchmarkPage /> : view === 'tracing' ? <TracingPage /> : <CycleObservability />}
    </>
  )
}

type View = 'cycles' | 'benchmark' | 'tracing'

/** The open page lives in the URL (?view=benchmark). */
function useViewParam(): [View, (v: View) => void] {
  const read = (): View => {
    const v = new URLSearchParams(window.location.search).get('view')
    return v === 'benchmark' || v === 'tracing' ? v : 'cycles'
  }
  const [view, setView] = useState<View>(read)
  useEffect(() => {
    const onPop = () => setView(read())
    window.addEventListener('popstate', onPop)
    return () => window.removeEventListener('popstate', onPop)
  }, [])
  const write = useCallback((v: View) => {
    const url = new URL(window.location.href)
    if (v === 'cycles') url.searchParams.delete('view')
    else url.searchParams.set('view', v)
    url.searchParams.delete('job')
    window.history.pushState(null, '', url)
    setView(v)
  }, [])
  return [view, write]
}

function CycleObservability() {
  const [machine, setMachine] = useState('')
  const [job, setJob] = useState('')
  const [limit, setLimit] = useState(PAGE)

  const summary = usePolling(fetchSummary, POLL_MS, [])
  const faults = usePolling(fetchFaults, POLL_MS, [])
  const failed = usePolling(
    (signal) => fetchCycles({ status: 'failed', machine_id: machine, job_id: job, limit }, signal),
    POLL_MS,
    [machine, job, limit],
  )
  const floor = usePolling(fetchShopFloor, POLL_MS, [])
  const service = usePolling(fetchServiceMetrics, POLL_MS, [])
  const error = summary.error ?? faults.error ?? failed.error
  const [drawerJob, openJob, closeJob] = useJobParam()

  const selectMachine = (m: string) => {
    setMachine(m)
    setLimit(PAGE)
  }

  return (
    <>
    <div className="layout">
    <main>
      <header className="hero">
        <h1>Cycle observability</h1>
        <p className="lede">Every component cycle is expected to take 5–15 minutes.</p>
      </header>
      {error && <div className="banner">Service unreachable or erroring: {error}</div>}

      {summary.data && <SummaryTiles summary={summary.data} />}

      <section>
        <h2>By machine</h2>
        <p className="muted">Click a machine to filter the failed cycles.</p>
        {summary.data && <MachineTable machines={summary.data.machines} selected={machine} onSelect={selectMachine} />}
      </section>

      <section>
        <div className="section-head">
          <h2>Failed cycles</h2>
          <div className="filters">
            <label>
              Machine
              <select value={machine} onChange={(e) => selectMachine(e.target.value)}>
                <option value="">all</option>
                {summary.data?.machines.map((m) => (
                  <option key={m.machine_id} value={m.machine_id}>
                    {m.machine_id || '(none)'}
                  </option>
                ))}
              </select>
            </label>
            <label>
              Job
              <input
                value={job}
                placeholder="job_0124"
                onChange={(e) => {
                  setJob(e.target.value.trim())
                  setLimit(PAGE)
                }}
              />
            </label>
          </div>
        </div>
        {failed.data && (
          <FailedCycles
            cycles={failed.data.cycles}
            canLoadMore={failed.data.next_cursor !== '' && limit < MAX_ROWS}
            onLoadMore={() => setLimit((l) => Math.min(l + PAGE, MAX_ROWS))}
            onOpenJob={openJob}
          />
        )}
      </section>

      <section>
        <h2>Ingest faults</h2>
        <p className="muted">Bad PLC data the service caught. Nothing is dropped silently.</p>
        {faults.data && <FaultSummary faults={faults.data} />}
      </section>
    </main>
    <AnalyticsPanel floor={floor.data} service={service.data} onOpenPress={selectMachine} />
    </div>
    {drawerJob && <JobDrawer jobID={drawerJob} onClose={closeJob} />}
    </>
  )
}

/** The open job lives in the URL (?job=job_0177) so a drill-down can be shared. */
function useJobParam(): [string, (job: string) => void, () => void] {
  const read = () => new URLSearchParams(window.location.search).get('job') ?? ''
  const [job, setJob] = useState(read)
  useEffect(() => {
    const onPop = () => setJob(read())
    window.addEventListener('popstate', onPop)
    return () => window.removeEventListener('popstate', onPop)
  }, [])
  const write = useCallback((next: string) => {
    const url = new URL(window.location.href)
    if (next) url.searchParams.set('job', next)
    else url.searchParams.delete('job')
    window.history.pushState(null, '', url)
    setJob(next)
  }, [])
  const close = useCallback(() => write(''), [write])
  return [job, write, close]
}
