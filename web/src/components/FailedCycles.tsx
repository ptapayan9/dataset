import type { ModelCycle as Cycle } from '../api/mes'
import { formatDeviation, formatDuration, humanize, parseFailure } from '../format'
import { BreakdownBar } from './BreakdownBar'

interface Props {
  cycles: Cycle[]
  canLoadMore: boolean
  onLoadMore: () => void
}

export function FailedCycles({ cycles, canLoadMore, onLoadMore }: Props) {
  if (cycles.length === 0) return <p className="muted">No failed cycles match.</p>
  return (
    <>
      <table>
        <thead>
          <tr>
            <th>Cycle</th>
            <th>Machine</th>
            <th>Job</th>
            <th>Component</th>
            <th className="num">Took</th>
            <th className="num">Over window</th>
            <th>Reason</th>
            <th>Where the time went</th>
          </tr>
        </thead>
        <tbody>
          {cycles.map((c) => {
            const failure = parseFailure(c.failure)
            return (
            <tr key={c.cycle_id}>
              <td className="mono">{c.cycle_id}</td>
              <td>{c.machine_id}</td>
              <td>{c.job_id}</td>
              <td className="nowrap">{c.component_id}</td>
              <td className="num">{c.duration_seconds != null ? formatDuration(c.duration_seconds) : '—'}</td>
              <td className="num fail">{formatDeviation(c.deviation_seconds ?? 0)}</td>
              <td>{failure ? humanize(failure.reason_code) : '—'}</td>
              <td>{failure ? <BreakdownBar failure={failure} /> : <span className="muted">not reported</span>}</td>
            </tr>
            )
          })}
        </tbody>
      </table>
      {canLoadMore && (
        <button className="more" onClick={onLoadMore}>
          Show more
        </button>
      )}
    </>
  )
}
