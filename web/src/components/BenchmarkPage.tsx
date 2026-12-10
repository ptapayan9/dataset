import { useEffect, useState } from 'react'
import type { ModelBenchmarkRun, ModelLiveMetrics, ModelRouteLatency } from '../api/mes'
import { fetchBenchmarkRuns, fetchLive, runBenchmark } from '../fetchers'
import { formatBytes, formatDuration, formatMicros, formatPercent, formatTime } from '../format'
import { usePolling } from '../usePolling'

const LIVE_MS = 3000

/** 177.78 → "178", 4.96 → "5", 0.42 → "0.4". */
const rate = (n: number) => n.toLocaleString(undefined, { maximumFractionDigits: n >= 10 ? 0 : 1 })
/** A share that rounds to 0% but isn't zero reads "<1%". */
const share = (part: number, whole: number) => (whole > 0 && part > 0 && part / whole < 0.005 ? '<1%' : formatPercent(whole ? part / whole : 0))
const INGEST_ROUTE = 'POST /v1/plc/events'
const LINE_OPTIONS = [1000, 5000, 10000, 25000, 50000]
const CONCURRENCY_OPTIONS = [1, 2, 4, 8, 16, 32, 64]
const BATCH_OPTIONS = [10, 50, 100, 250, 500, 1000]

/** Software Benchmark: what the service is doing now, and how much it can take. */
export function BenchmarkPage() {
  const live = usePolling(fetchLive, LIVE_MS, [])
  const [runsVersion, setRunsVersion] = useState(0)
  const runs = usePolling(fetchBenchmarkRuns, 30000, [runsVersion])
  return (
    <main className="bench">
      <header className="hero">
        <h1>Software benchmark</h1>
        <p className="lede">How fast the MES parses and stores PLC data, and how much it can take.</p>
      </header>
      {live.error && <div className="banner">Service unreachable or erroring: {live.error}</div>}
      {live.data && <Live m={live.data} />}
      <CapacityTest runs={runs.data ?? []} onFinished={() => setRunsVersion((v) => v + 1)} />
    </main>
  )
}

function Tile({ label, value, hint }: { label: string; value: string; hint?: string }) {
  return (
    <div className="tile">
      <div className="tile-value">{value}</div>
      <div className="tile-label">{label}</div>
      {hint && <div className="tile-hint">{hint}</div>}
    </div>
  )
}

