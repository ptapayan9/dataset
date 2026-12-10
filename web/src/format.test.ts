import { describe, expect, it } from 'vitest'
import { breakdownSegments, formatDeviation, formatDuration, humanize, parseFailure, timelineMax, formatDetail, formatBytes, formatMicros, waterfall, prettyPayload } from './format'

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

describe('parseFailure phases', () => {
  const base = { reason_code: 'tool_change_overrun', breakdown_seconds: { tool_change: 900 } }
  it('keeps valid phases in order', () => {
    const f = parseFailure({
      ...base,
      phases: [
        { phase: 'setup', seconds: 60, started_at: 'a', ended_at: 'b', details: { program: 'P-1' }, alarms: [] },
        { phase: 'tool_change', seconds: 900, started_at: 'b', ended_at: 'c', details: {}, alarms: [{ code: 'TC-204', message: 'clamp', at: 'b' }] },
      ],
    })
    expect(f?.phases?.map((p) => p.phase)).toEqual(['setup', 'tool_change'])
    expect(f?.phases?.[1].alarms[0].code).toBe('TC-204')
  })
  it('drops malformed phases but keeps the failure', () => {
    const f = parseFailure({ ...base, phases: [{ phase: 3 }, 'x'] })
    expect(f?.reason_code).toBe('tool_change_overrun')
    expect(f?.phases).toEqual([])
  })
})

describe('formatDetail', () => {
  it('formats seconds, timestamps, temperatures and plain values', () => {
    expect(formatDetail('tool_wait_seconds', 325)).toEqual(['tool wait', '5m25s'])
    expect(formatDetail('temp_actual_c', 172.4)).toEqual(['temp actual', '172.4 °C'])
    expect(formatDetail('pressure_actual_bar', 6.6)).toEqual(['pressure actual', '6.6 bar'])
    expect(formatDetail('requested_at', '2026-07-05T19:12:57Z')[1]).toMatch(/19:12|\d{1,2}:\d{2}/)
    expect(formatDetail('reason', 'broken')).toEqual(['reason', 'broken'])
  })
})

describe('formatBytes', () => {
  it('uses decimal units', () => {
    expect(formatBytes(0)).toBe('0 B')
    expect(formatBytes(999)).toBe('999 B')
    expect(formatBytes(1500)).toBe('1.5 kB')
    expect(formatBytes(2_340_000)).toBe('2.3 MB')
    expect(formatBytes(5_100_000_000)).toBe('5.1 GB')
  })
})

describe('formatMicros', () => {
  it('switches to ms above 1000 µs', () => {
    expect(formatMicros(35.2)).toBe('35 µs')
    expect(formatMicros(2140)).toBe('2.1 ms')
    expect(formatMicros(0)).toBe('—')
  })
})

describe('waterfall', () => {
  it('positions spans as % of the trace duration', () => {
    const rows = waterfall([{ name: 'parse', start_us: 0, duration_us: 100, status: 'ok', error: '' }, { name: 'store', start_us: 250, duration_us: 750, status: 'error', error: 'x' }], 1000)
    expect(rows[0]).toMatchObject({ left: 0, width: 10 })
    expect(rows[1]).toMatchObject({ left: 25, width: 75 })
  })
  it('keeps a tiny span visible', () => {
    expect(waterfall([{ name: 'a', start_us: 0, duration_us: 0, status: 'ok', error: '' }], 1000)[0].width).toBeGreaterThan(0)
  })
})

describe('prettyPayload', () => {
  it('indents valid JSON and leaves broken lines as they are', () => {
    expect(prettyPayload('{"a":1}')).toBe('{\n  "a": 1\n}')
    expect(prettyPayload('{"xid":')).toBe('{"xid":')
  })
})
