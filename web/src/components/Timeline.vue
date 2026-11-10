<script setup lang="ts">
import type { Line } from '@/lib/types'
import { ArrowDownIcon, PanelLeftOpenIcon, PlusIcon } from '@lucide/vue'
import { useElementSize } from '@vueuse/core'
import { useVirtualizer } from '@tanstack/vue-virtual'
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { useTimeline } from '@/composables/useTimeline'
import { formatDate, formatDateTime, formatDelta, formatDuration, formatTime } from '@/lib/time'
import { useUiStore } from '@/stores/ui'
import { useViewsStore } from '@/stores/views'
import LevelMark from './LevelMark.vue'
import LogCell from './LogCell.vue'
import ViewHeader from './ViewHeader.vue'

const vs = useViewsStore()
const ui = useUiStore()
const tl = useTimeline()

const TIME_COL = 156
const MIN_COL = 360
const COLLAPSED = 36

const scrollEl = ref<HTMLElement | null>(null)
const headerEl = ref<HTMLElement | null>(null)
const { height: headerHeight } = useElementSize(headerEl)

const gridTemplate = computed(() => [
  `${TIME_COL}px`,
  ...vs.views.map(v => (v.collapsed ? `${COLLAPSED}px` : v.width ? `${v.width}px` : `minmax(${MIN_COL}px, 1fr)`)),
].join(' '))
const minWidth = computed(() => TIME_COL + vs.views.reduce((s, v) => s + (v.collapsed ? COLLAPSED : v.width ?? MIN_COL), 0))

// Stable keys keep measured heights attached to the right line when live
// lines are inserted above the viewport.
const lineIds = new WeakMap<Line, number>()
let nextLineId = 1
function lineKey(l: Line) {
  let id = lineIds.get(l)
  if (!id) {
    id = nextLineId++
    lineIds.set(l, id)
  }
  return id
}

const expanded = reactive(new Set<number>())

const virtualizer = useVirtualizer(computed(() => ({
  count: tl.rows.value.length,
  getScrollElement: () => scrollEl.value,
  estimateSize: () => 22,
  overscan: 24,
  scrollMargin: headerHeight.value,
  getItemKey: (i: number) => {
    const r = tl.rows.value[i]
    if (!r)
      return i
    if (r.k === 'line')
      return lineKey(tl.sources.value[r.v]!.lines[r.i]!)
    return `${r.k}:${r.t}`
  },
})))

const items = computed(() => virtualizer.value.getVirtualItems()
  .map(it => ({ it, row: tl.rows.value[it.index]! }))
  .filter(x => x.row))
const totalSize = computed(() => virtualizer.value.getTotalSize())

function measure(el: unknown) {
  if (el instanceof HTMLElement)
    virtualizer.value.measureElement(el)
}

function lineOf(v: number, i: number) {
  return tl.sources.value[v]!.lines[i]!
}

// ── Following new lines ─────────────────────────────────────
const atBottom = ref(true)
const unseen = ref(0)
let lastCount = 0

function onScroll() {
  const el = scrollEl.value
  if (!el)
    return
  atBottom.value = el.scrollTop + el.clientHeight >= el.scrollHeight - 40
  if (atBottom.value)
    unseen.value = 0
}

function scrollToBottom() {
  const n = tl.rows.value.length
  if (n)
    virtualizer.value.scrollToIndex(n - 1, { align: 'end' })
  unseen.value = 0
}

watch(() => tl.rows.value.length, async (n) => {
  const grew = n - lastCount
  lastCount = n
  if (grew <= 0)
    return
  if (vs.anyLive && atBottom.value) {
    await nextTick()
    scrollToBottom()
  }
  else if (vs.anyLive) {
    unseen.value += grew
  }
})

// Jump to the newest lines when a fresh query result arrives.
watch(() => vs.views.map(v => vs.dataOf(v.id).generation).join(','), async () => {
  await nextTick()
  scrollToBottom()
  atBottom.value = true
})

watch(() => tl.scrollRequest.value, async (r) => {
  if (!r)
    return
  await nextTick()
  virtualizer.value.scrollToIndex(r.row, { align: r.align })
})

