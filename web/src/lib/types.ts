export const LEVELS = ['trace', 'debug', 'info', 'warn', 'error', 'fatal'] as const
export type Level = (typeof LEVELS)[number]

/** A parsed log line as sent by the backend (short keys keep payloads small). */
export interface Line {
  /** Engine timestamp on the local clock, Unix microseconds (host offset applied). */
  t: number
  /** Engine timestamp as reported by the source host (RFC3339). */
  rt?: string
  /** No engine timestamp; time inherited from the previous line. */
  nts?: boolean
  /** Level, or undefined when unknown. */
  lv?: Level
  /** Message; undefined when equal to raw. */
  m?: string
  /** Flattened fields, correlation keys first. */
  f?: [string, string][]
  /** Line body without the engine timestamp. */
  r: string
  /** json | logfmt | text */
  k: 'json' | 'logfmt' | 'text'
  /** Truncated at the line byte limit. */
  tr?: boolean
  /** Service-reported time. */
  st?: string
  /** Number of continuation lines merged into this one (stack traces). */
  n?: number
  /** Live only: continues the previous line of the view. */
  c?: boolean
}

/** Per-view replacement of the configured field names (F-3.6). */
export interface ParseOverride {
  levelKeys?: string[]
  messageKeys?: string[]
  timeKeys?: string[]
}

export interface ApiError {
  code: string
  message: string
  hint?: string
  detail?: string
}

export interface Host {
  id: string
  label: string
  group?: string
  hidden?: boolean
  local?: boolean
  source: 'local' | 'ssh_config' | 'config'
}

export interface Container {
  id: string
  name: string
  image: string
  state: string
  status: string
  created: string
  composeProject?: string
  composeService?: string
}

export interface ClockOffset {
  host: string
  offsetUs: number
  rttUs: number
  source: 'auto' | 'manual' | 'failed'
  measuredAt: string
  error?: ApiError
}

export interface Inspect {
  id: string
  name: string
  state: string
  created: string
  logDriver: string
}

export interface QueryResponse {
  lines: Line[]
  truncated: boolean
  limit: number
  remoteFilter: boolean
  notes: string[]
  clock: ClockOffset
  container?: Inspect
  elapsedMs: number
}

export interface Pattern {
  text: string
  ignoreCase: boolean
}

export interface Pushdown {
  exclude: Pattern[]
  include: Pattern | null
}

export interface AppConfig {
  limits: { maxLinesPerView: number, maxLineBytes: number, queryTimeout: string, liveBufferLines: number }
  timeline: { gapThreshold: string, timezone: 'local' | 'utc' }
  parse: { levelKeys: string[], messageKeys: string[], timeKeys: string[], stripPrefixes: string[], multiline: boolean, multilineContinuation: string, multilineWindow: string }
  correlation: { keys: string[] }
  noise: { label: string, exclude: string[] }[]
  alias: { name: string, match: Record<string, string> }[]
}
