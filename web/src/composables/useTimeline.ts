import type { Row, TimelineSource } from '@/lib/timeline'
import type { Line } from '@/lib/types'
import { createSharedComposable } from '@vueuse/core'
import { computed, ref } from 'vue'
import { compileFilter } from '@/lib/filter'
import { buildRows, lineHas } from '@/lib/timeline'
import { useConfigStore } from '@/stores/config'
import { useUiStore } from '@/stores/ui'
import { useViewsStore } from '@/stores/views'

interface CacheEntry { key: string, lines: Line[], visible: Uint32Array }

/**
 * Derives the merged timeline from all views. Each view's filtered index is
 * cached by (data version, filter), so editing one view's filter recomputes
 * only that view before the cheap k-way merge.
 */
export const useTimeline = createSharedComposable(() => {
  const vs = useViewsStore()
  const cfg = useConfigStore()
  const ui = useUiStore()
  const cache = new Map<string, CacheEntry>()

  const sources = computed<TimelineSource[]>(() => {
    const noise = cfg.config.noise
    const live = new Set<string>()
    const out = vs.views.map((v) => {
      live.add(v.id)
      const d = vs.dataOf(v.id)
      const { offsetMs: _offset, ...rest } = v.filter
      const p = cfg.config.parse
      const keys = {
        level: v.parse?.levelKeys ?? p.levelKeys,
        message: v.parse?.messageKeys ?? p.messageKeys,
        time: v.parse?.timeKeys ?? p.timeKeys,
      }
      const key = `${d.version}|${JSON.stringify(rest)}|${JSON.stringify(keys)}`
      let e = cache.get(v.id)
      if (!e || e.key !== key || e.lines !== d.lines) {
        const pred = compileFilter(v.filter, noise, keys)
        const lines = d.lines
        const idx = new Uint32Array(lines.length)
        let n = 0
        for (let i = 0; i < lines.length; i++) {
          if (pred(lines[i]!))
            idx[n++] = i
        }
        e = { key, lines, visible: idx.subarray(0, n) }
        cache.set(v.id, e)
      }
      return { lines: e.lines, visible: e.visible, offsetUs: Math.round(v.filter.offsetMs * 1000) }
    })
    for (const id of cache.keys()) {
      if (!live.has(id))
        cache.delete(id)
    }
    return out
  })

  const rows = computed<Row[]>(() => buildRows(sources.value, cfg.gapUs, vs.tz))

  /** Row indices of highlighted lines, in timeline order. */
  const hits = computed<number[]>(() => {
    const term = ui.highlight
    if (!term)
      return []
    const lower = term.toLowerCase()
    const out: number[] = []
    const src = sources.value
    const r = rows.value
    for (let i = 0; i < r.length; i++) {
      const row = r[i]!
      if (row.k === 'line' && lineHas(src[row.v]!.lines[row.i]!, term, lower))
        out.push(i)
    }
    return out
  })

  const hitsPerView = computed(() => {
    const counts = vs.views.map(() => 0)
    for (const i of hits.value) {
      const row = rows.value[i]!
      if (row.k === 'line')
        counts[row.v]!++
    }
    return counts
  })

  /** Requests for the timeline component to scroll; consumed there. */
  const scrollRequest = ref<{ row: number, align: 'center' | 'end' | 'start', seq: number } | null>(null)
  let seq = 0
  function scrollTo(row: number, align: 'center' | 'end' | 'start' = 'center') {
    scrollRequest.value = { row, align, seq: seq++ }
  }

  function lineAt(rowIndex: number): { view: string, index: number } | null {
    const row = rows.value[rowIndex]
    if (!row || row.k !== 'line')
      return null
    return { view: vs.views[row.v]!.id, index: row.i }
  }

  function gotoHit(dir: 1 | -1) {
    const h = hits.value
    if (!h.length)
      return
    let i = ui.hitIndex
    if (i < 0 || i >= h.length) {
      // Start from the selected line if any.
      const sel = ui.selected
      const selRow = sel ? findRow(sel.view, sel.index) : -1
      i = dir > 0 ? h.findIndex(r => r > selRow) : findLastIndex(h, r => r < (selRow < 0 ? Infinity : selRow))
      if (i < 0)
        i = dir > 0 ? 0 : h.length - 1
    }
    else {
      i = (i + dir + h.length) % h.length
    }
    ui.hitIndex = i
    ui.selected = lineAt(h[i]!)
    scrollTo(h[i]!)
  }

  function findRow(viewId: string, index: number): number {
    const v = vs.views.findIndex(x => x.id === viewId)
    const r = rows.value
    for (let i = 0; i < r.length; i++) {
      const row = r[i]!
      if (row.k === 'line' && row.v === v && row.i === index)
        return i
    }
    return -1
  }

  /** Moves the selection by one line row. */
  function moveSelection(dir: 1 | -1) {
    const r = rows.value
    const sel = ui.selected
    let i = sel ? findRow(sel.view, sel.index) : (dir > 0 ? -1 : r.length)
    do i += dir
    while (i >= 0 && i < r.length && r[i]!.k !== 'line')
    if (i < 0 || i >= r.length)
      return
    ui.selected = lineAt(i)
    ui.selection = null
    scrollTo(i, 'center')
  }

  return { sources, rows, hits, hitsPerView, scrollRequest, scrollTo, gotoHit, lineAt, findRow, moveSelection }
})

function findLastIndex<T>(a: T[], f: (x: T) => boolean): number {
  for (let i = a.length - 1; i >= 0; i--) {
    if (f(a[i]!))
      return i
  }
  return -1
}
