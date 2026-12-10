import type { ModelSummary as Summary } from '../api/mes'
import { formatPercent } from '../format'

export function SummaryTiles({ summary }: { summary: Summary }) {
  const tiles = [
    { label: 'Total cycles', value: summary.total.toLocaleString() },
    { label: 'Passed', value: summary.passed.toLocaleString(), tone: 'pass' },
    { label: 'Failed', value: summary.failed.toLocaleString(), tone: 'fail' },
    { label: 'Pass rate', value: formatPercent(summary.pass_rate) },
    { label: 'Open / missing start', value: `${summary.open} / ${summary.missing_start}` },
  ]
  return (
    <div className="tiles">
      {tiles.map((t) => (
        <div key={t.label} className={`tile ${t.tone ?? ''}`}>
          <div className="tile-value">{t.value}</div>
          <div className="tile-label">
            {t.tone && <i className={`dot dot-${t.tone}`} aria-hidden="true" />}
            {t.label}
          </div>
        </div>
      ))}
    </div>
  )
}
