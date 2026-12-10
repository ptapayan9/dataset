import type { ModelCycle as Cycle } from '../api/mes'
import { breakdownSegments, formatDeviation, formatDuration, humanize, parseFailure, timelineMax } from '../format'
import { BreakdownBar, TimelineScale } from './BreakdownBar'

interface Props {
  cycles: Cycle[]
  canLoadMore: boolean
  onLoadMore: () => void
  onOpenJob: (jobID: string) => void
}

export function FailedCycles({ cycles, canLoadMore, onLoadMore, onOpenJob }: Props) {
  if (cycles.length === 0) return <p className="empty">No failed cycles match.</p>
  const max = timelineMax(cycles.map((c) => c.duration_seconds ?? 0))
  return (
    <>
      <div className="cycle-list">
        <div className="cycle-head">
          <span>Cycle</span>
          <TimelineScale maxSeconds={max} />
        </div>
        {cycles.map((c) => {
          const failure = parseFailure(c.failure)
          const dominant = failure ? breakdownSegments(failure.breakdown_seconds)[0]?.key : undefined
          return (
            <article key={c.cycle_id} className="cycle-card">
              <div className="cycle-info">
                <div className="cycle-top">
                  <span className="took">{c.duration_seconds != null ? formatDuration(c.duration_seconds) : '—'}</span>
                  <span className="over">{formatDeviation(c.deviation_seconds ?? 0)} over</span>
                </div>
                <dl className="facts">
                  <div>
                    <dt>Press</dt>
                    <dd className="fact-strong">{c.machine_id}</dd>
                  </div>
                  <div>
                    <dt>Job</dt>
                    <dd>
                      <button type="button" className="job-link" onClick={() => onOpenJob(c.job_id)}>
                        {c.job_id} <span aria-hidden="true">›</span>
                      </button>
                    </dd>
                  </div>
                  <div>
                    <dt>Part</dt>
                    <dd className="fact-strong">{c.component_id}</dd>
                  </div>
                </dl>
                <div className="cycle-foot">
                  {failure ? (
                    <span className="reason">
                      <i className={`swatch seg-${dominant}`} />
                      {humanize(failure.reason_code)}
                    </span>
                  ) : (
                    <span className="reason muted-text">reason not reported</span>
                  )}
                  <span className="cycle-id">{c.cycle_id}</span>
                </div>
              </div>
              <div className="cycle-chart">
                {failure && c.duration_seconds != null ? (
                  <BreakdownBar failure={failure} durationSeconds={c.duration_seconds} maxSeconds={max} />
                ) : (
                  <span className="muted-text">no breakdown reported</span>
                )}
              </div>
            </article>
          )
        })}
      </div>
      {canLoadMore && (
        <button className="more" onClick={onLoadMore}>
          Show more
        </button>
      )}
    </>
  )
}
