import type { Line } from './types'
import { describe, expect, it } from 'vitest'
import { parseAnsi, stripAnsi } from './ansi'
import { b64url, unb64url } from './api'
import { compileFilter, defaultFilter, excludePlacement, includePlacement, newCondition, newFieldCondition, pushdownOf } from './filter'
import { exportRows } from './export'
import { fromWorkspace, toWorkspace } from './workspace'
import { formatDelta, formatDuration, formatTime, parseGoDuration } from './time'
import { buildRows } from './timeline'
import { decodeState, encodeState } from './url'

const L = (t: number, r: string, extra: Partial<Line> = {}): Line => ({ t, r, k: 'text', ...extra })

describe('filter placement', () => {
  it('pushes plain excludes, keeps regex local', () => {
    expect(excludePlacement(newCondition('GET /healthz', { caseSensitive: true })).where).toBe('remote')
    expect(excludePlacement(newCondition('healthz')).where).toBe('remote')
    expect(excludePlacement(newCondition('café')).where).toBe('local')
    expect(excludePlacement(newCondition('a.*b', { regex: true })).where).toBe('local')
    expect(excludePlacement(newCondition('(', { regex: true })).where).toBe('off')
    expect(excludePlacement(newCondition('x', { enabled: false })).where).toBe('off')
  })

  it('pushes only a single case-sensitive plain include', () => {
    const f = defaultFilter()
    f.include = [newCondition('abc', { caseSensitive: true })]
    expect(includePlacement(f, f.include[0]!).where).toBe('remote')
    f.include[0]!.caseSensitive = false
    expect(includePlacement(f, f.include[0]!).where).toBe('local')
    f.include = [newCondition('a', { caseSensitive: true }), newCondition('b', { caseSensitive: true })]
    expect(includePlacement(f, f.include[0]!).where).toBe('local')
    expect(pushdownOf(f, []).include).toBeNull()
  })

  it('builds the pushdown including noise presets', () => {
    const f = defaultFilter()
    f.exclude = [newCondition('x'), newCondition('y.*', { regex: true })]
    f.noise = ['hc']
    const p = pushdownOf(f, [{ label: 'hc', exclude: ['GET /healthz'] }, { label: 'off', exclude: ['z'] }])
    expect(p.exclude).toEqual([{ text: 'x', ignoreCase: true }, { text: 'GET /healthz', ignoreCase: false }])
  })
})

describe('compileFilter', () => {
  const lines = [
    L(1, 'GET /healthz 200'),
    L(2, 'user login ok', { lv: 'info' }),
    L(3, 'db timeout', { lv: 'error' }),
    L(4, 'debug noise', { lv: 'debug' }),
    L(5, 'unknown level line'),
  ]
  it('applies level with unknown levels always shown', () => {
    const f = defaultFilter()
    f.minLevel = 'warn'
    expect(lines.filter(compileFilter(f, [])).map(l => l.t)).toEqual([1, 3, 5])
  })
  it('combines includes with AND/OR and case sensitivity', () => {
    const f = defaultFilter()
    f.include = [newCondition('LOGIN'), newCondition('ok')]
    expect(lines.filter(compileFilter(f, [])).map(l => l.t)).toEqual([2])
    f.include[0]!.caseSensitive = true
    expect(lines.filter(compileFilter(f, [])).map(l => l.t)).toEqual([])
    f.includeMode = 'or'
    f.include[0]!.text = 'GET'
    expect(lines.filter(compileFilter(f, [])).map(l => l.t)).toEqual([1, 2])
  })
  it('ignores invalid regex and disabled conditions', () => {
    const f = defaultFilter()
    f.exclude = [newCondition('(', { regex: true }), newCondition('db', { enabled: false }), newCondition('^debug', { regex: true })]
    expect(lines.filter(compileFilter(f, [])).map(l => l.t)).toEqual([1, 2, 3, 5])
  })
})

