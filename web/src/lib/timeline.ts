import type { Line } from './types'
import type { Timezone } from './time'
import { dayKey } from './time'

export interface TimelineSource {
  lines: readonly Line[]
  /** Indices of lines that pass the view's filter, ascending by time. */
  visible: Uint32Array
  /** View offset in microseconds, added to every line's time. */
  offsetUs: number
}

/** Line row: view index v, line index i, corrected time t, delta to previous line d. */
export interface LineRow { k: 'line', v: number, i: number, t: number, d: number | null }
export interface DateRow { k: 'date', t: number }
export interface GapRow { k: 'gap', t: number, d: number }
export type Row = LineRow | DateRow | GapRow

/**
 * Sorts a view's lines by time while keeping output order for equal times.
 * Returns the permutation as indices; the backend already returns lines in
 * order, so this is usually a near no-op.
 */
export function sortedOrder(lines: readonly Line[]): Uint32Array {
  const idx = new Uint32Array(lines.length)
  let sorted = true
  for (let i = 0; i < lines.length; i++) {
    idx[i] = i
    if (i > 0 && lines[i]!.t < lines[i - 1]!.t)
      sorted = false
  }
  if (sorted)
    return idx
  return idx.sort((a, b) => (lines[a]!.t - lines[b]!.t) || (a - b))
}

/**
 * Merges views into one timeline sorted by corrected time; ties are broken
 * by view order, then by each view's output order (F-4.6). Date separators
 * and gap markers are inserted between line rows.
 */
export function buildRows(sources: readonly TimelineSource[], gapUs: number, tz: Timezone): Row[] {
  const rows: Row[] = []
  const pos = sources.map(() => 0)
  let prevT: number | null = null
  let prevDay = -1
  for (;;) {
    let best = -1
    let bestT = 0
    for (let v = 0; v < sources.length; v++) {
      const s = sources[v]!
      const p = pos[v]!
      if (p >= s.visible.length)
        continue
      const t = s.lines[s.visible[p]!]!.t + s.offsetUs
      if (best < 0 || t < bestT) {
        best = v
        bestT = t
      }
    }
    if (best < 0)
      break
    const s = sources[best]!
    const i = s.visible[pos[best]!]!
    pos[best]!++
    const day = dayKey(bestT, tz)
    if (day !== prevDay) {
      rows.push({ k: 'date', t: bestT })
      prevDay = day
    }
    else if (prevT !== null && gapUs > 0 && bestT - prevT >= gapUs) {
      rows.push({ k: 'gap', t: bestT, d: bestT - prevT })
    }
    rows.push({ k: 'line', v: best, i, t: bestT, d: prevT === null ? null : bestT - prevT })
    prevT = bestT
  }
  return rows
}

/** Inserts a line into a time-sorted array, scanning from the end (live lines arrive nearly in order). */
export function insertSorted(lines: Line[], l: Line): void {
  let i = lines.length
  while (i > 0 && lines[i - 1]!.t > l.t)
    i--
  if (i === lines.length)
    lines.push(l)
  else
    lines.splice(i, 0, l)
}

/** Returns true when a line contains value as a field value or in its text. */
export function lineHas(l: Line, value: string, lower: string): boolean {
  if (l.f) {
    for (const [, v] of l.f) {
      if (v === value)
        return true
    }
  }
  return l.r.toLowerCase().includes(lower)
}
