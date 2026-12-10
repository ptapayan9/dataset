import { breakdownSegments, formatDuration, humanize, type Failure } from '../format'

// The expected cycle window (seconds), drawn behind every timeline.
export const WINDOW_MIN = 5 * 60
export const WINDOW_MAX = 15 * 60

const pct = (s: number, max: number) => `${(s / max) * 100}%`

interface Props {
  failure: Failure
  durationSeconds: number
  maxSeconds: number
}

/** One cycle on a shared time axis: where its time went, against the 5–15 min window. */
export function BreakdownBar({ failure, durationSeconds, maxSeconds }: Props) {
  const segments = breakdownSegments(failure.breakdown_seconds)
  return (
    <div className="breakdown">
      <div className="timeline" role="img" aria-label={`${formatDuration(durationSeconds)}, mostly ${humanize(segments[0]?.key ?? 'unknown')}`}>
        <div className="window" style={{ left: pct(WINDOW_MIN, maxSeconds), width: pct(WINDOW_MAX - WINDOW_MIN, maxSeconds) }} />
        <div className="bar" style={{ width: pct(durationSeconds, maxSeconds) }}>
          {segments.map((s) => (
            <span key={s.key} className={`seg seg-${s.key}`} style={{ flexGrow: s.seconds }} title={`${humanize(s.key)} ${formatDuration(s.seconds)}`} />
          ))}
        </div>
      </div>
      <div className="legend">
        {segments.map((s) => (
          <span key={s.key}>
            <i className={`swatch seg-${s.key}`} />
            {humanize(s.key)} <b>{formatDuration(s.seconds)}</b>
          </span>
        ))}
      </div>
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
