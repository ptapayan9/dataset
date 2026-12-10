import type { Failure } from '../api'
import { breakdownSegments, formatDuration, humanize } from '../format'

export function BreakdownBar({ failure }: { failure: Failure }) {
  const segments = breakdownSegments(failure.breakdown_seconds)
  return (
    <div className="breakdown">
      <div className="bar" role="img" aria-label={`time breakdown, mostly ${segments[0]?.key ?? 'unknown'}`}>
        {segments.map((s) => (
          <span key={s.key} className={`seg seg-${s.key}`} style={{ width: `${s.pct}%` }} title={`${s.key} ${formatDuration(s.seconds)}`} />
        ))}
      </div>
      <div className="legend">
        {segments.map((s) => (
          <span key={s.key}>
            <i className={`swatch seg-${s.key}`} />
            {humanize(s.key)} {formatDuration(s.seconds)}
          </span>
        ))}
      </div>
    </div>
  )
}