describe('buildRows', () => {
  const src = (lines: Line[], offsetUs = 0) => ({ lines, visible: Uint32Array.from(lines.keys()), offsetUs })

  it('interleaves views by corrected time with stable ties', () => {
    const a = src([L(10, 'a1'), L(30, 'a2'), L(30, 'a3')])
    const b = src([L(20, 'b1'), L(30, 'b2')])
    const rows = buildRows([a, b], 0, 'utc').filter(r => r.k === 'line')
    expect(rows.map(r => (r.k === 'line' ? `${r.v}:${r.i}` : ''))).toEqual(['0:0', '1:0', '0:1', '0:2', '1:1'])
  })

  it('applies view offsets and inserts gaps and dates', () => {
    const day = Date.UTC(2026, 10, 10, 23, 59, 59) * 1000
    const a = src([L(day, 'x'), L(day + 5_000_000, 'y')])
    const b = src([L(day, 'z')], 2_000_000)
    const rows = buildRows([a, b], 1_000_000, 'utc')
    // z (+2 s offset) crosses midnight: a date row precedes it; y is 3 s later: gap.
    expect(rows.map(r => r.k)).toEqual(['date', 'line', 'date', 'line', 'gap', 'line'])
    const second = rows[3]!
    expect(second.k === 'line' && second.v).toBe(1)
    expect(second.k === 'line' && second.d).toBe(2_000_000)
  })

  it('merges 100k lines quickly', () => {
    const views = Array.from({ length: 5 }, (_, v) => src(Array.from({ length: 20_000 }, (_, i) => L(1e15 + i * 1000 + v * 7, 'x'))))
    const t0 = performance.now()
    const rows = buildRows(views, 1_000_000, 'utc')
    const ms = performance.now() - t0
    expect(rows.filter(r => r.k === 'line').length).toBe(100_000)
    expect(ms).toBeLessThan(1000)
  })
})

describe('url state', () => {
  it('round-trips', () => {
    const f = defaultFilter()
    f.minLevel = 'warn'
    f.include = [newCondition('a', { regex: true, caseSensitive: true })]
    f.exclude = [newCondition('日本', { enabled: false })]
    f.offsetMs = -250
    f.noise = ['hc']
    f.fields = [newFieldCondition('user', 'ne', 'bob')]
    const s = encodeState({
      range: { kind: 'absolute', from: '2026-11-10T00:00:00.000Z', to: '2026-11-10T01:00:00.000Z' },
      tz: 'utc',
      views: [{ host: 'h', container: 'c', filter: f, live: true, collapsed: false, width: 400, range: { kind: 'relative', minutes: 60 }, parse: { levelKeys: ['sev'] }, multiline: false }, { host: null, container: null, filter: defaultFilter(), live: false, collapsed: true, width: null, range: null, parse: null, multiline: true }],
    })
    const d = decodeState(s)!
    expect(d.tz).toBe('utc')
    expect(d.range).toEqual({ kind: 'absolute', from: '2026-11-10T00:00:00.000Z', to: '2026-11-10T01:00:00.000Z' })
    const v = d.views[0]!
    expect([v.host, v.container, v.live, v.width, v.filter.minLevel, v.filter.offsetMs, v.filter.noise]).toEqual(['h', 'c', true, 400, 'warn', -250, ['hc']])
    expect(v.filter.include[0]).toMatchObject({ text: 'a', regex: true, caseSensitive: true, enabled: true })
    expect(v.filter.exclude[0]).toMatchObject({ text: '日本', enabled: false })
    expect(d.views[1]!.collapsed).toBe(true)
    expect(v.range).toEqual({ kind: 'relative', minutes: 60 })
    expect(v.parse).toEqual({ levelKeys: ['sev'] })
    expect([v.multiline, d.views[1]!.multiline, d.views[1]!.range]).toEqual([false, true, null])
    expect(v.filter.fields[0]).toMatchObject({ key: 'user', op: 'ne', value: 'bob', caseSensitive: true })
  })
  it('rejects garbage', () => {
    expect(decodeState('!!!')).toBeNull()
    expect(decodeState(b64url('{"v":2}'))).toBeNull()
  })
  it('base64url handles unicode', () => {
    expect(unb64url(b64url('é日本 /+'))).toBe('é日本 /+')
  })
})

describe('time', () => {
  it('formats', () => {
    expect(formatTime(Date.UTC(2026, 0, 2, 3, 4, 5, 678) * 1000, 'utc')).toBe('03:04:05.678')
    expect(formatDuration(850)).toBe('850 µs')
    expect(formatDuration(2_300_000)).toBe('2.3 s')
    expect(formatDelta(2000)).toBe('+2 ms')
    expect(parseGoDuration('1m30s')).toBe(90_000_000)
    expect(parseGoDuration('500ms')).toBe(500_000)
  })
})

describe('ansi', () => {
  it('parses SGR colors and strips other escapes', () => {
    const segs = parseAnsi('\x1B[31mred\x1B[0m plain \x1B[1;38;5;2mbold\x1B[2K')
    expect(segs.map(s => s.text)).toEqual(['red', ' plain ', 'bold'])
    expect(segs[0]!.fg).toBe('var(--ansi-red)')
    expect(segs[2]!.bold).toBe(true)
    expect(stripAnsi('\x1B[32mok\x1B[0m')).toBe('ok')
  })
})

