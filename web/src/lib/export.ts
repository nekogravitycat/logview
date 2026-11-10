import type { Row, TimelineSource } from './timeline'
import type { Timezone } from './time'
import type { Line } from './types'
import { stripAnsi } from './ansi'
import { formatDateTime } from './time'

export interface ExportView { host: string | null, container: string | null }

/** One line as a JSON object: corrected time, source, level, message, fields. */
export function lineRecord(l: Line, t: number, view: ExportView) {
  return {
    time: new Date(t / 1000).toISOString(),
    timeUs: t,
    sourceTime: l.rt ?? null,
    host: view.host,
    container: view.container,
    level: l.lv ?? null,
    message: stripAnsi(l.m ?? l.r),
    fields: Object.fromEntries(l.f ?? []),
    raw: l.r,
  }
}

/** Human-readable line: corrected time, source, level, raw text. */
export function lineText(l: Line, t: number, view: ExportView, tz: Timezone) {
  const lvl = (l.lv ?? '-').toUpperCase().padEnd(5)
  return `${formatDateTime(t, tz)} [${view.host}/${view.container}] ${lvl} ${stripAnsi(l.r)}`
}

/**
 * Serializes timeline rows [from, to] (inclusive) in timeline order. Only
 * line rows are exported; date and gap markers are presentation.
 */
export function exportRows(
  rows: readonly Row[], sources: readonly TimelineSource[], views: readonly ExportView[],
  format: 'text' | 'jsonl', tz: Timezone, from = 0, to = rows.length - 1,
): { body: string, count: number } {
  const out: string[] = []
  for (let i = Math.max(0, from); i <= Math.min(to, rows.length - 1); i++) {
    const row = rows[i]!
    if (row.k !== 'line')
      continue
    const l = sources[row.v]!.lines[row.i]!
    const v = views[row.v]!
    out.push(format === 'jsonl' ? JSON.stringify(lineRecord(l, row.t, v)) : lineText(l, row.t, v, tz))
  }
  return { body: out.length ? `${out.join('\n')}\n` : '', count: out.length }
}

/** Saves text as a file through a temporary object URL. */
export function download(name: string, body: string, type: string) {
  const url = URL.createObjectURL(new Blob([body], { type }))
  const a = document.createElement('a')
  a.href = url
  a.download = name
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export function stamp(d = new Date()) {
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}${p(d.getMonth() + 1)}${p(d.getDate())}-${p(d.getHours())}${p(d.getMinutes())}${p(d.getSeconds())}`
}
