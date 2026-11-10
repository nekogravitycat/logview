import type { ViewFilter } from '@/lib/filter'
import type { TimeRange, Timezone } from '@/lib/time'
import type { ApiError, Inspect, Line } from '@/lib/types'
import type { SavedState } from '@/lib/url'
import { defineStore } from 'pinia'
import { computed, markRaw, reactive, ref, shallowReactive, watch } from 'vue'
import { api, b64url, errorOf } from '@/lib/api'
import { defaultFilter, pushdownOf } from '@/lib/filter'
import { resolveRange } from '@/lib/time'
import { useConfigStore } from './config'
import { useHostsStore } from './hosts'

export interface ViewState {
  id: string
  host: string | null
  container: string | null
  filter: ViewFilter
  live: boolean
  collapsed: boolean
  /** Fixed column width in px, or null for automatic. */
  width: number | null
}

export type LiveState = 'off' | 'connecting' | 'live' | 'reconnecting' | 'ended' | 'error'

export interface ViewData {
  status: 'idle' | 'loading' | 'ok' | 'error'
  error: ApiError | null
  /** Time-sorted lines; markRaw'd, mutated in place, signalled by version. */
  lines: Line[]
  version: number
  truncated: boolean
  limit: number
  remoteFilter: boolean
  notes: string[]
  container: Inspect | null
  elapsedMs: number
  /** Local-clock µs up to which the last query covered; live resumes here. */
  coveredUntil: number
  /** Bumped per successful query so live reconnects after it. */
  generation: number
  live: LiveState
  liveError: ApiError | null
  /** Lines dropped from the front because the live buffer was full. */
  dropped: number
}

function newData(): ViewData {
  return shallowReactive({
    status: 'idle', error: null, lines: markRaw([]), version: 0, truncated: false, limit: 0,
    remoteFilter: false, notes: [], container: null, elapsedMs: 0, coveredUntil: 0, generation: 0,
    live: 'off', liveError: null, dropped: 0,
  }) as ViewData
}

let nextId = 1
const genId = () => `v${(nextId++).toString(36)}`

