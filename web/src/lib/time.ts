export type Timezone = 'local' | 'utc'

export type TimeRange =
  | { kind: 'relative', minutes: number }
  | { kind: 'absolute', from: string, to: string }

export const RELATIVE_PRESETS = [
  { minutes: 5, label: 'Last 5 minutes' },
  { minutes: 15, label: 'Last 15 minutes' },
  { minutes: 60, label: 'Last 1 hour' },
  { minutes: 360, label: 'Last 6 hours' },
  { minutes: 1440, label: 'Last 24 hours' },
]

/** Resolves a range to absolute ISO instants at the moment of the call. */
export function resolveRange(r: TimeRange, now = Date.now()): { since: string, until: string } {
  if (r.kind === 'relative')
    return { since: new Date(now - r.minutes * 60_000).toISOString(), until: new Date(now + 1000).toISOString() }
  return { since: new Date(r.from).toISOString(), until: new Date(r.to).toISOString() }
}

export function rangeLabel(r: TimeRange, tz: Timezone): string {
  if (r.kind === 'relative')
    return RELATIVE_PRESETS.find(p => p.minutes === r.minutes)?.label ?? `Last ${r.minutes} min`
  const f = (s: string) => formatDateTime(Date.parse(s) * 1000, tz, false)
  return `${f(r.from)} → ${f(r.to)}`
}

const pad = (n: number, w = 2) => String(n).padStart(w, '0')

function parts(us: number, tz: Timezone) {
  const ms = Math.floor(us / 1000)
  const d = new Date(ms)
  const utc = tz === 'utc'
  return {
    y: utc ? d.getUTCFullYear() : d.getFullYear(),
    mo: (utc ? d.getUTCMonth() : d.getMonth()) + 1,
    d: utc ? d.getUTCDate() : d.getDate(),
    h: utc ? d.getUTCHours() : d.getHours(),
    mi: utc ? d.getUTCMinutes() : d.getMinutes(),
    s: utc ? d.getUTCSeconds() : d.getSeconds(),
    ms: ((ms % 1000) + 1000) % 1000,
    us: ((us % 1000) + 1000) % 1000,
  }
}

/** HH:mm:ss.SSS */
export function formatTime(us: number, tz: Timezone): string {
  const p = parts(us, tz)
  return `${pad(p.h)}:${pad(p.mi)}:${pad(p.s)}.${pad(p.ms, 3)}`
}

/** YYYY-MM-DD */
export function formatDate(us: number, tz: Timezone): string {
  const p = parts(us, tz)
  return `${p.y}-${pad(p.mo)}-${pad(p.d)}`
}

/** Day key used to insert date separators. */
export function dayKey(us: number, tz: Timezone): number {
  const p = parts(us, tz)
  return p.y * 10000 + p.mo * 100 + p.d
}

export function formatDateTime(us: number, tz: Timezone, micro = true): string {
  const p = parts(us, tz)
  const frac = micro ? `.${pad(p.ms, 3)}${pad(p.us, 3)}` : ''
  return `${formatDate(us, tz)} ${pad(p.h)}:${pad(p.mi)}:${pad(p.s)}${frac}`
}

export function tzLabel(tz: Timezone): string {
  if (tz === 'utc')
    return 'UTC'
  const off = -new Date().getTimezoneOffset()
  const sign = off >= 0 ? '+' : '-'
  const a = Math.abs(off)
  const name = Intl.DateTimeFormat().resolvedOptions().timeZone
  return `${name} (UTC${sign}${pad(Math.floor(a / 60))}:${pad(a % 60)})`
}

/** Human duration from microseconds: 850 µs, 12 ms, 2.3 s, 4 min 2 s, 3 h 5 min. */
export function formatDuration(us: number): string {
  const a = Math.abs(us)
  const sign = us < 0 ? '-' : ''
  if (a < 1000)
    return `${sign}${Math.round(a)} µs`
  if (a < 1_000_000)
    return `${sign}${Math.round(a / 1000)} ms`
  if (a < 60_000_000)
    return `${sign}${(a / 1_000_000).toFixed(a < 10_000_000 ? 1 : 0)} s`
  if (a < 3_600_000_000) {
    const m = Math.floor(a / 60_000_000)
    const s = Math.round((a % 60_000_000) / 1_000_000)
    return `${sign}${m} min${s ? ` ${s} s` : ''}`
  }
  const h = Math.floor(a / 3_600_000_000)
  const m = Math.round((a % 3_600_000_000) / 60_000_000)
  return `${sign}${h} h${m ? ` ${m} min` : ''}`
}

/** Compact signed delta for the time axis: +2 ms, +1.2 s. */
export function formatDelta(us: number): string {
  return (us >= 0 ? '+' : '') + formatDuration(us)
}

/** Signed offset label: +5.5 s, -120 ms, 0 ms. */
export function formatOffset(us: number): string {
  if (us === 0)
    return '0 ms'
  return (us > 0 ? '+' : '') + formatDuration(us)
}

/** Parses a Go-style duration ("1s", "500ms", "1m30s") to microseconds. */
export function parseGoDuration(s: string): number {
  const re = /(\d+(?:\.\d+)?)(ns|us|µs|ms|s|m|h)/g
  const mult: Record<string, number> = { ns: 0.001, us: 1, µs: 1, ms: 1000, s: 1e6, m: 6e7, h: 3.6e9 }
  let total = 0
  let m: RegExpExecArray | null
  while ((m = re.exec(s)))
    total += Number.parseFloat(m[1]!) * mult[m[2]!]!
  return total
}

/** Value for <input type="datetime-local"> in local time. */
export function toLocalInput(iso: string): string {
  const d = new Date(iso)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}