function Live({ m }: { m: ModelLiveMetrics }) {
  const ingest = m.routes.find((r) => r.route === INGEST_ROUTE)
  const parse = m.stages.find((s) => s.stage === 'parse')
  const store = m.stages.find((s) => s.stage === 'store')
  const serverErrors = m.routes.reduce((a, r) => a + r.errors, 0)
  const perLine = (parse?.avg_us ?? 0) + (store?.avg_us ?? 0)
  return (
    <>
      <section className="bench-section">
        <div className="section-head">
          <div>
            <h2>Live</h2>
            <p className="muted">Real traffic over the last minute · up {formatDuration(m.uptime_seconds)}</p>
          </div>
        </div>
        <div className="tiles tiles-4">
          <Tile label="Lines / s" value={rate(m.throughput.lines_per_second)} hint={`${m.totals.lines.toLocaleString()} total`} />
          <Tile label="Data in / s" value={formatBytes(m.throughput.bytes_in_per_second)} hint={`${formatBytes(m.totals.bytes_in)} total`} />
          <Tile label="Data out / s" value={formatBytes(m.throughput.bytes_out_per_second)} hint={`${formatBytes(m.totals.bytes_out)} total`} />
          <Tile label="Requests / s" value={rate(m.throughput.requests_per_second)} hint={`${m.totals.requests.toLocaleString()} total`} />
          <Tile label="Ingest p95" value={ingest ? `${Math.round(ingest.p95_ms)} ms` : '—'} hint={ingest ? `p50 ${Math.round(ingest.p50_ms)} ms · p99 ${Math.round(ingest.p99_ms)} ms` : 'no ingest yet'} />
          <Tile label="Parse / line" value={formatMicros(parse?.p50_us ?? 0)} hint={parse ? `p95 ${formatMicros(parse.p95_us)}` : undefined} />
          <Tile label="Store / line" value={formatMicros(store?.p50_us ?? 0)} hint={store ? `p95 ${formatMicros(store.p95_us)}` : undefined} />
          <Tile label="Server errors" value={serverErrors.toLocaleString()} hint={m.totals.requests ? formatPercent(serverErrors / m.totals.requests) : undefined} />
        </div>
      </section>

      {perLine > 0 && (
        <section className="bench-section">
          <h2>Where a line's time goes</h2>
          <p className="muted">Average per accepted line: parse and validate, then store (one transaction per line).</p>
          <div className="split">
            <span className="split-parse" style={{ flexGrow: parse?.avg_us ?? 0 }} />
            <span className="split-store" style={{ flexGrow: store?.avg_us ?? 0 }} />
          </div>
          <div className="legend">
            <span><i className="swatch split-parse" />parse <b>{formatMicros(parse?.avg_us ?? 0)}</b> ({share(parse?.avg_us ?? 0, perLine)})</span>
            <span><i className="swatch split-store" />store <b>{formatMicros(store?.avg_us ?? 0)}</b> ({share(store?.avg_us ?? 0, perLine)})</span>
            <span>≈ <b>{Math.round(1e6 / perLine).toLocaleString()}</b> lines/s per worker</span>
          </div>
        </section>
      )}

      <section className="bench-section">
        <h2>API latency by endpoint</h2>
        <p className="muted">Since the service started. Errors are 5xx responses.</p>
        <RouteTable routes={m.routes} />
      </section>

      <section className="bench-section bench-cols">
        <div>
          <h2>Database pool</h2>
          <dl className="stats">
            <div><dt>In use</dt><dd>{m.db.acquired_conns} / {m.db.total_conns}</dd></div>
            <div><dt>Idle</dt><dd>{m.db.idle_conns}</dd></div>
            <div><dt>Max connections</dt><dd>{m.db.max_conns}</dd></div>
            <div><dt>Acquires</dt><dd>{m.db.acquire_count.toLocaleString()}</dd></div>
            <div><dt>Had to wait</dt><dd>{m.db.empty_acquire_count.toLocaleString()}</dd></div>
            <div><dt>Total wait</dt><dd>{formatMicros(m.db.acquire_wait_ms * 1000)}</dd></div>
          </dl>
        </div>
        <div>
          <h2>Runtime</h2>
          <dl className="stats">
            <div><dt>Goroutines</dt><dd>{m.runtime.goroutines}</dd></div>
            <div><dt>Heap</dt><dd>{m.runtime.heap_mb} MB</dd></div>
            <div><dt>GC cycles</dt><dd>{m.runtime.num_gc.toLocaleString()}</dd></div>
            <div><dt>Last GC pause</dt><dd>{m.runtime.last_gc_pause_ms.toFixed(2)} ms</dd></div>
          </dl>
        </div>
      </section>
    </>
  )
}