export const useViewsStore = defineStore('views', () => {
  const cfg = useConfigStore()
  const hostsStore = useHostsStore()

  const views = ref<ViewState[]>([])
  const data = reactive<Record<string, ViewData>>({})
  const range = ref<TimeRange>({ kind: 'relative', minutes: 15 })
  const tz = ref<Timezone>('local')
  /** Bumped by the refresh button to re-run every query. */
  const refreshTick = ref(0)

  function dataOf(id: string): ViewData {
    return (data[id] ??= newData())
  }

  function add(partial: Partial<Omit<ViewState, 'id'>> = {}, at?: number): ViewState {
    const v: ViewState = {
      id: genId(), host: null, container: null, filter: defaultFilter(), live: false, collapsed: false, width: null, ...partial,
    }
    if (at === undefined)
      views.value.push(v)
    else
      views.value.splice(at, 0, v)
    dataOf(v.id)
    return views.value.find(x => x.id === v.id)!
  }

  function remove(id: string) {
    const i = views.value.findIndex(v => v.id === id)
    if (i >= 0)
      views.value.splice(i, 1)
    aborts.get(id)?.abort()
    delete data[id]
  }

  function duplicate(id: string) {
    const i = views.value.findIndex(v => v.id === id)
    const v = views.value[i]
    if (!v)
      return
    const copy = JSON.parse(JSON.stringify(v)) as ViewState
    add({ host: copy.host, container: copy.container, filter: copy.filter, live: copy.live, width: copy.width }, i + 1)
  }

  function move(id: string, to: number) {
    const from = views.value.findIndex(v => v.id === id)
    if (from < 0 || to < 0 || to >= views.value.length || from === to)
      return
    const [v] = views.value.splice(from, 1)
    views.value.splice(to, 0, v!)
  }

  /** Copies one view's filter (except its offset) to all other views. */
  function applyFilterToAll(id: string) {
    const src = views.value.find(v => v.id === id)
    if (!src)
      return
    for (const v of views.value) {
      if (v.id === id)
        continue
      const f = JSON.parse(JSON.stringify(src.filter)) as ViewFilter
      f.offsetMs = v.filter.offsetMs
      v.filter = f
    }
  }

  function setAllLive(on: boolean) {
    for (const v of views.value) v.live = on && !!v.container
  }

  const anyLive = computed(() => views.value.some(v => v.live))

  // ── Queries ──────────────────────────────────────────────

  const aborts = new Map<string, AbortController>()

  function queryKey(v: ViewState) {
    if (!v.host || !v.container)
      return null
    return JSON.stringify([
      v.host, v.container, range.value, refreshTick.value, hostsStore.clockVersion[v.host] ?? 0,
      pushdownOf(v.filter, cfg.config.noise),
    ])
  }

  async function runQuery(v: ViewState) {
    const d = dataOf(v.id)
    aborts.get(v.id)?.abort()
    if (!v.host || !v.container) {
      Object.assign(d, { status: 'idle', error: null, lines: markRaw([]), version: d.version + 1, truncated: false, container: null })
      return
    }
    const ctl = new AbortController()
    aborts.set(v.id, ctl)
    d.status = 'loading'
    const { since, until } = resolveRange(range.value)
    const host = v.host
    try {
      const res = await api.query({
        host, container: v.container, since, until,
        limit: cfg.config.limits.maxLinesPerView, pushdown: pushdownOf(v.filter, cfg.config.noise),
      }, ctl.signal)
      if (ctl.signal.aborted)
        return
      // Stable sort keeps docker's output order for equal timestamps.
      const lines = res.lines
      for (let i = 1; i < lines.length; i++) {
        if (lines[i]!.t < lines[i - 1]!.t) {
          lines.sort((a, b) => a.t - b.t)
          break
        }
      }
      hostsStore.noteClock(host, res.clock)
      hostsStore.addRecent(host, v.container)
      Object.assign(d, {
        status: 'ok', error: null, lines: markRaw(lines), version: d.version + 1, truncated: res.truncated,
        limit: res.limit, remoteFilter: res.remoteFilter, notes: res.notes, container: res.container ?? null,
        elapsedMs: res.elapsedMs, coveredUntil: Date.parse(until) * 1000, generation: d.generation + 1, dropped: 0,
      })
    }
    catch (e) {
      if ((e as Error).name === 'AbortError')
        return
      Object.assign(d, { status: 'error', error: errorOf(e), lines: markRaw([]), version: d.version + 1, container: null })
    }
  }

  // One debounced query per view whenever its key changes.
  const timers = new Map<string, number>()
  watch(
    () => views.value.map(v => [v.id, queryKey(v)] as const),
    (now, before) => {
      const prev = new Map(before ?? [])
      for (const [id, key] of now) {
        if (prev.get(id) === key && dataOf(id).status !== 'idle')
          continue
        clearTimeout(timers.get(id))
        timers.set(id, window.setTimeout(() => {
          const v = views.value.find(x => x.id === id)
          if (v)
            runQuery(v)
        }, 250))
      }
    },
    { deep: true, immediate: true },
  )

  // ── Live (one SSE connection for all live views) ──────────

  let es: EventSource | null = null
  let reconnectTimer = 0
  let liveSig = ''

  const liveSpecs = computed(() => views.value
    .filter(v => v.live && v.host && v.container && data[v.id]?.status === 'ok')
    .map(v => ({
      id: v.id, host: v.host!, container: v.container!,
      pushdown: pushdownOf(v.filter, cfg.config.noise),
      gen: data[v.id]!.generation,
    })))

  function closeLive() {
    clearTimeout(reconnectTimer)
    es?.close()
    es = null
  }

  function connectLive() {
    closeLive()
    const specs = liveSpecs.value
    for (const v of views.value) {
      const d = data[v.id]
      if (d && !specs.some(s => s.id === v.id))
        d.live = 'off'
    }
    if (specs.length === 0)
      return
    const q = {
      views: specs.map((s) => {
        const d = dataOf(s.id)
        const last = d.lines.length ? d.lines[d.lines.length - 1]!.t : 0
        const since = Math.max(last, d.coveredUntil - 1_000_000)
        return { id: s.id, host: s.host, container: s.container, pushdown: s.pushdown, since: new Date(since / 1000).toISOString() }
      }),
    }
    for (const s of specs) {
      const d = dataOf(s.id)
      if (d.live !== 'reconnecting')
        d.live = 'connecting'
    }
    const src = new EventSource(`/api/follow?q=${b64url(JSON.stringify(q))}`)
    es = src
    src.addEventListener('lines', (ev) => {
      const b = JSON.parse((ev as MessageEvent).data) as { v: string, lines: Line[], dropped?: number }
      appendLive(b.v, b.lines, b.dropped ?? 0)
    })
    src.addEventListener('status', (ev) => {
      const st = JSON.parse((ev as MessageEvent).data) as { v: string, state: LiveState, error?: ApiError }
      const d = data[st.v]
      if (!d)
        return
      d.live = st.state
      d.liveError = st.error ?? null
    })
    src.onerror = () => {
      if (es !== src)
        return
      // Take over reconnection so each attempt resumes from the newest line.
      src.close()
      es = null
      for (const s of specs) {
        const d = data[s.id]
        if (d && d.live !== 'ended' && d.live !== 'error')
          d.live = 'reconnecting'
      }
      reconnectTimer = window.setTimeout(connectLive, 2000)
    }
  }

  function appendLive(id: string, incoming: Line[], droppedUpstream: number) {
    const d = data[id]
    if (!d || incoming.length === 0)
      return
    const lines = d.lines
    for (const l of incoming) {
      // After a reconnect the backfill overlaps lines we already have.
      if (lines.length && l.t <= lines[lines.length - 1]!.t && hasDuplicate(lines, l))
        continue
      let i = lines.length
      while (i > 0 && lines[i - 1]!.t > l.t) i--
      if (i === lines.length)
        lines.push(l)
      else
        lines.splice(i, 0, l)
    }
    const cap = Math.max(cfg.config.limits.liveBufferLines, cfg.config.limits.maxLinesPerView)
    let dropped = droppedUpstream
    if (lines.length > cap) {
      dropped += lines.length - cap
      lines.splice(0, lines.length - cap)
    }
    d.dropped += dropped
    d.version++
  }

  function hasDuplicate(lines: Line[], l: Line) {
    for (let i = lines.length - 1; i >= 0 && i >= lines.length - 2000; i--) {
      const x = lines[i]!
      if (x.t < l.t - 1000)
        break
      if (x.rt === l.rt && x.r === l.r)
        return true
    }
    return false
  }

  watch(liveSpecs, (specs) => {
    const sig = JSON.stringify(specs)
    if (sig === liveSig)
      return
    liveSig = sig
    connectLive()
  }, { deep: true })

  // ── Persistence ─────────────────────────────────────────

  function snapshot(): SavedState {
    return {
      range: range.value,
      tz: tz.value,
      views: views.value.map(v => ({ host: v.host, container: v.container, filter: v.filter, live: v.live, collapsed: v.collapsed, width: v.width })),
    }
  }

  function restore(s: SavedState) {
    for (const v of [...views.value]) remove(v.id)
    range.value = s.range
    tz.value = s.tz
    for (const v of s.views) add(v)
  }

  function refresh() {
    refreshTick.value++
  }

  return {
    views, data, range, tz, anyLive, dataOf, add, remove, duplicate, move, applyFilterToAll, setAllLive,
    snapshot, restore, refresh, runQuery,
  }
})
