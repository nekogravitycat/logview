<script setup lang="ts">
import type { ViewState } from '@/stores/views'
import {
  ArrowLeftIcon, ArrowRightIcon, ArrowUpToLineIcon, ChevronsLeftRightIcon, CloudIcon, CopyIcon, CopyCheckIcon, EllipsisIcon, FilterIcon,
  GripVerticalIcon, InfoIcon, Loader2Icon, PanelLeftCloseIcon, RadioIcon, RotateCwIcon, TriangleAlertIcon, XIcon,
} from '@lucide/vue'
import { computed } from 'vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { filterSummary } from '@/lib/filter'
import { useHostsStore } from '@/stores/hosts'
import { useUiStore } from '@/stores/ui'
import { useViewsStore } from '@/stores/views'
import ClockBadge from './ClockBadge.vue'
import FilterPanel from './FilterPanel.vue'
import HostContainerPicker from './HostContainerPicker.vue'
import LevelSelect from './LevelSelect.vue'
import TimeRangePicker from './TimeRangePicker.vue'

const props = defineProps<{ view: ViewState, index: number, count: number, visible: number, hits: number | null }>()
const emit = defineEmits<{ dragstart: [DragEvent] }>()

const vs = useViewsStore()
const ui = useUiStore()
const hs = useHostsStore()
const d = computed(() => vs.dataOf(props.view.id))
const summary = computed(() => filterSummary(props.view.filter))
const fmt = (n: number) => n.toLocaleString('en-US')

const liveLabel = computed(() => {
  switch (d.value.live) {
    case 'connecting': return 'Connecting…'
    case 'live': return 'Live'
    case 'reconnecting': return 'Reconnecting…'
    case 'ended': return 'Stream ended (container stopped?)'
    case 'error': return d.value.liveError?.message ?? 'Live error'
    default: return 'Live off'
  }
})
</script>

