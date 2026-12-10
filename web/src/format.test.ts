import { describe, expect, it } from 'vitest'
import { breakdownSegments, formatDeviation, formatDuration, humanize, parseFailure, timelineMax } from './format'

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

describe('parseFailure', () => {
  it('accepts the simulator shape', () => {
    const f = parseFailure({ reason_code: 'cure_overrun', breakdown_seconds: { cure: 900, setup: 60 } })
    expect(f?.reason_code).toBe('cure_overrun')
    expect(f?.breakdown_seconds.cure).toBe(900)
  })
  it('rejects anything else', () => {
    expect(parseFailure(null)).toBeNull()
    expect(parseFailure({ reason_code: 3 })).toBeNull()
    expect(parseFailure({ reason_code: 'x', breakdown_seconds: { a: 'b' } })).toBeNull()
  })
})

describe('timelineMax', () => {
  it('is at least 30 minutes', () => {
    expect(timelineMax([600, 1200])).toBe(1800)
  })
  it('rounds the longest cycle up to the next 5 minutes', () => {
    expect(timelineMax([1694, 2050])).toBe(2100)
  })
  it('handles an empty page', () => {
    expect(timelineMax([])).toBe(1800)
  })
})
