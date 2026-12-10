import type { ModelServiceMetrics, ModelShopFloor } from '../api/mes'
import { formatDuration, formatPercent, humanize } from '../format'

interface Props {
  floor?: ModelShopFloor
  service?: ModelServiceMetrics
  onOpenPress: (machineID: string) => void
}

/** Right-hand panel: how the floor is doing, then how the MES itself is doing. */
export function AnalyticsPanel({ floor, service, onOpenPress }: Props) {
  return (
    <aside className="panel" aria-label="Analytics">
      <h3>Shop floor</h3>
      {floor ? <ShopFloor floor={floor} onOpenPress={onOpenPress} /> : <p className="muted-text">Loading…</p>}
      <h3 className="panel-gap">Service health</h3>
      {service ? <ServiceHealth s={service} /> : <p className="muted-text">Loading…</p>}
    </aside>
  )
}

function Kpi({ label, value, hint }: { label: string; value: string; hint?: string }) {
  return (
    <div className="kpi">
      <div className="kpi-value">{value}</div>
      <div className="kpi-label">{label}</div>
      {hint && <div className="kpi-hint">{hint}</div>}
    </div>
  )
}

/** Horizontal bars for a ranked list; bar length is relative to the first item. */
function Ranked({ rows }: { rows: { key: string; label: string; value: number; display: string; swatch?: string; onClick?: () => void }[] }) {
  const max = Math.max(1, ...rows.map((r) => r.value))
  return (
    <ul className="ranked">
      {rows.map((r) => (
        <li key={r.key}>
          <div className="ranked-row">
            {r.onClick ? (
              <button type="button" className="ranked-label link" onClick={r.onClick}>{r.label}</button>
            ) : (
              <span className="ranked-label">{r.swatch && <i className={`swatch ${r.swatch}`} />}{r.label}</span>
            )}
            <span className="ranked-value">{r.display}</span>
          </div>
          <div className="ranked-track"><div className="ranked-fill" style={{ width: `${(r.value / max) * 100}%` }} /></div>
        </li>
      ))}
    </ul>
  )
}

function ShopFloor({ floor, onOpenPress }: { floor: ModelShopFloor; onOpenPress: (m: string) => void }) {
  return (
    <>
      <div className="kpis">
        <Kpi label="Pass rate" value={formatPercent(floor.pass_rate)} hint={`${floor.cycles.toLocaleString()} cycles`} />
        <Kpi label="p50 cycle" value={formatDuration(floor.cycle_time_seconds.p50)} />
        <Kpi label="p95 cycle" value={formatDuration(floor.cycle_time_seconds.p95)} />
      </div>

      <h4>Where time is lost</h4>
      <Ranked rows={floor.phase_totals.map((p) => ({
        key: p.phase, label: humanize(p.phase), value: p.total_seconds,
        display: `${Math.round(p.total_seconds / 3600).toLocaleString()} h`, swatch: `seg-${p.phase}`,
      }))} />

      <h4>Top delay reasons</h4>
      <Ranked rows={floor.top_reasons.map((r) => ({
        key: r.reason_code, label: humanize(r.reason_code), value: r.count,
        display: `${r.count.toLocaleString()} · +${formatDuration(r.avg_overrun_seconds)}`,
      }))} />

      <h4>Presses with most failures</h4>
      <Ranked rows={floor.worst_presses.map((m) => ({
        key: m.machine_id, label: m.machine_id || '(none)', value: m.failed,
        display: `${m.failed.toLocaleString()} · ${formatPercent(m.pass_rate)} pass`, onClick: () => onOpenPress(m.machine_id),
      }))} />

      <h4>Tools costing the most change time</h4>
      <table className="mini">
        <thead><tr><th>Tool</th><th className="num">Changes</th><th className="num">Wait avg</th><th className="num">Worn/broken</th></tr></thead>
        <tbody>
          {floor.tool_changes.map((t) => (
            <tr key={t.tool_id}>
              <td>{t.tool_id}</td>
              <td className="num">{t.changes}</td>
              <td className="num">{formatDuration(t.avg_wait_seconds)}</td>
              <td className="num">{formatPercent(t.broken_or_worn_rate)}</td>
            </tr>
          ))}
        </tbody>
      </table>

      <h4>Top PLC alarms</h4>
      <ul className="alarms">
        {floor.top_alarms.map((a) => (
          <li key={a.code}><span className="alarm-code">{a.code}</span><span className="alarm-msg">{a.message}</span><b>{a.count.toLocaleString()}</b></li>
        ))}
      </ul>
    </>
  )
}

function ServiceHealth({ s }: { s: ModelServiceMetrics }) {
  const lines = s.events.accepted + s.events.duplicates + s.events.rejected
  return (
    <>
      <div className="kpis">
        <Kpi label="Events / s" value={s.events_per_second.toLocaleString()} hint="last minute" />
        <Kpi label="Ingest p95" value={`${Math.round(s.ingest_latency_ms.p95)} ms`} hint={`p50 ${Math.round(s.ingest_latency_ms.p50)} ms`} />
        <Kpi label="Errors" value={formatPercent(s.error_rate)} hint="5xx share" />
      </div>
      <dl className="stats">
        <div><dt>Lines received</dt><dd>{lines.toLocaleString()}</dd></div>
        <div><dt>Accepted</dt><dd>{s.events.accepted.toLocaleString()}</dd></div>
        <div><dt>Duplicates</dt><dd>{s.events.duplicates.toLocaleString()}</dd></div>
        <div><dt>Rejected</dt><dd>{s.events.rejected.toLocaleString()}</dd></div>
        <div><dt>Soft faults</dt><dd>{s.events.soft_faults.toLocaleString()}</dd></div>
        <div><dt>Read p95</dt><dd>{Math.round(s.read_latency_ms.p95)} ms</dd></div>
        <div><dt>Requests / s</dt><dd>{s.requests_per_second.toLocaleString()}</dd></div>
        <div><dt>Uptime</dt><dd>{formatDuration(s.uptime_seconds)}</dd></div>
      </dl>
      <p className="panel-note">Full history in Prometheus at <code>localhost:9090</code> (<code>mes_*</code> metrics).</p>
    </>
  )
}