<template>
  <div
    class="flex h-full flex-col gap-1.5 border-r border-b bg-background p-2"
    :class="{ 'ring-2 ring-inset ring-primary/50': ui.focusedView === view.id }"
    @pointerdown="ui.focusedView = view.id"
  >
    <div class="flex items-center gap-1">
      <span
        class="cursor-grab text-muted-foreground/60 hover:text-foreground" draggable="true" title="Drag to reorder"
        @dragstart="emit('dragstart', $event)"
      >
        <GripVerticalIcon class="size-4" />
      </span>
      <HostContainerPicker v-model:host="view.host" v-model:container="view.container" class="flex-1" />
      <Tooltip>
        <TooltipTrigger as-child>
          <Button
            :variant="view.live ? 'default' : 'ghost'" size="icon-sm" :disabled="!view.container"
            :aria-pressed="view.live" aria-label="Live" @click="view.live = !view.live"
          >
            <RadioIcon :class="{ 'animate-pulse': d.live === 'live' }" />
          </Button>
        </TooltipTrigger>
        <TooltipContent>{{ view.live ? liveLabel : 'Follow new lines (Live)' }}</TooltipContent>
      </Tooltip>
      <DropdownMenu>
        <DropdownMenuTrigger as-child>
          <Button variant="ghost" size="icon-sm" aria-label="View actions"><EllipsisIcon /></Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem @select="vs.duplicate(view.id)"><CopyIcon /> Duplicate view</DropdownMenuItem>
          <DropdownMenuItem @select="view.collapsed = true"><PanelLeftCloseIcon /> Collapse</DropdownMenuItem>
          <DropdownMenuItem v-if="view.width !== null" @select="view.width = null"><ChevronsLeftRightIcon /> Auto width</DropdownMenuItem>
          <DropdownMenuItem :disabled="!view.container" @select="vs.runQuery(view)"><RotateCwIcon /> Reload</DropdownMenuItem>
          <DropdownMenuItem v-if="count > 1" @select="vs.applyFilterToAll(view.id)"><CopyCheckIcon /> Apply filters to all views</DropdownMenuItem>
          <DropdownMenuSeparator v-if="count > 1" />
          <DropdownMenuItem v-if="index > 0" @select="vs.move(view.id, index - 1)"><ArrowLeftIcon /> Move left</DropdownMenuItem>
          <DropdownMenuItem v-if="index < count - 1" @select="vs.move(view.id, index + 1)"><ArrowRightIcon /> Move right</DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem variant="destructive" @select="vs.remove(view.id)"><XIcon /> Close view</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>

    <div class="flex flex-wrap items-center gap-1">
      <LevelSelect v-model="view.filter.minLevel" />
      <Popover>
        <PopoverTrigger as-child>
          <Button variant="outline" size="sm" class="h-7 gap-1 px-2 text-xs">
            <FilterIcon />
            <template v-if="summary.include || summary.exclude || summary.fields">
              <span v-if="summary.include">+{{ summary.include }}</span>
              <span v-if="summary.exclude">−{{ summary.exclude }}</span>
              <span v-if="summary.fields">{{ summary.fields }}×field</span>
            </template>
            <span v-else>Filters</span>
            <TriangleAlertIcon v-if="summary.invalid" class="text-destructive" />
          </Button>
        </PopoverTrigger>
        <PopoverContent class="w-[30rem]" align="start">
          <FilterPanel :view="view" :multiple-views="count > 1" @apply-all="vs.applyFilterToAll(view.id)" />
        </PopoverContent>
      </Popover>
      <Badge v-if="view.filter.offsetMs" variant="secondary" class="font-log" title="Manual view offset">
        {{ view.filter.offsetMs > 0 ? '+' : '' }}{{ view.filter.offsetMs }} ms
      </Badge>
      <Badge v-if="hits !== null" variant="outline" class="border-amber-500/50" title="Highlighted lines in this view">
        {{ fmt(hits) }} hits
      </Badge>
    </div>

    <div class="flex min-h-5 flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px] text-muted-foreground">
      <TimeRangePicker v-if="view.container" v-model="view.range" inherit />
      <ClockBadge v-if="view.host && hs.clocks[view.host]" :host="view.host" />
      <Loader2Icon v-if="d.status === 'loading'" class="size-3 animate-spin" />
      <span v-if="d.status === 'ok' || (d.status === 'loading' && d.lines.length)" class="tabular-nums">
        {{ fmt(visible) }}<template v-if="visible !== d.lines.length"> / {{ fmt(d.lines.length) }}</template> lines
      </span>
      <Tooltip v-if="d.truncated">
        <TooltipTrigger as-child>
          <Badge variant="outline" class="h-4 border-amber-500/50 px-1.5 text-[10px] text-amber-700 dark:text-amber-300">truncated</Badge>
        </TooltipTrigger>
        <TooltipContent class="max-w-72">
          More than {{ fmt(d.limit) }} lines matched. Only the newest {{ fmt(d.limit) }} are kept; narrow the time range or add excludes to see older lines.
        </TooltipContent>
      </Tooltip>
      <Tooltip v-if="d.status === 'ok'">
        <TooltipTrigger as-child>
          <button
            type="button" class="inline-flex h-5 items-center gap-0.5 rounded-full px-1.5 hover:bg-muted disabled:opacity-50"
            :class="{ 'text-amber-700 dark:text-amber-300': d.earlier === 'error' }"
            :disabled="d.earlier === 'loading'" @click="vs.loadEarlier(view)"
          >
            <Loader2Icon v-if="d.earlier === 'loading'" class="size-3 animate-spin" />
            <ArrowUpToLineIcon v-else class="size-3" /> earlier
          </button>
        </TooltipTrigger>
        <TooltipContent class="max-w-72">
          <template v-if="d.earlier === 'error'">{{ d.earlierError?.message }}</template>
          <template v-else-if="d.truncated">Load the older lines of this range that were cut off.</template>
          <template v-else>Extend this view further back in time by one range length.</template>
        </TooltipContent>
      </Tooltip>
      <Tooltip v-if="d.remoteFilter">
        <TooltipTrigger as-child><CloudIcon class="size-3 text-primary" /></TooltipTrigger>
        <TooltipContent>Plain-string filters ran on the remote host.</TooltipContent>
      </Tooltip>
      <span v-if="view.live" :class="{ 'text-primary': d.live === 'live', 'text-destructive': d.live === 'error', 'text-amber-600': d.live === 'reconnecting' || d.live === 'ended' }">
        ● {{ liveLabel }}
      </span>
      <span v-if="d.dropped" class="text-amber-600" title="Oldest lines were dropped to keep the live buffer bounded">
        {{ fmt(d.dropped) }} dropped
      </span>
      <Tooltip v-for="(n, i) in d.notes" :key="i">
        <TooltipTrigger as-child><InfoIcon class="size-3 text-amber-600" /></TooltipTrigger>
        <TooltipContent class="max-w-72">{{ n }}</TooltipContent>
      </Tooltip>
      <span v-if="!view.host" class="italic">Pick a host, then a container.</span>
      <span v-else-if="!view.container" class="italic">Pick a container.</span>
    </div>

    <div v-if="d.status === 'error' && d.error" class="rounded-md bg-destructive/10 p-2 text-xs text-destructive">
      <div class="flex items-start justify-between gap-2">
        <span class="font-medium">{{ d.error.message }}</span>
        <Button variant="ghost" size="xs" class="-my-1 h-5 text-destructive" @click="vs.runQuery(view)">Retry</Button>
      </div>
      <div v-if="d.error.hint" class="mt-0.5 opacity-90">{{ d.error.hint }}</div>
      <pre v-if="d.error.detail" class="mt-1 max-h-24 overflow-auto whitespace-pre-wrap font-log text-[11px] opacity-75">{{ d.error.detail }}</pre>
    </div>
  </div>
</template>