// ── Selection ───────────────────────────────────────────────
let anchorRow = -1
function onRowClick(e: MouseEvent, rowIndex: number) {
  if (window.getSelection()?.toString())
    return
  const ref = tl.lineAt(rowIndex)
  if (!ref)
    return
  if (e.shiftKey && anchorRow >= 0) {
    ui.selection = [Math.min(anchorRow, rowIndex), Math.max(anchorRow, rowIndex)]
    return
  }
  anchorRow = rowIndex
  ui.selection = null
  ui.selected = ref
}

function toggleExpand(l: Line) {
  const k = lineKey(l)
  if (expanded.has(k))
    expanded.delete(k)
  else
    expanded.add(k)
}

const selectedRow = computed(() => (ui.selected ? tl.findRow(ui.selected.view, ui.selected.index) : -1))
const hitSet = computed(() => new Set(tl.hits.value))
const currentHit = computed(() => (ui.hitIndex >= 0 ? tl.hits.value[ui.hitIndex] : -1))

function rowClass(i: number) {
  if (i === selectedRow.value)
    return 'bg-accent'
  if (i === currentHit.value)
    return 'bg-(--hit-current)'
  if (hitSet.value.has(i))
    return 'bg-(--hit)'
  const s = ui.selection
  if (s && i >= s[0] && i <= s[1])
    return 'bg-primary/10'
  return 'hover:bg-muted/50'
}

// ── Column drag & resize ────────────────────────────────────
const dragging = ref<string | null>(null)
const dropIndex = ref<number | null>(null)
function onDragStart(e: DragEvent, id: string) {
  dragging.value = id
  e.dataTransfer?.setData('text/plain', id)
  if (e.dataTransfer)
    e.dataTransfer.effectAllowed = 'move'
}
function onDragOver(e: DragEvent, index: number) {
  if (!dragging.value)
    return
  e.preventDefault()
  dropIndex.value = index
}
function onDrop(index: number) {
  if (dragging.value)
    vs.move(dragging.value, index)
  dragging.value = null
  dropIndex.value = null
}

function startResize(e: PointerEvent, id: string) {
  const v = vs.views.find(x => x.id === id)
  const col = (e.target as HTMLElement).parentElement
  if (!v || !col)
    return
  const startX = e.clientX
  const startW = col.getBoundingClientRect().width
  const move = (ev: PointerEvent) => {
    v.width = Math.max(220, Math.round(startW + ev.clientX - startX))
  }
  const up = () => {
    window.removeEventListener('pointermove', move)
    window.removeEventListener('pointerup', up)
  }
  window.addEventListener('pointermove', move)
  window.addEventListener('pointerup', up)
}

const fmtTime = (us: number) => formatTime(us, vs.tz)
function title(l: Line, t: number) {
  const parts = [`${formatDateTime(t, vs.tz)} (${vs.tz === 'utc' ? 'UTC' : 'local'}, corrected)`]
  if (l.rt)
    parts.push(`Source host time: ${l.rt}`)
  if (l.nts)
    parts.push('No engine timestamp; inherited from the previous line')
  return parts.join('\n')
}
</script>

