import { useEffect, useState } from 'react'
import type { GetV1TracesParams, ModelTrace, ModelTraceSummary } from '../api/mes'
import { codeLabels, isHardCode } from '../codes'
import { fetchTrace, fetchTraceSummary, fetchTraces } from '../fetchers'
import { formatMicros, formatTime, prettyPayload, waterfall } from '../format'
import { usePolling } from '../usePolling'

const POLL_MS = 5000
const PAGE = 100
const WINDOWS = [
  { label: '15 min', minutes: 15 },
  { label: '1 hour', minutes: 60 },
  { label: '24 hours', minutes: 1440 },
]
const STATUSES = ['accepted', 'duplicate', 'rejected', 'error'] as const

type Filters = Pick<GetV1TracesParams, 'status' | 'code' | 'job_id' | 'cycle_id' | 'part_id' | 'machine_id' | 'xid' | 'request_id' | 'run_id' | 'q'>
const FILTER_LABELS: Record<keyof Filters, string> = {
  status: 'status', code: 'code', job_id: 'job', cycle_id: 'cycle', part_id: 'part', machine_id: 'press',
  xid: 'xid', request_id: 'request', run_id: 'run', q: 'search',
}

/** Tracing: every PLC line's trip through ingest, searchable, with timed steps. */
export function TracingPage() {
  const [filters, setFilters] = useState<Filters>({})
  const [search, setSearch] = useState('')
  const [minutes, setMinutes] = useState(60)
  const [limit, setLimit] = useState(PAGE)
  const [open, setOpenState] = useState(() => new URLSearchParams(window.location.search).get('trace') ?? '')
  // the open trace is in the URL (?view=tracing&trace=<id>) so it can be shared
  const setOpen = (id: string) => {
    const url = new URL(window.location.href)
    if (id) url.searchParams.set('trace', id)
    else url.searchParams.delete('trace')
    window.history.replaceState(null, '', url)
    setOpenState(id)
  }
  const key = JSON.stringify(filters)
  const traces = usePolling((s) => fetchTraces({ ...filters, limit }, s), POLL_MS, [key, limit])
  const summary = usePolling((s) => fetchTraceSummary(minutes, s), POLL_MS, [minutes])

  const set = (patch: Filters) => {
    setFilters((f) => {
      const next = { ...f, ...patch }
      for (const k of Object.keys(next) as (keyof Filters)[]) if (!next[k]) delete next[k]
      return next
    })
    setLimit(PAGE)
  }

  return (
    <main className="tracing">
      <header className="hero hero-tight">
        <h1>Tracing</h1>
        <p className="lede">Every PLC line's trip through ingest: what it was, what happened, and how long each step took.</p>
      </header>
      <div className="trace-layout">
        <Facets summary={summary.data} filters={filters} set={set} />
        <div className="trace-main">
          <form className="trace-search" onSubmit={(e) => { e.preventDefault(); set({ q: search.trim() }) }}>
            <input value={search} onChange={(e) => setSearch(e.target.value)} placeholder="Search xid, job, part, cycle, press, request, run or error code" />
            <button type="submit" className="run">Search</button>
            <select value={minutes} onChange={(e) => setMinutes(Number(e.target.value))} aria-label="Timeline window">
              {WINDOWS.map((w) => <option key={w.minutes} value={w.minutes}>{w.label}</option>)}
            </select>
          </form>
          <Chips filters={filters} clear={(k) => { set({ [k]: '' }); if (k === 'q') setSearch('') }} />
          {summary.data && <Timeline s={summary.data} />}
          {traces.error && <div className="banner">{traces.error}</div>}
          {traces.data && (
            <>
              <TraceTable rows={traces.data.traces} onOpen={setOpen} onFilter={set} />
              {traces.data.next_cursor && limit < 500 && (
                <button type="button" className="more" onClick={() => setLimit((l) => Math.min(l + PAGE, 500))}>Show more</button>
              )}
            </>
          )}
        </div>
      </div>
      {open && <TraceDrawer id={open} onClose={() => setOpen('')} onFilter={(p) => { set(p); setOpen('') }} />}
    </main>
  )
}

