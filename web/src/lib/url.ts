import type { Condition, FieldCondition, FieldOp, ViewFilter } from './filter'
import type { TimeRange, Timezone } from './time'
import type { Level, ParseOverride } from './types'
import { b64url, unb64url } from './api'
import { defaultFilter, FIELD_OPS, newCondition, newFieldCondition } from './filter'
import { LEVELS } from './types'

/** Serializable screen state: references and conditions only, never log content (F-7.3). */
export interface SavedView {
  host: string | null
  container: string | null
  filter: ViewFilter
  live: boolean
  collapsed: boolean
  width: number | null
  /** Per-view time range; null inherits the global range (F-2.3). */
  range: TimeRange | null
  parse: ParseOverride | null
  multiline: boolean
}

export interface SavedState {
  range: TimeRange
  tz: Timezone
  views: SavedView[]
}

type CompactCond = [text: string, flags: number]
const F_REGEX = 1
const F_CASE = 2
const F_OFF = 4

function packCond(c: Condition): CompactCond {
  return [c.text, (c.regex ? F_REGEX : 0) | (c.caseSensitive ? F_CASE : 0) | (c.enabled ? 0 : F_OFF)]
}

function unpackCond(x: unknown): Condition | null {
  if (!Array.isArray(x) || typeof x[0] !== 'string')
    return null
  const flags = Number(x[1]) || 0
  return newCondition(x[0], { regex: !!(flags & F_REGEX), caseSensitive: !!(flags & F_CASE), enabled: !(flags & F_OFF) })
}

type CompactField = [key: string, op: FieldOp, value: string, flags: number]

function packField(c: FieldCondition): CompactField {
  return [c.key, c.op, c.value, (c.caseSensitive ? F_CASE : 0) | (c.enabled ? 0 : F_OFF)]
}

function unpackField(x: unknown): FieldCondition | null {
  if (!Array.isArray(x) || typeof x[0] !== 'string' || !FIELD_OPS.includes(x[1]))
    return null
  const c = newFieldCondition(x[0], x[1], typeof x[2] === 'string' ? x[2] : '')
  const flags = Number(x[3]) || 0
  c.caseSensitive = !!(flags & F_CASE)
  c.enabled = !(flags & F_OFF)
  return c
}

const packRange = (r: TimeRange) => (r.kind === 'relative' ? r.minutes : [r.from, r.to])

function unpackRange(r: unknown): TimeRange | null {
  if (typeof r === 'number' && r > 0)
    return { kind: 'relative', minutes: r }
  if (Array.isArray(r) && typeof r[0] === 'string' && typeof r[1] === 'string' && !Number.isNaN(Date.parse(r[0])) && !Number.isNaN(Date.parse(r[1])))
    return { kind: 'absolute', from: r[0], to: r[1] }
  return null
}

const strList = (x: unknown) => (Array.isArray(x) ? x.filter((k): k is string => typeof k === 'string' && k !== '').slice(0, 32) : undefined)

export function cleanParse(p: any): ParseOverride | null {
  if (!p || typeof p !== 'object')
    return null
  const out: ParseOverride = {}
  for (const k of ['levelKeys', 'messageKeys', 'timeKeys'] as const) {
    const l = strList(p[k])
    if (l?.length)
      out[k] = l
  }
  return Object.keys(out).length ? out : null
}

export function encodeState(s: SavedState): string {
  const compact = {
    v: 1,
    r: packRange(s.range),
    z: s.tz === 'utc' ? 'u' : undefined,
    w: s.views.map(v => ({
      h: v.host ?? undefined,
      c: v.container ?? undefined,
      l: v.filter.minLevel === 'trace' ? undefined : v.filter.minLevel,
      i: v.filter.include.length ? v.filter.include.map(packCond) : undefined,
      m: v.filter.includeMode === 'or' ? 'or' : undefined,
      x: v.filter.exclude.length ? v.filter.exclude.map(packCond) : undefined,
      F: v.filter.fields.length ? v.filter.fields.map(packField) : undefined,
      R: v.range ? packRange(v.range) : undefined,
      P: v.parse ? { l: v.parse.levelKeys, m: v.parse.messageKeys, t: v.parse.timeKeys } : undefined,
      M: v.multiline ? undefined : 0,
      n: v.filter.noise.length ? v.filter.noise : undefined,
      o: v.filter.offsetMs || undefined,
      f: v.live ? 1 : undefined,
      k: v.collapsed ? 1 : undefined,
      W: v.width ?? undefined,
    })),
  }
  return b64url(JSON.stringify(compact))
}

/** Decodes state, tolerating missing or malformed parts. Returns null if unusable. */
export function decodeState(s: string): SavedState | null {
  let raw: any
  try {
    raw = JSON.parse(unb64url(s))
  }
  catch {
    return null
  }
  if (!raw || raw.v !== 1 || !Array.isArray(raw.w))
    return null
  const range: TimeRange = unpackRange(raw.r) ?? { kind: 'relative', minutes: 15 }
  const views: SavedView[] = raw.w.slice(0, 200).map((w: any): SavedView => {
    const f = defaultFilter()
    if (LEVELS.includes(w?.l))
      f.minLevel = w.l as Level
    f.include = (Array.isArray(w?.i) ? w.i : []).map(unpackCond).filter(Boolean) as Condition[]
    f.exclude = (Array.isArray(w?.x) ? w.x : []).map(unpackCond).filter(Boolean) as Condition[]
    f.fields = (Array.isArray(w?.F) ? w.F : []).map(unpackField).filter(Boolean) as FieldCondition[]
    f.includeMode = w?.m === 'or' ? 'or' : 'and'
    f.noise = Array.isArray(w?.n) ? w.n.filter((x: unknown) => typeof x === 'string') : []
    f.offsetMs = Number.isFinite(w?.o) ? w.o : 0
    return {
      host: typeof w?.h === 'string' ? w.h : null,
      container: typeof w?.c === 'string' ? w.c : null,
      filter: f,
      live: w?.f === 1,
      collapsed: w?.k === 1,
      width: Number.isFinite(w?.W) ? w.W : null,
      range: unpackRange(w?.R),
      parse: cleanParse(w?.P ? { levelKeys: w.P.l, messageKeys: w.P.m, timeKeys: w.P.t } : null),
      multiline: w?.M !== 0,
    }
  })
  return { range, tz: raw.z === 'u' ? 'utc' : 'local', views }
}

export function readHashState(): SavedState | null {
  const m = /[#&]s=([\w-]+)/.exec(location.hash)
  return m ? decodeState(m[1]!) : null
}

export function writeHashState(s: SavedState) {
  const url = `${location.pathname}${location.search}#s=${encodeState(s)}`
  history.replaceState(history.state, '', url)
}
