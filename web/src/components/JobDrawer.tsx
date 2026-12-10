import { useEffect } from 'react'
import type { ModelJobAnalytics } from '../api/mes'
import { fetchJob } from '../fetchers'
import { formatDuration, formatPercent, formatTime, humanize } from '../format'
import { usePolling } from '../usePolling'
import { WINDOW_MAX, WINDOW_MIN } from './BreakdownBar'

const POLL_MS = 10000

/** Slide-over with analytics for one job. Esc or the backdrop closes it. */
export function JobDrawer({ jobID, onClose }: { jobID: string; onClose: () => void }) {
  const job = usePolling((signal) => fetchJob(jobID, signal), POLL_MS, [jobID])
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])
  return (
    <div className="drawer-backdrop" onClick={onClose}>
      <section className="drawer" role="dialog" aria-label={`Job ${jobID}`} onClick={(e) => e.stopPropagation()}>
        <header className="drawer-head">
          <div>
            <div className="eyebrow">Job</div>
            <h2>{jobID}</h2>
          </div>
          <button type="button" className="close" onClick={onClose} aria-label="Close">×</button>
        </header>
        {job.error && <div className="banner">{job.error}</div>}
        {job.data ? <JobBody j={job.data} /> : !job.error && <p className="muted-text">Loading…</p>}
      </section>
    </div>
  )
}

function JobBody({ j }: { j: ModelJobAnalytics }) {
  const phaseTotal = j.phase_totals.reduce((a, p) => a + p.total_seconds, 0)
  return (
    <>
      <dl className="facts facts-wide">
        <div><dt>Part</dt><dd className="fact-strong">{j.part_id ?? '—'}</dd></div>
        <div><dt>Customer</dt><dd>{j.customer_id ?? '—'}</dd></div>
        <div><dt>State</dt><dd>{j.state ?? '—'}</dd></div>
        <div><dt>Presses</dt><dd>{j.machines.join(', ') || '—'}</dd></div>
      </dl>

      <div className="kpis kpis-4">
        <div className="kpi"><div className="kpi-value">{j.cycles}</div><div className="kpi-label">Cycles</div></div>
        <div className="kpi"><div className="kpi-value">{formatPercent(j.pass_rate)}</div><div className="kpi-label">Pass rate</div></div>
        <div className="kpi"><div className="kpi-value">{formatDuration(j.cycle_time_seconds.p50)}</div><div className="kpi-label">p50 cycle</div></div>
        <div className="kpi"><div className="kpi-value">{formatDuration(j.cycle_time_seconds.p95)}</div><div className="kpi-label">p95 cycle</div></div>
      </div>

      <h4>Cycle times over the job</h4>
      <CycleChart j={j} />

      {phaseTotal > 0 && (
        <>
          <h4>Where the failed cycles' time went</h4>
          <div className="stack">
            {j.phase_totals.map((p) => (
              <span key={p.phase} className={`seg seg-${p.phase}`} style={{ flexGrow: p.total_seconds }} title={`${humanize(p.phase)} ${formatDuration(p.total_seconds)}`} />
            ))}
          </div>
          <div className="legend">
            {j.phase_totals.map((p) => (
              <span key={p.phase}><i className={`swatch seg-${p.phase}`} />{humanize(p.phase)} <b>{formatPercent(p.total_seconds / phaseTotal)}</b></span>
            ))}
          </div>
        </>
      )}

      <div className="drawer-cols">
        <div>
          <h4>Top alarms</h4>
          {j.top_alarms.length === 0 ? <p className="muted-text">None reported.</p> : (
            <ul className="alarms">
              {j.top_alarms.map((a) => (
                <li key={a.code}><span className="alarm-code">{a.code}</span><span className="alarm-msg">{a.message}</span><b>{a.count}</b></li>
              ))}
            </ul>
          )}
        </div>
        <div>
          <h4>Tool changes</h4>
          {j.tool_changes.length === 0 ? <p className="muted-text">None reported.</p> : (
            <table className="mini">
              <thead><tr><th>Tool</th><th className="num">Changes</th><th className="num">Total</th></tr></thead>
              <tbody>
                {j.tool_changes.map((t) => (
                  <tr key={t.tool_id}><td>{t.tool_id}</td><td className="num">{t.changes}</td><td className="num">{formatDuration(t.total_seconds)}</td></tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </div>

      <h4>Components</h4>
      <table className="mini">
        <thead><tr><th>Component</th><th className="num">Passed</th><th className="num">Failed</th><th className="num">Pass rate</th></tr></thead>
        <tbody>
          {j.components.map((c) => (
            <tr key={c.component_id}>
              <td>{c.component_id}</td><td className="num">{c.passed}</td><td className="num">{c.failed}</td>
              <td className="num">{formatPercent(c.passed / Math.max(1, c.passed + c.failed))}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </>
  )
}

const CHART_H = 140
const CHART_PAD = 18

/** One column per completed cycle, height = duration, with the expected window shaded. */
function CycleChart({ j }: { j: ModelJobAnalytics }) {
  const pts = j.timeline
  if (pts.length === 0) return <p className="muted-text">No completed cycles yet.</p>
  const maxS = Math.max(WINDOW_MAX * 2, ...pts.map((p) => p.duration_seconds))
  const y = (s: number) => CHART_H - CHART_PAD - (s / maxS) * (CHART_H - 2 * CHART_PAD)
  const w = 100 / pts.length
  return (
    <figure className="chart">
      <svg viewBox={`0 0 100 ${CHART_H}`} preserveAspectRatio="none" role="img" aria-label={`${pts.length} cycles`}>
        <rect x="0" width="100" y={y(WINDOW_MAX)} height={y(WINDOW_MIN) - y(WINDOW_MAX)} className="chart-window" />
        {pts.map((p, i) => (
          <rect key={p.cycle_id} x={i * w + w * 0.15} width={Math.max(w * 0.7, 0.4)} y={y(p.duration_seconds)}
            height={CHART_H - CHART_PAD - y(p.duration_seconds)} className={p.status === 'passed' ? 'col-pass' : 'col-fail'} rx="0.4">
            <title>{`${p.cycle_id} · ${p.component_id} on ${p.machine_id}\n${formatDuration(p.duration_seconds)} · ${p.status} · ${formatTime(p.completed_at)}`}</title>
          </rect>
        ))}
      </svg>
      <figcaption className="legend">
        <span><i className="dot dot-pass" /> passed</span>
        <span><i className="dot dot-fail" /> failed</span>
        <span><i className="swatch window-swatch" /> expected 5–15 min</span>
        <span className="chart-range">{formatTime(pts[0].completed_at)} → {formatTime(pts[pts.length - 1].completed_at)}</span>
      </figcaption>
    </figure>
  )
}
