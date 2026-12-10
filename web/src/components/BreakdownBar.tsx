import { useState } from 'react'
import { breakdownSegments, formatDetail, formatDuration, formatTime, humanize, type Failure, type Phase } from '../format'

// The expected cycle window (seconds), drawn behind every timeline.
export const WINDOW_MIN = 5 * 60
export const WINDOW_MAX = 15 * 60

const pct = (s: number, max: number) => `${(s / max) * 100}%`

interface Props {
  failure: Failure
  durationSeconds: number
  maxSeconds: number
}

/** Phases in the order they happened; falls back to bucket totals (largest first). */
function phasesOf(f: Failure): Phase[] {
  if (f.phases && f.phases.length > 0) return f.phases
  return breakdownSegments(f.breakdown_seconds).map((s) => ({
    phase: s.key, seconds: s.seconds, started_at: '', ended_at: '', details: {}, alarms: [],
  }))
}

/** One cycle on a shared time axis. Hover or focus a phase for what the PLC reported. */
export function BreakdownBar({ failure, durationSeconds, maxSeconds }: Props) {
  const phases = phasesOf(failure)
  const [active, setActive] = useState<number | null>(null)
  const shown = active === null ? null : phases[active]
  return (
    <div className="breakdown" onMouseLeave={() => setActive(null)}>
      <div className="timeline">
        <div className="window" style={{ left: pct(WINDOW_MIN, maxSeconds), width: pct(WINDOW_MAX - WINDOW_MIN, maxSeconds) }} />
        <div className="bar" style={{ width: pct(durationSeconds, maxSeconds) }}>
          {phases.map((p, i) => (
            <button
              key={p.phase}
              type="button"
              className={`seg seg-${p.phase}${active === i ? ' seg-active' : ''}${p.alarms.length ? ' seg-alarm' : ''}`}
              style={{ flexGrow: p.seconds }}
              aria-label={`${humanize(p.phase)} ${formatDuration(p.seconds)}${p.alarms.length ? `, ${p.alarms.length} alarms` : ''}`}
              onMouseEnter={() => setActive(i)}
              onFocus={() => setActive(i)}
              onBlur={() => setActive(null)}
            />
          ))}
        </div>
      </div>
      {shown ? <PhaseDetail phase={shown} /> : (
        <div className="legend">
          {phases.map((p, i) => (
            <span key={p.phase} onMouseEnter={() => setActive(i)}>
              <i className={`swatch seg-${p.phase}`} />
              {humanize(p.phase)} <b>{formatDuration(p.seconds)}</b>
              {p.alarms.length > 0 && <em className="alarm-count">{p.alarms.length}</em>}
            </span>
          ))}
        </div>
      )}
    </div>
  )
}

function PhaseDetail({ phase }: { phase: Phase }) {
  const details = Object.entries(phase.details)
  return (
    <div className="phase-detail" role="status">
      <div className="phase-head">
        <i className={`swatch seg-${phase.phase}`} />
        <strong>{humanize(phase.phase)}</strong>
        <span>{formatDuration(phase.seconds)}</span>
        {phase.started_at && <span className="phase-when">{formatTime(phase.started_at)} → {formatTime(phase.ended_at)}</span>}
      </div>
      {details.length > 0 && (
        <dl className="phase-facts">
          {details.map(([k, v]) => {
            const [label, value] = formatDetail(k, v)
            return (
              <div key={k}>
                <dt>{label}</dt>
                <dd>{value}</dd>
              </div>
            )
          })}
        </dl>
      )}
      {phase.alarms.length > 0 && (
        <ul className="phase-alarms">
          {phase.alarms.map((a, i) => (
            <li key={i}>
              <span className="alarm-code">{a.code}</span> {a.message}
              {a.at && <span className="phase-when"> · {formatTime(a.at)}</span>}
            </li>
          ))}
        </ul>
      )}
      {details.length === 0 && phase.alarms.length === 0 && <p className="muted-text">No detail reported by the PLC for this phase.</p>}
    </div>
  )
}

/** Axis labels for the shared timeline: 0, the window edges, and the end. */
export function TimelineScale({ maxSeconds }: { maxSeconds: number }) {
  const ticks = [0, WINDOW_MIN, WINDOW_MAX, maxSeconds]
  return (
    <div className="scale">
      <div className="window-label" style={{ left: pct(WINDOW_MIN, maxSeconds), width: pct(WINDOW_MAX - WINDOW_MIN, maxSeconds) }}>
        expected
      </div>
      {ticks.map((t) => (
        <span key={t} className="tick" style={{ left: pct(t, maxSeconds) }}>
          {Math.round(t / 60)}m
        </span>
      ))}
    </div>
  )
}
