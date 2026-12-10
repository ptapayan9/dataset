import type { ModelMachineSummary as MachineSummary } from '../api/mes'
import { formatDuration, formatPercent } from '../format'

interface Props {
  machines: MachineSummary[]
  selected: string
  onSelect: (machineID: string) => void
}

export function MachineTable({ machines, selected, onSelect }: Props) {
  return (
    <table>
      <thead>
        <tr>
          <th>Machine</th>
          <th className="num">Passed</th>
          <th className="num">Failed</th>
          <th className="num">Pass rate</th>
          <th className="num">Open</th>
          <th className="num">Avg</th>
          <th className="num">p95</th>
        </tr>
      </thead>
      <tbody>
        {machines.map((m) => {
          const done = m.passed + m.failed
          return (
            <tr
              key={m.machine_id}
              className={m.machine_id === selected ? 'selected clickable' : 'clickable'}
              onClick={() => onSelect(m.machine_id === selected ? '' : m.machine_id)}
            >
              <td>{m.machine_id || '(none)'}</td>
              <td className="num pass">{m.passed}</td>
              <td className="num fail">{m.failed}</td>
              <td className="num">{done ? formatPercent(m.passed / done) : '—'}</td>
              <td className="num">{m.open + m.missing_start}</td>
              <td className="num">{m.avg_seconds ? formatDuration(m.avg_seconds) : '—'}</td>
              <td className="num">{m.p95_seconds ? formatDuration(m.p95_seconds) : '—'}</td>
            </tr>
          )
        })}
      </tbody>
    </table>
  )
}
