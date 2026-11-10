<script setup lang="ts">
import type { Line } from '@/lib/types'
import { CopyIcon, XIcon } from '@lucide/vue'
import { computed } from 'vue'
import { toast } from 'vue-sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { useTimeline } from '@/composables/useTimeline'
import { stripAnsi } from '@/lib/ansi'
import { formatDateTime, formatOffset } from '@/lib/time'
import { useHostsStore } from '@/stores/hosts'
import { useUiStore } from '@/stores/ui'
import { useViewsStore } from '@/stores/views'
import LevelMark from './LevelMark.vue'

const ui = useUiStore()
const vs = useViewsStore()
const hs = useHostsStore()
const tl = useTimeline()

const sel = computed(() => {
  const s = ui.selected
  if (!s)
    return null
  const vi = vs.views.findIndex(v => v.id === s.view)
  const view = vs.views[vi]
  const line = vs.data[s.view]?.lines[s.index]
  if (!view || !line)
    return null
  return { view, line, offsetUs: Math.round(view.filter.offsetMs * 1000) }
})

const pretty = computed(() => {
  const l = sel.value?.line
  if (!l)
    return ''
  if (l.k === 'json') {
    try {
      return JSON.stringify(JSON.parse(stripAnsi(l.r)), null, 2)
    }
    catch {}
  }
  return stripAnsi(l.r)
})

function lineJson(l: Line, viewId: string) {
  const v = vs.views.find(x => x.id === viewId)
  const off = Math.round((v?.filter.offsetMs ?? 0) * 1000)
  return {
    time: new Date((l.t + off) / 1000).toISOString(),
    timeUs: l.t + off,
    sourceTime: l.rt ?? null,
    host: v?.host,
    container: v?.container,
    level: l.lv ?? null,
    message: l.m ?? l.r,
    fields: Object.fromEntries(l.f ?? []),
    raw: l.r,
  }
}

async function copy(text: string, what: string) {
  try {
    await navigator.clipboard.writeText(text)
    toast.success(`Copied ${what}`)
  }
  catch {
    toast.error('Clipboard is not available')
  }
}

function copySelection() {
  const s = ui.selection
  if (!s)
    return
  copy(selectionText(s), `${s[1] - s[0] + 1} rows`)
}

function selectionText([a, b]: [number, number]) {
  const out: string[] = []
  for (let i = a; i <= b; i++) {
    const row = tl.rows.value[i]
    if (row?.k !== 'line')
      continue
    const v = vs.views[row.v]!
    const l = tl.sources.value[row.v]!.lines[row.i]!
    out.push(`${formatDateTime(row.t, vs.tz)} [${v.container}] ${stripAnsi(l.r)}`)
  }
  return out.join('\n')
}

defineExpose({ copySelection })
</script>

<template>
  <div v-if="sel || ui.selection" class="flex max-h-[40vh] min-h-40 shrink-0 flex-col border-t bg-card">
    <div class="flex items-center gap-2 border-b px-3 py-1.5 text-xs">
      <template v-if="sel">
        <LevelMark :level="sel.line.lv" />
        <span class="font-medium">{{ sel.line.lv ?? 'unknown level' }}</span>
        <span class="text-muted-foreground">{{ hs.host(sel.view.host)?.label }} / {{ sel.view.container }}</span>
        <Badge variant="secondary">{{ sel.line.k }}</Badge>
      </template>
      <span class="flex-1" />
      <Button v-if="ui.selection" size="xs" variant="secondary" @click="copySelection">
        <CopyIcon /> Copy {{ ui.selection[1] - ui.selection[0] + 1 }} rows
      </Button>
      <template v-if="sel">
        <Button size="xs" variant="ghost" @click="copy(sel.line.r, 'raw line')"><CopyIcon /> Raw</Button>
        <Button size="xs" variant="ghost" @click="copy(JSON.stringify(lineJson(sel.line, sel.view.id), null, 2), 'line as JSON')"><CopyIcon /> JSON</Button>
      </template>
      <Button size="icon-xs" variant="ghost" aria-label="Close details" @click="ui.selected = null; ui.selection = null"><XIcon /></Button>
    </div>
    <div v-if="sel" class="grid min-h-0 flex-1 grid-cols-1 overflow-auto md:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
      <pre class="min-w-0 overflow-auto p-3 font-log text-xs whitespace-pre-wrap break-all">{{ pretty }}</pre>
      <div class="min-w-0 space-y-3 overflow-auto border-l p-3 text-xs">
        <dl class="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5">
          <dt class="text-muted-foreground">Time</dt>
          <dd class="font-log">{{ formatDateTime(sel.line.t + sel.offsetUs, vs.tz) }} <span class="text-muted-foreground">(timeline)</span></dd>
          <dt class="text-muted-foreground">Source time</dt>
          <dd class="font-log">{{ sel.line.rt ?? '— (no engine timestamp)' }}</dd>
          <template v-if="hs.clocks[sel.view.host!]">
            <dt class="text-muted-foreground">Host offset</dt>
            <dd class="font-log">{{ formatOffset(hs.clocks[sel.view.host!]!.offsetUs) }} ({{ hs.clocks[sel.view.host!]!.source }})</dd>
          </template>
          <template v-if="sel.offsetUs">
            <dt class="text-muted-foreground">View offset</dt><dd class="font-log">{{ formatOffset(sel.offsetUs) }}</dd>
          </template>
          <template v-if="sel.line.st">
            <dt class="text-muted-foreground">Service time</dt>
            <dd class="font-log">{{ sel.line.st }} <span class="font-sans text-muted-foreground">(reported by the service; not used for ordering)</span></dd>
          </template>
          <template v-if="vs.data[sel.view.id]?.container">
            <dt class="text-muted-foreground">Container</dt>
            <dd class="truncate font-log" :title="vs.data[sel.view.id]!.container!.id">{{ vs.data[sel.view.id]!.container!.id.slice(0, 12) }} · {{ vs.data[sel.view.id]!.container!.state }} · driver {{ vs.data[sel.view.id]!.container!.logDriver }}</dd>
          </template>
          <template v-if="sel.line.tr">
            <dt class="text-muted-foreground">Note</dt><dd class="text-amber-700 dark:text-amber-300">Truncated at the line byte limit (limits.max_line_bytes).</dd>
          </template>
        </dl>
        <table v-if="sel.line.f?.length" class="w-full border-collapse font-log">
          <tbody>
            <tr v-for="[k, v] in sel.line.f" :key="k" class="border-t border-border/50 align-top">
              <td class="py-0.5 pr-3 whitespace-nowrap text-muted-foreground">{{ k }}</td>
              <td class="py-0.5 break-all">
                <button type="button" class="text-left hover:underline" title="Highlight this value in all views" @click="ui.setHighlight(v)">{{ v }}</button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
    <div v-else class="p-3 text-xs text-muted-foreground">Shift-click another line to extend the selection. Ctrl+C copies the selected rows.</div>
  </div>
</template>
