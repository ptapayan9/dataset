import { describe, expect, it } from 'vitest'
import { breakdownSegments, formatDeviation, formatDuration, humanize } from './format'

describe('formatDuration', () => {
  it('formats minutes and zero-padded seconds', () => {
    expect(formatDuration(1694)).toBe('28m14s')
    expect(formatDuration(720)).toBe('12m00s')
    expect(formatDuration(45)).toBe('0m45s')
  })
  it('shows hours for long durations', () => {
    expect(formatDuration(3725)).toBe('1h02m05s')
  })
})

describe('formatDeviation', () => {
  it('prefixes over-window time with +', () => {
    expect(formatDeviation(794)).toBe('+13m14s')
  })
  it('shows a dash when on target', () => {
    expect(formatDeviation(0)).toBe('—')
  })
})

describe('breakdownSegments', () => {
  it('sorts buckets largest first with percentages summing to 100', () => {
    const segs = breakdownSegments({ setup: 100, cure: 300, tool_change: 100 })
    expect(segs.map((s) => s.key)).toEqual(['cure', 'setup', 'tool_change'])
    expect(segs.reduce((a, s) => a + s.pct, 0)).toBeCloseTo(100)
    expect(segs[0].pct).toBeCloseTo(60)
  })
  it('returns nothing for an empty breakdown', () => {
    expect(breakdownSegments({})).toEqual([])
  })
})

describe('humanize', () => {
  it('replaces every underscore', () => {
    expect(humanize('material_wait_overrun')).toBe('material wait overrun')
  })
})
