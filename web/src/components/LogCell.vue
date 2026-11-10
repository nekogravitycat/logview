<script setup lang="ts">
import type { Line } from '@/lib/types'
import { computed } from 'vue'
import { parseAnsi, stripAnsi } from '@/lib/ansi'
import { useConfigStore } from '@/stores/config'
import { useUiStore } from '@/stores/ui'
import LevelMark from './LevelMark.vue'

const props = defineProps<{ line: Line, expanded: boolean }>()
const emit = defineEmits<{ value: [value: string, key: string] }>()

const ui = useUiStore()
const cfg = useConfigStore()

const MAX_CHIPS = 4
const MAX_VALUE = 48

const full = computed(() => props.line.m ?? props.line.r)
// Merged stack traces show their first line until expanded.
const text = computed(() => {
  if (props.expanded || !props.line.n)
    return full.value
  const nl = full.value.indexOf('\n')
  return nl < 0 ? full.value : full.value.slice(0, nl)
})
const segments = computed(() => (ui.showAnsi ? parseAnsi(text.value) : [{ text: stripAnsi(text.value) }]))
const fields = computed(() => {
  const f = props.line.f ?? []
  return props.expanded ? f : f.slice(0, MAX_CHIPS)
})
const more = computed(() => (props.expanded ? 0 : Math.max(0, (props.line.f?.length ?? 0) - MAX_CHIPS)))

function short(v: string) {
  return !props.expanded && v.length > MAX_VALUE ? `${v.slice(0, MAX_VALUE)}…` : v
}
</script>

<template>
  <div class="flex min-w-0 items-start gap-1.5 px-2 py-[3px] font-log text-xs leading-4">
    <LevelMark :level="line.lv" class="mt-1" />
    <div class="min-w-0 flex-1" :class="expanded ? 'whitespace-pre-wrap break-all' : 'truncate'">
      <span
        :class="{ 'text-(--level-error)': line.lv === 'error' || line.lv === 'fatal', 'text-(--level-warn)': line.lv === 'warn', 'text-muted-foreground': line.lv === 'debug' || line.lv === 'trace' }"
      ><span
        v-for="(s, i) in segments" :key="i"
        :style="{ color: s.fg, backgroundColor: s.bg, fontWeight: s.bold ? 600 : undefined, opacity: s.dim ? 0.7 : undefined, fontStyle: s.italic ? 'italic' : undefined, textDecoration: s.underline ? 'underline' : undefined }"
      >{{ s.text }}</span></span>
      <span
        v-if="line.n" class="ml-1 rounded bg-muted px-1 text-[10px] text-muted-foreground"
        :title="expanded ? 'Double-click to collapse' : 'Double-click to expand'"
      >{{ expanded ? '−' : '+' }}{{ line.n }} line{{ line.n === 1 ? '' : 's' }}</span>
      <span v-if="line.tr" class="ml-1 rounded bg-amber-500/15 px-1 text-[10px] text-amber-700 dark:text-amber-300" title="Line exceeded the byte limit and was truncated">truncated</span>
      <span v-if="line.nts" class="ml-1 text-[10px] text-muted-foreground" title="No engine timestamp; time taken from the previous line">no ts</span>
      <template v-for="[k, v] in fields" :key="k">
        <button
          type="button"
          class="ml-1.5 inline rounded-sm border px-1 align-baseline text-[11px] leading-[14px] hover:border-primary"
          :class="[
            cfg.correlation.has(k) ? 'border-primary/40 bg-primary/10 text-primary' : 'border-border text-muted-foreground',
            ui.highlight && v === ui.highlight ? 'bg-(--hit-current) text-foreground' : '',
          ]"
          :title="`${k}=${v}\nClick to highlight this value in all views`"
          @click.stop="emit('value', v, k)"
        >
          <span class="opacity-70">{{ k }}=</span>{{ short(v) }}
        </button>
      </template>
      <span v-if="more" class="ml-1.5 text-[11px] text-muted-foreground">+{{ more }}</span>
    </div>
  </div>
</template>