describe('field conditions', () => {
  const keys = { level: ['level'], message: ['msg'], time: ['ts'] }
  const lines = [
    L(1, '{}', { k: 'json', lv: 'error', m: 'boom', f: [['user', 'Bob'], ['code', '500']] }),
    L(2, '{}', { k: 'json', lv: 'info', m: 'ok', f: [['user', 'alice']] }),
    L(3, 'plain text'),
  ]
  const run = (...c: ReturnType<typeof newFieldCondition>[]) => {
    const f = defaultFilter()
    f.fields = c
    return lines.filter(compileFilter(f, [], keys)).map(l => l.t)
  }
  it('supports every operator', () => {
    expect(run(newFieldCondition('user', 'eq', 'Bob'))).toEqual([1])
    expect(run(newFieldCondition('user', 'ne', 'Bob'))).toEqual([2, 3])
    expect(run(newFieldCondition('code', 'exists'))).toEqual([1])
    expect(run(newFieldCondition('user', 'contains', 'li'))).toEqual([2])
    expect(run(newFieldCondition('code', 'regex', '^5\\d\\d$'))).toEqual([1])
  })
  it('honours case sensitivity and extracted fields', () => {
    const c = newFieldCondition('user', 'eq', 'bob')
    expect(run(c)).toEqual([])
    c.caseSensitive = false
    expect(run(c)).toEqual([1])
    expect(run(newFieldCondition('level', 'eq', 'error'))).toEqual([1])
    expect(run(newFieldCondition('msg', 'contains', 'o'))).toEqual([1, 2])
  })
  it('ignores disabled and invalid conditions', () => {
    const off = newFieldCondition('user', 'eq', 'nobody')
    off.enabled = false
    expect(run(off, newFieldCondition('code', 'regex', '('))).toEqual([1, 2, 3])
  })
})

describe('workspace format', () => {
  it('round-trips through the readable document', () => {
    const f = defaultFilter()
    f.include = [newCondition('x', { regex: true })]
    f.fields = [newFieldCondition('k', 'contains', 'v')]
    f.offsetMs = 12
    const state = {
      range: { kind: 'absolute' as const, from: '2026-11-10T00:00:00.000Z', to: '2026-11-10T01:00:00.000Z' },
      tz: 'local' as const,
      views: [{ host: 'h', container: 'c', filter: f, live: false, collapsed: false, width: null, range: null, parse: null, multiline: false }],
    }
    const doc = JSON.parse(JSON.stringify(toWorkspace(state)))
    expect(doc.views[0].multiline).toBe(false)
    expect(doc.views[0]).not.toHaveProperty('width')
    const back = fromWorkspace(doc)
    expect(back.range).toEqual(state.range)
    const v = back.views[0]!
    expect([v.host, v.container, v.multiline, v.filter.offsetMs]).toEqual(['h', 'c', false, 12])
    expect(v.filter.include[0]).toMatchObject({ text: 'x', regex: true })
    expect(v.filter.fields[0]).toMatchObject({ key: 'k', op: 'contains', value: 'v' })
  })
  it('tolerates hand-edited documents', () => {
    const back = fromWorkspace({ version: 1, views: [{ host: 'h', filter: { minLevel: 'bogus', include: [{ nope: 1 }], fields: [{ key: 'a', op: 'weird' }] } }, 'junk'] })
    expect(back.range).toEqual({ kind: 'relative', minutes: 15 })
    expect(back.views[0]!.filter.minLevel).toBe('trace')
    expect(back.views[0]!.filter.include).toEqual([])
    expect(back.views[0]!.filter.fields).toEqual([])
    expect(back.views[1]!.host).toBeNull()
  })
})

describe('export', () => {
  it('writes text and JSON lines in timeline order', () => {
    const a = { lines: [L(Date.UTC(2026, 0, 1) * 1000, '\x1B[31mred\x1B[0m', { lv: 'error' })], visible: Uint32Array.of(0), offsetUs: 0 }
    const b = { lines: [L(Date.UTC(2026, 0, 1) * 1000 + 5, 'second', { f: [['k', 'v']] })], visible: Uint32Array.of(0), offsetUs: 0 }
    const rows = buildRows([a, b], 0, 'utc')
    const views = [{ host: 'h1', container: 'c1' }, { host: 'h2', container: 'c2' }]
    const text = exportRows(rows, [a, b], views, 'text', 'utc')
    expect(text.count).toBe(2)
    expect(text.body).toBe('2026-01-01 00:00:00.000000 [h1/c1] ERROR red\n2026-01-01 00:00:00.000005 [h2/c2] -     second\n')
    const jsonl = exportRows(rows, [a, b], views, 'jsonl', 'utc').body.trim().split('\n').map(x => JSON.parse(x))
    expect(jsonl[1]).toMatchObject({ host: 'h2', container: 'c2', fields: { k: 'v' }, timeUs: Date.UTC(2026, 0, 1) * 1000 + 5 })
  })
})