function RouteTable({ routes }: { routes: ModelRouteLatency[] }) {
  if (routes.length === 0) return <p className="muted-text">No requests yet.</p>
  const maxP95 = Math.max(1, ...routes.map((r) => r.p95_ms))
  return (
    <table>
      <thead>
        <tr>
          <th>Endpoint</th><th className="num">Requests</th><th className="num">Errors</th><th className="num">Avg</th>
          <th className="num">p50</th><th className="num">p95</th><th className="num">p99</th><th className="num">In</th><th className="num">Out</th><th>p95</th>
        </tr>
      </thead>
      <tbody>
        {routes.map((r) => (
          <tr key={r.route}>
            <td className="mono route">{r.route}</td>
            <td className="num">{r.requests.toLocaleString()}</td>
            <td className={`num${r.errors ? ' fail-text' : ''}`}>{r.errors}</td>
            <td className="num">{r.avg_ms} ms</td>
            <td className="num">{r.p50_ms} ms</td>
            <td className="num">{r.p95_ms} ms</td>
            <td className="num">{r.p99_ms} ms</td>
            <td className="num">{formatBytes(r.bytes_in)}</td>
            <td className="num">{formatBytes(r.bytes_out)}</td>
            <td className="bar-cell"><div className="ranked-track"><div className="ranked-fill" style={{ width: `${(r.p95_ms / maxP95) * 100}%` }} /></div></td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function CapacityTest({ runs, onFinished }: { runs: ModelBenchmarkRun[]; onFinished: () => void }) {
  const [lines, setLines] = useState(10000)
  const [concurrency, setConcurrency] = useState(8)
  const [batch, setBatch] = useState(100)
  const [running, setRunning] = useState(false)
  const [elapsed, setElapsed] = useState(0)
  const [error, setError] = useState('')
  const [latest, setLatest] = useState<ModelBenchmarkRun | null>(null)

  useEffect(() => {
    if (!running) return
    const started = Date.now()
    const id = setInterval(() => setElapsed((Date.now() - started) / 1000), 200)
    return () => clearInterval(id)
  }, [running])

  const start = async () => {
    setRunning(true)
    setError('')
    setElapsed(0)
    try {
      setLatest(await runBenchmark({ lines, concurrency, batch_size: batch }))
      onFinished()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setRunning(false)
    }
  }

  const shown = latest ?? runs[0]
  return (
    <section className="bench-section">
      <h2>Capacity test</h2>
      <p className="muted">
        Sends synthetic PLC batches over HTTP to a full ingest stack on a scratch schema (your data is not touched)
        and measures how much it can take.
      </p>
      <div className="bench-form filters">
        <label>Lines<select value={lines} onChange={(e) => setLines(Number(e.target.value))} disabled={running}>
          {LINE_OPTIONS.map((n) => <option key={n} value={n}>{n.toLocaleString()}</option>)}</select></label>
        <label>Concurrent clients<select value={concurrency} onChange={(e) => setConcurrency(Number(e.target.value))} disabled={running}>
          {CONCURRENCY_OPTIONS.map((n) => <option key={n} value={n}>{n}</option>)}</select></label>
        <label>Lines per request<select value={batch} onChange={(e) => setBatch(Number(e.target.value))} disabled={running}>
          {BATCH_OPTIONS.map((n) => <option key={n} value={n}>{n}</option>)}</select></label>
        <button type="button" className="run" onClick={start} disabled={running}>
          {running ? `Running… ${elapsed.toFixed(1)}s` : 'Run benchmark'}
        </button>
      </div>
      {error && <div className="banner">{error}</div>}
      {shown && <RunResult r={shown} />}
      {runs.length > 0 && <History runs={runs} />}
    </section>
  )
}

function RunResult({ r }: { r: ModelBenchmarkRun }) {
  return (
    <div className="run-result">
      <div className="run-headline">
        <div><span className="run-big">{Math.round(r.lines_per_second).toLocaleString()}</span> lines/s</div>
        <div><span className="run-big">{r.mb_per_second.toFixed(2)}</span> MB/s</div>
        <div><span className="run-big">{r.duration_seconds.toFixed(1)}</span> s</div>
      </div>
      <dl className="stats stats-4">
        <div><dt>Request p50</dt><dd>{r.latency_ms.p50} ms</dd></div>
        <div><dt>Request p95</dt><dd>{r.latency_ms.p95} ms</dd></div>
        <div><dt>Request p99</dt><dd>{r.latency_ms.p99} ms</dd></div>
        <div><dt>Parse / line</dt><dd>{formatMicros(r.parse_us_per_line)}</dd></div>
        <div><dt>Accepted</dt><dd>{r.accepted.toLocaleString()}</dd></div>
        <div><dt>Rejected</dt><dd>{r.rejected.toLocaleString()}</dd></div>
        <div><dt>Failed requests</dt><dd className={r.errors ? 'fail-text' : ''}>{r.errors}</dd></div>
        <div><dt>Data sent</dt><dd>{formatBytes(r.bytes_sent)}</dd></div>
      </dl>
      <p className="panel-note">
        {r.lines.toLocaleString()} lines · {r.concurrency} clients · {r.batch_size} lines/request · {r.requests} requests · {formatTime(r.started_at)}
      </p>
    </div>
  )
}

/** Lines/s per run, oldest left; hover a bar for its settings. */
function History({ runs }: { runs: ModelBenchmarkRun[] }) {
  const ordered = [...runs].reverse()
  const max = Math.max(1, ...ordered.map((r) => r.lines_per_second))
  return (
    <>
      <h4 className="bench-h4">Recent runs · lines/s</h4>
      <div className="history">
        {ordered.map((r) => (
          <div key={r.id} className="history-col" title={`${Math.round(r.lines_per_second)} lines/s · ${r.lines} lines · ${r.concurrency} clients · batch ${r.batch_size} · p95 ${r.latency_ms.p95} ms`}>
            <div className="history-bar" style={{ height: `${(r.lines_per_second / max) * 100}%` }} />
            <span>{r.concurrency}×{r.batch_size}</span>
          </div>
        ))}
      </div>
    </>
  )
}
