import type { Level, Line, Pattern, Pushdown } from './types'
import { LEVELS } from './types'

export interface Condition {
  id: string
  text: string
  regex: boolean
  caseSensitive: boolean
  enabled: boolean
}

export interface ViewFilter {
  minLevel: Level
  include: Condition[]
  includeMode: 'and' | 'or'
  exclude: Condition[]
  /** Labels of enabled noise presets from the config file. */
  noise: string[]
  /** Manual view offset, milliseconds. */
  offsetMs: number
}

export function defaultFilter(): ViewFilter {
  return { minLevel: 'trace', include: [], includeMode: 'and', exclude: [], noise: [], offsetMs: 0 }
}

let seq = 0
export function newCondition(text = '', opts: Partial<Condition> = {}): Condition {
  return { id: `c${Date.now().toString(36)}${(seq++).toString(36)}`, text, regex: false, caseSensitive: false, enabled: true, ...opts }
}

export type Placement = { where: 'remote', reason: string } | { where: 'local', reason: string } | { where: 'off', reason: string }

const isAscii = (s: string) => !/[^\x00-\x7F]/.test(s)

/** Validates a condition; returns an error message or null. */
export function conditionError(c: Condition): string | null {
  if (!c.regex)
    return null
  try {
    new RegExp(c.text, c.caseSensitive ? 'u' : 'iu')
    return null
  }
  catch (e) {
    return (e as Error).message.replace(/^Invalid regular expression: /, '')
  }
}

function active(c: Condition) {
  return c.enabled && c.text !== '' && conditionError(c) === null
}

/** Where an exclude condition is evaluated, with the reason shown in the UI. */
export function excludePlacement(c: Condition): Placement {
  if (!c.enabled)
    return { where: 'off', reason: 'Disabled.' }
  if (c.text === '')
    return { where: 'off', reason: 'Empty.' }
  if (conditionError(c))
    return { where: 'off', reason: 'Invalid regular expression; not applied.' }
  if (c.regex)
    return { where: 'local', reason: 'Regular expressions run locally: remote grep -E/-P syntax differs from JavaScript regex and would give different results.' }
  if (/[\r\n]/.test(c.text))
    return { where: 'local', reason: 'Line breaks cannot be sent to remote grep.' }
  if (!c.caseSensitive && !isAscii(c.text))
    return { where: 'local', reason: 'Case-insensitive matching of non-ASCII text differs between grep and the browser.' }
  return { where: 'remote', reason: 'Plain-string exclude runs on the remote host (grep -v -F), reducing transfer.' }
}

/** Where include conditions are evaluated; only one active case-sensitive plain string is pushed down. */
export function includePlacement(f: ViewFilter, c: Condition): Placement {
  if (!c.enabled)
    return { where: 'off', reason: 'Disabled.' }
  if (c.text === '')
    return { where: 'off', reason: 'Empty.' }
  if (conditionError(c))
    return { where: 'off', reason: 'Invalid regular expression; not applied.' }
  if (c.regex)
    return { where: 'local', reason: 'Regular expressions run locally: remote grep syntax differs from JavaScript regex.' }
  const n = f.include.filter(active).length
  if (n > 1)
    return { where: 'local', reason: 'Several include conditions combine locally; grep cannot express AND/OR across them with the same semantics.' }
  if (!c.caseSensitive)
    return { where: 'local', reason: 'Only case-sensitive includes are pushed down. Toggle "Aa" to run it on the remote host.' }
  if (/[\r\n]/.test(c.text))
    return { where: 'local', reason: 'Line breaks cannot be sent to remote grep.' }
  return { where: 'remote', reason: 'Single case-sensitive plain-string include runs on the remote host (grep -F).' }
}

/** Builds the pushdown sent to the backend. Changes to it require a re-query. */
export function pushdownOf(f: ViewFilter, noise: { label: string, exclude: string[] }[]): Pushdown {
  const exclude: Pattern[] = []
  for (const c of allExcludes(f, noise)) {
    if (excludePlacement(c).where === 'remote')
      exclude.push({ text: c.text, ignoreCase: !c.caseSensitive })
  }
  let include: Pattern | null = null
  for (const c of f.include) {
    if (includePlacement(f, c).where === 'remote')
      include = { text: c.text, ignoreCase: false }
  }
  return { exclude, include }
}

/** Exclude conditions including enabled noise presets (case-sensitive plain strings). */
export function allExcludes(f: ViewFilter, noise: { label: string, exclude: string[] }[]): Condition[] {
  const out = [...f.exclude]
  for (const n of noise) {
    if (!f.noise.includes(n.label))
      continue
    n.exclude.forEach((text, i) => out.push({ id: `noise:${n.label}:${i}`, text, regex: false, caseSensitive: true, enabled: true }))
  }
  return out
}

type Matcher = (s: string) => boolean

function compile(c: Condition): Matcher {
  if (c.regex) {
    const re = new RegExp(c.text, c.caseSensitive ? 'u' : 'iu')
    return s => re.test(s)
  }
  if (c.caseSensitive)
    return s => s.includes(c.text)
  const needle = c.text.toLowerCase()
  return s => s.toLowerCase().includes(needle)
}

const levelRank: Record<string, number> = Object.fromEntries(LEVELS.map((l, i) => [l, i]))

/**
 * Compiles a view's filter into a predicate. Pushed-down conditions are
 * evaluated again here, which is harmless and keeps semantics identical
 * whichever side ran them. Unknown levels are never hidden by the level filter.
 */
export function compileFilter(f: ViewFilter, noise: { label: string, exclude: string[] }[]): (l: Line) => boolean {
  const min = levelRank[f.minLevel] ?? 0
  const inc = f.include.filter(active).map(compile)
  const exc = allExcludes(f, noise).filter(active).map(compile)
  const any = f.includeMode === 'or'
  if (min === 0 && inc.length === 0 && exc.length === 0)
    return () => true
  return (l) => {
    if (min > 0 && l.lv && levelRank[l.lv]! < min)
      return false
    const s = l.r
    for (const m of exc) {
      if (m(s))
        return false
    }
    if (inc.length === 0)
      return true
    return any ? inc.some(m => m(s)) : inc.every(m => m(s))
  }
}

/** Counts active conditions for the header summary. */
export function filterSummary(f: ViewFilter) {
  return {
    include: f.include.filter(active).length,
    exclude: f.exclude.filter(active).length + f.noise.length,
    invalid: [...f.include, ...f.exclude].filter(c => c.enabled && conditionError(c)).length,
  }
}
