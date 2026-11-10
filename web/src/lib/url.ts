import type { Condition, ViewFilter } from './filter'
import type { TimeRange, Timezone } from './time'
import type { Level } from './types'
import { b64url, unb64url } from './api'
import { defaultFilter, newCondition } from './filter'
import { LEVELS } from './types'

/** Serializable screen state: references and conditions only, never log content (F-7.3). */
export interface SavedView {
  host: string | null
  container: string | null
  filter: ViewFilter
  live: boolean
  collapsed: boolean
  width: number | null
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

export function encodeState(s: SavedState): string {
  const compact = {
    v: 1,
    r: s.range.kind === 'relative' ? s.range.minutes : [s.range.from, s.range.to],
    z: s.tz === 'utc' ? 'u' : undefined,
    w: s.views.map(v => ({
      h: v.host ?? undefined,
      c: v.container ?? undefined,
      l: v.filter.minLevel === 'trace' ? undefined : v.filter.minLevel,
      i: v.filter.include.length ? v.filter.include.map(packCond) : undefined,
      m: v.filter.includeMode === 'or' ? 'or' : undefined,
      x: v.filter.exclude.length ? v.filter.exclude.map(packCond) : undefined,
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
  let range: TimeRange = { kind: 'relative', minutes: 15 }
  if (typeof raw.r === 'number' && raw.r > 0)
    range = { kind: 'relative', minutes: raw.r }
  else if (Array.isArray(raw.r) && !Number.isNaN(Date.parse(raw.r[0])) && !Number.isNaN(Date.parse(raw.r[1])))
    range = { kind: 'absolute', from: raw.r[0], to: raw.r[1] }
  const views: SavedView[] = raw.w.slice(0, 200).map((w: any): SavedView => {
    const f = defaultFilter()
    if (LEVELS.includes(w?.l))
      f.minLevel = w.l as Level
    f.include = (Array.isArray(w?.i) ? w.i : []).map(unpackCond).filter(Boolean) as Condition[]
    f.exclude = (Array.isArray(w?.x) ? w.x : []).map(unpackCond).filter(Boolean) as Condition[]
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
