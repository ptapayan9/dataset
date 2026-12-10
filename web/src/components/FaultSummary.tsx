import type { ModelFaultCount as FaultCount } from '../api/mes'

// Labels for the service's codes (internal/plc/errors.go).
const labels: Record<string, string> = {
  'MES-PLC-001': 'malformed JSON',
  'MES-PLC-002': 'missing field',
  'MES-PLC-003': 'wrong type',
  'MES-PLC-004': 'negative quantity',
  'MES-PLC-005': 'bad timestamp',
  'MES-PLC-006': 'unknown event type',
  'MES-PLC-008': 'duplicate conflict',
  'MES-PLC-009': 'unstorable value (NUL or over-long id)',
  'MES-PLC-101': 'machine_id missing',
  'MES-PLC-102': 'part mismatch',
  'MES-PLC-103': 'customer mismatch',
  'MES-PLC-104': 'cycle time mismatch',
}

const isHard = (code: string) => Number(code.slice(-3)) < 100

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