function Facets({ summary, filters, set }: { summary?: ModelTraceSummary; filters: Filters; set: (p: Filters) => void }) {
  if (!summary) return <aside className="facets"><p className="muted-text">Loading…</p></aside>
  const byStatus = Object.fromEntries(summary.by_status.map((s) => [s.name, s.count]))
  return (
    <aside className="facets">
      <h4>Outcome</h4>
      <ul>
        {STATUSES.map((st) => (
          <li key={st}>
            <button type="button" className={filters.status === st ? 'facet on' : 'facet'} onClick={() => set({ status: filters.status === st ? '' : st })}>
              <span className={`pill pill-${st}`}>{st}</span><b>{(byStatus[st] ?? 0).toLocaleString()}</b>
            </button>
          </li>
        ))}
      </ul>
      <h4>Error codes</h4>
      {summary.by_code.length === 0 ? <p className="muted-text">None in this window.</p> : (
        <ul>
          {summary.by_code.map((c) => (
            <li key={c.name}>
              <button type="button" className={filters.code === c.name ? 'facet on' : 'facet'} onClick={() => set({ code: filters.code === c.name ? '' : c.name })}>
                <span className="facet-label"><span className={isHardCode(c.name) ? 'alarm-code' : 'soft-code'}>{c.name}</span>{codeLabels[c.name] ?? ''}</span>
                <b>{c.count.toLocaleString()}</b>
              </button>
            </li>
          ))}
        </ul>
      )}
      <h4>Runs</h4>
      {summary.runs.length === 0 ? <p className="muted-text">No replay runs.</p> : (
        <ul>
          {summary.runs.map((r) => (
            <li key={r.name}>
              <button type="button" className={filters.run_id === r.name ? 'facet on' : 'facet'} onClick={() => set({ run_id: filters.run_id === r.name ? '' : r.name })}>
                <span className="facet-label mono">{r.name}</span><b>{r.count.toLocaleString()}</b>
              </button>
            </li>
          ))}
        </ul>
      )}
    </aside>
  )
}

function Chips({ filters, clear }: { filters: Filters; clear: (k: keyof Filters) => void }) {
  const entries = Object.entries(filters) as [keyof Filters, string][]
  if (entries.length === 0) return null
  return (
    <div className="chips trace-chips">
      {entries.map(([k, v]) => (
        <button key={k} type="button" className="chip chip-x" onClick={() => clear(k)}>{FILTER_LABELS[k]}: <b>{v}</b> ×</button>
      ))}
    </div>
  )
}

/** Lines per minute: accepted, duplicates and problems stacked. */
function Timeline({ s }: { s: ModelTraceSummary }) {
  const max = Math.max(1, ...s.timeline.map((b) => b.accepted + b.problems + b.other))
  const first = s.timeline[0]
  const last = s.timeline[s.timeline.length - 1]
  return (
    <figure className="trace-timeline">
      <div className="tl-bars">
        {s.timeline.map((b) => {
          const total = b.accepted + b.problems + b.other
          return (
            <div key={b.minute} className="tl-col" title={`${formatTime(b.minute)} · ${b.accepted} accepted · ${b.other} duplicates · ${b.problems} problems`}>
              <div className="tl-stack" style={{ height: `${(total / max) * 100}%` }}>
                {b.problems > 0 && <span className="tl-problem" style={{ flexGrow: b.problems }} />}
                {b.other > 0 && <span className="tl-dup" style={{ flexGrow: b.other }} />}
                {b.accepted > 0 && <span className="tl-ok" style={{ flexGrow: b.accepted }} />}
              </div>
            </div>
          )
        })}
      </div>
      <figcaption className="legend">
        <span><i className="swatch tl-ok" />accepted</span>
        <span><i className="swatch tl-dup" />duplicate</span>
        <span><i className="swatch tl-problem" />rejected / error</span>
        <span className="chart-range">{s.total.toLocaleString()} lines · {first && formatTime(first.minute)} → {last && formatTime(last.minute)}</span>
      </figcaption>
    </figure>
  )
}

