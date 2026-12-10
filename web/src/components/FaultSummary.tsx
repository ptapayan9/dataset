import type { ModelFaultCount as FaultCount } from '../api/mes'
import { codeLabels as labels, isHardCode as isHard } from '../codes'


export function FaultSummary({ faults }: { faults: FaultCount[] }) {
  if (faults.length === 0) return <p className="muted">No ingest faults.</p>
  return (
    <ul className="faults">
      {faults.map((f) => (
        <li key={f.code} className={isHard(f.code) ? 'hard' : 'soft'}>
          <span className="mono">{f.code}</span> {labels[f.code] ?? ''} <strong>{f.count.toLocaleString()}</strong>
          <span className="muted"> {isHard(f.code) ? 'rejected' : 'accepted with fallback'}</span>
        </li>
      ))}
    </ul>
  )
}