<template>
  <div class="relative min-h-0 flex-1">
    <div ref="scrollEl" class="absolute inset-0 overflow-auto" @scroll.passive="onScroll">
      <div :style="{ width: `max(100%, ${minWidth}px)` }">
        <!-- View headers -->
        <div
          ref="headerEl" class="sticky top-0 z-20 grid bg-background"
          :style="{ gridTemplateColumns: gridTemplate }"
        >
          <div class="sticky left-0 z-10 flex flex-col justify-end border-r border-b bg-background p-2 text-[11px] text-muted-foreground">
            <span>Time</span>
            <span class="opacity-70">{{ vs.tz === 'utc' ? 'UTC' : 'local clock' }}</span>
          </div>
          <template v-for="(v, vi) in vs.views" :key="v.id">
            <div
              :data-view-id="v.id" class="relative min-w-0" :class="{ 'opacity-50': dragging === v.id, 'shadow-[inset_3px_0_0_var(--primary)]': dropIndex === vi && dragging !== v.id }"
              @dragover="onDragOver($event, vi)" @drop="onDrop(vi)" @dragend="dragging = null; dropIndex = null"
            >
              <div v-if="v.collapsed" class="flex h-full flex-col items-center gap-2 border-r border-b py-2">
                <Button variant="ghost" size="icon-xs" aria-label="Expand view" @click="v.collapsed = false"><PanelLeftOpenIcon /></Button>
                <span class="text-[11px] text-muted-foreground [writing-mode:vertical-rl]">{{ v.container ?? 'empty' }}</span>
              </div>
              <ViewHeader
                v-else :view="v" :index="vi" :count="vs.views.length" :visible="tl.sources.value[vi]?.visible.length ?? 0"
                :hits="ui.highlight ? (tl.hitsPerView.value[vi] ?? 0) : null"
                @dragstart="onDragStart($event, v.id)"
              />
              <div
                v-if="!v.collapsed" class="absolute top-0 right-0 z-10 h-full w-1.5 cursor-col-resize hover:bg-primary/30"
                title="Drag to resize; double-click for automatic width"
                @pointerdown.prevent="startResize($event, v.id)" @dblclick="v.width = null"
              />
            </div>
          </template>
        </div>

        <!-- Rows -->
        <div class="relative" :style="{ height: `${totalSize}px` }">
          <div
            v-for="{ it, row } in items" :key="String(it.key)" :ref="measure" :data-index="it.index"
            class="absolute left-0 w-full"
            :style="{ transform: `translateY(${it.start - headerHeight}px)` }"
          >
              <div v-if="row.k === 'date'" class="grid border-y bg-muted/60" :style="{ gridTemplateColumns: gridTemplate }">
                <div class="sticky left-0 col-span-full w-fit px-3 py-0.5 text-[11px] font-medium text-muted-foreground">
                  ───── {{ formatDate(row.t, vs.tz) }} ─────
                </div>
              </div>
              <div v-else-if="row.k === 'gap'" class="grid" :style="{ gridTemplateColumns: gridTemplate }">
                <div class="sticky left-0 col-span-full w-fit px-3 py-0.5 font-log text-[11px] text-muted-foreground/80">
                  ··········· {{ formatDuration(row.d) }} ···········
                </div>
              </div>
              <div
                v-else class="grid cursor-default border-b border-border/40" :class="rowClass(it.index)"
                :style="{ gridTemplateColumns: gridTemplate }"
                @click="onRowClick($event, it.index)"
              >
                <div
                  class="sticky left-0 z-[1] flex items-baseline justify-between gap-1 border-r bg-inherit px-2 py-[3px] font-log text-[11px] leading-4 tabular-nums"
                  :class="rowClass(it.index) === 'hover:bg-muted/50' ? 'bg-background' : ''"
                  :title="title(lineOf(row.v, row.i), row.t)"
                >
                  <span :class="{ 'italic opacity-60': lineOf(row.v, row.i).nts }">{{ fmtTime(row.t) }}</span>
                  <span v-if="row.d !== null && row.d < 1_000_000_000" class="text-[10px] whitespace-nowrap text-muted-foreground/70">{{ formatDelta(row.d) }}</span>
                </div>
                <div
                  class="min-w-0 border-r border-border/40" :style="{ gridColumnStart: row.v + 2 }"
                  @dblclick="toggleExpand(lineOf(row.v, row.i))"
                >
                  <div v-if="vs.views[row.v]?.collapsed" class="flex justify-center pt-1.5">
                    <LevelMark :level="lineOf(row.v, row.i).lv" />
                  </div>
                  <LogCell
                    v-else :line="lineOf(row.v, row.i)" :expanded="expanded.has(lineKey(lineOf(row.v, row.i)))"
                    @value="(val, key) => ui.setHighlight(val, key)"
                  />
                </div>
              </div>
          </div>
        </div>

        <div v-if="!tl.rows.value.length" class="sticky left-0 flex w-full max-w-[100vw] flex-col items-center gap-3 p-16 text-center text-sm text-muted-foreground">
          <template v-if="!vs.views.length">
            <p>No views yet.</p>
            <Button size="sm" @click="vs.add()"><PlusIcon /> Add view</Button>
          </template>
          <p v-else-if="vs.views.some(v => vs.dataOf(v.id).status === 'loading')">Loading…</p>
          <p v-else-if="vs.views.every(v => !v.container)">Pick a host and a container to see its logs.</p>
          <p v-else>No lines in this time range match the filters.</p>
        </div>
      </div>
    </div>

    <Button
      v-if="unseen > 0" size="sm" class="absolute bottom-4 left-1/2 z-30 -translate-x-1/2 shadow-lg"
      @click="scrollToBottom"
    >
      <ArrowDownIcon /> {{ unseen.toLocaleString('en-US') }} new lines
    </Button>
  </div>
</template>