function TraceTable({ rows, onOpen, onFilter }: { rows: ModelTrace[]; onOpen: (id: string) => void; onFilter: (p: Filters) => void }) {
  if (rows.length === 0) return <p className="empty">No traces match.</p>
  return (
    <table className="trace-table">
      <thead>
        <tr><th>Time</th><th>Outcome</th><th>Code</th><th>xid</th><th>Event</th><th>Job</th><th>Part</th><th>Press</th><th className="num">Duration</th></tr>
      </thead>
      <tbody>
        {rows.map((t) => (
          <tr key={t.id} className="clickable" onClick={() => onOpen(t.id)}>
            <td className="nowrap muted-cell">{formatTime(t.started_at)}</td>
            <td><span className={`pill pill-${t.status}`}>{t.status}</span></td>
            <td>{t.code ? <span className={isHardCode(t.code) ? 'alarm-code' : 'soft-code'} title={codeLabels[t.code]}>{t.code}</span> : <span className="muted-text">—</span>}</td>
            <td className="mono">{t.xid || <span className="muted-text">(unreadable)</span>}</td>
            <td>{t.event_type || '—'}</td>
            <td>{t.job_id ? <button type="button" className="job-link" onClick={(e) => { e.stopPropagation(); onFilter({ job_id: t.job_id }) }}>{t.job_id}</button> : '—'}</td>
            <td>{t.part_id || '—'}</td>
            <td>{t.machine_id || '—'}</td>
            <td className="num">{formatMicros(t.duration_us)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function TraceDrawer({ id, onClose, onFilter }: { id: string; onClose: () => void; onFilter: (p: Filters) => void }) {
  const [trace, setTrace] = useState<ModelTrace | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    const ctrl = new AbortController()
    fetchTrace(id, ctrl.signal).then(setTrace).catch((e: unknown) => !ctrl.signal.aborted && setError(String(e)))
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    window.addEventListener('keydown', onKey)
    return () => { ctrl.abort(); window.removeEventListener('keydown', onKey) }
  }, [id, onClose])
  return (
    <div className="drawer-backdrop" onClick={onClose}>
      <section className="drawer" role="dialog" aria-label="Trace" onClick={(e) => e.stopPropagation()}>
        <header className="drawer-head">
          <div>
            <div className="eyebrow">Trace</div>
            <h2 className="mono trace-title">{trace?.xid || id}</h2>
          </div>
          <button type="button" className="close" onClick={onClose} aria-label="Close">×</button>
        </header>
        {error && <div className="banner">{error}</div>}
        {trace && <TraceBody t={trace} onFilter={onFilter} />}
      </section>
    </div>
  )
}

function TraceBody({ t, onFilter }: { t: ModelTrace; onFilter: (p: Filters) => void }) {
  const rows = waterfall(t.spans, t.duration_us)
  const link = (label: string, value: string, patch: Filters) =>
    value ? <button type="button" className="job-link" onClick={() => onFilter(patch)} title={`Show all traces for this ${label}`}>{value}</button> : '—'
  return (
    <>
      <div className={`trace-outcome outcome-${t.status}`}>
        <span className={`pill pill-${t.status}`}>{t.status}</span>
        {t.code && <span className={isHardCode(t.code) ? 'alarm-code' : 'soft-code'}>{t.code}</span>}
        <span>{t.code ? codeLabels[t.code] ?? '' : 'stored'}</span>
        <span className="trace-dur">{formatMicros(t.duration_us)}</span>
      </div>
      {t.message && <p className="trace-msg">{t.message}</p>}

      <dl className="facts facts-grid">
        <div><dt>Event</dt><dd>{t.event_type || '—'}</dd></div>
        <div><dt>Job</dt><dd>{link('job', t.job_id, { job_id: t.job_id })}</dd></div>
        <div><dt>Part</dt><dd>{link('part', t.part_id, { part_id: t.part_id })}</dd></div>
        <div><dt>Press</dt><dd>{link('press', t.machine_id, { machine_id: t.machine_id })}</dd></div>
        <div><dt>Customer</dt><dd>{t.customer_id || '—'}</dd></div>
        <div><dt>Cycle</dt><dd>{link('cycle', t.cycle_id, { cycle_id: t.cycle_id })}</dd></div>
        <div><dt>Component</dt><dd>{t.component_id || '—'}</dd></div>
        <div><dt>Received</dt><dd>{formatTime(t.started_at)}</dd></div>
        <div><dt>Request</dt><dd className="mono">{link('request', t.request_id, { request_id: t.request_id })} · line {t.line}</dd></div>
        <div><dt>Run</dt><dd className="mono">{link('run', t.run_id, { run_id: t.run_id })}</dd></div>
      </dl>

      <h4>Steps</h4>
      <div className="waterfall">
        {rows.map((s, i) => (
          <div key={i} className="wf-row">
            <span className={`wf-name${s.status === 'error' ? ' fail-text' : ''}`}>{s.name}</span>
            <div className="wf-track">
              <div className={`wf-bar${s.status === 'error' ? ' wf-error' : ''}`} style={{ left: `${s.left}%`, width: `${s.width}%` }} />
            </div>
            <span className="wf-dur">{formatMicros(s.duration_us)}</span>
            {s.error && <div className="wf-err">{s.error}</div>}
          </div>
        ))}
      </div>

      {t.soft_faults.length > 0 && (
        <>
          <h4>Accepted with flags</h4>
          <ul className="phase-alarms">
            {t.soft_faults.map((f, i) => <li key={i}><span className="soft-code">{f.code}</span> {f.detail}</li>)}
          </ul>
        </>
      )}

      <h4>Payload as received</h4>
      <pre className="payload">{prettyPayload(t.payload)}</pre>
    </>
  )
}
