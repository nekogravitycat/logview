import type { Condition, FieldCondition, ViewFilter } from './filter'
import type { TimeRange } from './time'
import type { SavedState, SavedView } from './url'
import { defaultFilter, FIELD_OPS, newCondition, newFieldCondition } from './filter'
import { LEVELS } from './types'
import { cleanParse } from './url'

/**
 * Workspace file format (version 1), stored as TOML by the backend. It is a
 * readable form of SavedState: references and conditions only.
 */
export interface WorkspaceDoc {
  version: 1
  tz: 'local' | 'utc'
  range: WsRange
  views: WsView[]
}

type WsRange = { minutes: number } | { from: string, to: string }

interface WsView {
  host?: string
  container?: string
  live?: boolean
  collapsed?: boolean
  width?: number
  range?: WsRange
  multiline?: boolean
  parse?: { levelKeys?: string[], messageKeys?: string[], timeKeys?: string[] }
  filter: {
    minLevel: string
    includeMode: 'and' | 'or'
    include: WsCond[]
    exclude: WsCond[]
    fields: WsField[]
    noise: string[]
    offsetMs: number
  }
}

interface WsCond { text: string, regex: boolean, caseSensitive: boolean, enabled: boolean }
interface WsField { key: string, op: string, value: string, caseSensitive: boolean, enabled: boolean }

const toRange = (r: TimeRange): WsRange => (r.kind === 'relative' ? { minutes: r.minutes } : { from: r.from, to: r.to })

function fromRange(x: any): TimeRange | null {
  if (x && typeof x.minutes === 'number' && x.minutes > 0)
    return { kind: 'relative', minutes: x.minutes }
  if (x && typeof x.from === 'string' && typeof x.to === 'string' && !Number.isNaN(Date.parse(x.from)) && !Number.isNaN(Date.parse(x.to)))
    return { kind: 'absolute', from: x.from, to: x.to }
  return null
}

const cond = (c: Condition): WsCond => ({ text: c.text, regex: c.regex, caseSensitive: c.caseSensitive, enabled: c.enabled })

export function toWorkspace(s: SavedState): WorkspaceDoc {
  return {
    version: 1,
    tz: s.tz,
    range: toRange(s.range),
    views: s.views.map((v): WsView => ({
      host: v.host ?? undefined,
      container: v.container ?? undefined,
      live: v.live || undefined,
      collapsed: v.collapsed || undefined,
      width: v.width ?? undefined,
      range: v.range ? toRange(v.range) : undefined,
      multiline: v.multiline ? undefined : false,
      parse: v.parse ?? undefined,
      filter: {
        minLevel: v.filter.minLevel,
        includeMode: v.filter.includeMode,
        include: v.filter.include.map(cond),
        exclude: v.filter.exclude.map(cond),
        fields: v.filter.fields.map(f => ({ key: f.key, op: f.op, value: f.value, caseSensitive: f.caseSensitive, enabled: f.enabled })),
        noise: v.filter.noise,
        offsetMs: v.filter.offsetMs,
      },
    })),
  }
}

const bool = (x: unknown, d: boolean) => (typeof x === 'boolean' ? x : d)
const arr = (x: unknown): any[] => (Array.isArray(x) ? x : [])

function fromCond(x: any): Condition | null {
  if (!x || typeof x.text !== 'string')
    return null
  return newCondition(x.text, { regex: bool(x.regex, false), caseSensitive: bool(x.caseSensitive, false), enabled: bool(x.enabled, true) })
}

function fromField(x: any): FieldCondition | null {
  if (!x || typeof x.key !== 'string' || !FIELD_OPS.includes(x.op))
    return null
  const c = newFieldCondition(x.key, x.op, typeof x.value === 'string' ? x.value : String(x.value ?? ''))
  c.caseSensitive = bool(x.caseSensitive, true)
  c.enabled = bool(x.enabled, true)
  return c
}

/** Converts a workspace document (possibly hand-edited) into screen state, tolerating gaps. */
export function fromWorkspace(doc: any): SavedState {
  const views = arr(doc?.views).slice(0, 200).map((w: any): SavedView => {
    const f: ViewFilter = defaultFilter()
    const wf = w?.filter ?? {}
    if (LEVELS.includes(wf.minLevel))
      f.minLevel = wf.minLevel
    f.includeMode = wf.includeMode === 'or' ? 'or' : 'and'
    f.include = arr(wf.include).map(fromCond).filter(Boolean) as Condition[]
    f.exclude = arr(wf.exclude).map(fromCond).filter(Boolean) as Condition[]
    f.fields = arr(wf.fields).map(fromField).filter(Boolean) as FieldCondition[]
    f.noise = arr(wf.noise).filter((x): x is string => typeof x === 'string')
    f.offsetMs = Number.isFinite(wf.offsetMs) ? wf.offsetMs : 0
    return {
      host: typeof w?.host === 'string' ? w.host : null,
      container: typeof w?.container === 'string' ? w.container : null,
      live: bool(w?.live, false),
      collapsed: bool(w?.collapsed, false),
      width: Number.isFinite(w?.width) ? w.width : null,
      range: fromRange(w?.range),
      multiline: bool(w?.multiline, true),
      parse: cleanParse(w?.parse),
      filter: f,
    }
  })
  return {
    tz: doc?.tz === 'utc' ? 'utc' : 'local',
    range: fromRange(doc?.range) ?? { kind: 'relative', minutes: 15 },
    views,
  }
}

/** Removes undefined values so JSON and TOML stay clean. */
export function clean<T>(x: T): T {
  return JSON.parse(JSON.stringify(x))
}
