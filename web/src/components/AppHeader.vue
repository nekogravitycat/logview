<script setup lang="ts">
import {
  ChevronDownIcon, ChevronUpIcon, DownloadIcon, FunnelPlusIcon, KeyboardIcon, MonitorIcon, MoonIcon, PlusIcon, RadioIcon, RotateCwIcon, SearchIcon, SunIcon, XIcon,
} from '@lucide/vue'
import { computed, ref } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuLabel, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuSeparator, DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Switch } from '@/components/ui/switch'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useTimeline } from '@/composables/useTimeline'
import { useUiStore } from '@/stores/ui'
import { useViewsStore } from '@/stores/views'
import TimeRangePicker from './TimeRangePicker.vue'
import WorkspaceMenu from './WorkspaceMenu.vue'

const vs = useViewsStore()
const ui = useUiStore()
const tl = useTimeline()
const search = ref<HTMLInputElement | null>(null)

const hitLabel = computed(() => {
  if (!ui.highlight)
    return ''
  const n = tl.hits.value.length
  if (!n)
    return 'no matches'
  return ui.hitIndex >= 0 ? `${ui.hitIndex + 1} / ${n}` : `${n} matches`
})

function addView() {
  const v = vs.add()
  ui.focusedView = v.id
  if (vs.views.length === 9)
    toast.warning('Many views open', { description: 'Columns scroll horizontally. Collapse views you are not reading to keep the timeline readable.' })
}

const anyContainer = computed(() => vs.views.some(v => v.container))

function focusSearch() {
  search.value?.focus()
  search.value?.select()
}

const workspace = ref<InstanceType<typeof WorkspaceMenu> | null>(null)

defineExpose({ focusSearch, addView, saveWorkspace: () => workspace.value?.save() })
</script>

<template>
  <header class="flex shrink-0 flex-wrap items-center gap-2 border-b px-3 py-2">
    <div class="mr-1 flex items-center gap-2 font-semibold tracking-tight">
      <img src="/favicon.svg" alt="" class="size-5">
      logview
    </div>
    <WorkspaceMenu ref="workspace" />
    <TimeRangePicker :model-value="vs.range" @update:model-value="(r) => r && (vs.range = r)" />
    <Tooltip>
      <TooltipTrigger as-child>
        <Button variant="ghost" size="icon-sm" aria-label="Reload all views" @click="vs.refresh()"><RotateCwIcon /></Button>
      </TooltipTrigger>
      <TooltipContent>Reload all views (r)</TooltipContent>
    </Tooltip>
    <Button variant="outline" size="sm" @click="addView"><PlusIcon /> Add view</Button>
    <Tooltip>
      <TooltipTrigger as-child>
        <Button
          :variant="vs.anyLive ? 'default' : 'outline'" size="sm" :disabled="!anyContainer" :aria-pressed="vs.anyLive"
          @click="vs.setAllLive(!vs.anyLive)"
        >
          <RadioIcon :class="{ 'animate-pulse': vs.anyLive }" /> Live
        </Button>
      </TooltipTrigger>
      <TooltipContent>Follow new lines in all views (l)</TooltipContent>
    </Tooltip>

    <div class="ml-auto flex min-w-64 flex-1 items-center justify-end gap-1 sm:flex-none">
      <div class="flex h-8 w-full items-center gap-1 rounded-lg border bg-transparent px-2 focus-within:ring-3 focus-within:ring-ring/50 sm:w-80 dark:bg-input/30">
        <SearchIcon class="size-4 shrink-0 opacity-50" />
        <input
          ref="search" :value="ui.highlight" placeholder="Highlight in loaded lines…  /"
          class="min-w-0 flex-1 bg-transparent text-sm outline-none" spellcheck="false" aria-label="Highlight"
          @input="ui.setHighlight(($event.target as HTMLInputElement).value)"
          @keydown.enter.prevent="tl.gotoHit($event.shiftKey ? -1 : 1)"
          @keydown.esc="ui.setHighlight(''); ($event.target as HTMLInputElement).blur()"
        >
        <span class="shrink-0 text-xs text-muted-foreground tabular-nums">{{ hitLabel }}</span>
        <template v-if="ui.highlight">
          <Button variant="ghost" size="icon-xs" aria-label="Previous match" @click="tl.gotoHit(-1)"><ChevronUpIcon /></Button>
          <Button variant="ghost" size="icon-xs" aria-label="Next match" @click="tl.gotoHit(1)"><ChevronDownIcon /></Button>
          <Tooltip>
            <TooltipTrigger as-child>
              <Button variant="ghost" size="icon-xs" aria-label="Show only matching lines" @click="vs.addConditionToAll(ui.highlight, ui.highlightKey)"><FunnelPlusIcon /></Button>
            </TooltipTrigger>
            <TooltipContent class="max-w-72">
              Show only matching lines in every view: adds
              <span class="font-log">{{ ui.highlightKey ? `${ui.highlightKey} = ${ui.highlight}` : `include "${ui.highlight}"` }}</span> to each view's filters.
            </TooltipContent>
          </Tooltip>
          <Button variant="ghost" size="icon-xs" aria-label="Clear highlight" @click="ui.setHighlight('')"><XIcon /></Button>
        </template>
      </div>
      <DropdownMenu>
        <DropdownMenuTrigger as-child>
          <Button variant="ghost" size="icon-sm" aria-label="Display settings">
            <MoonIcon v-if="ui.dark" /><SunIcon v-else />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" class="w-56">
          <DropdownMenuLabel>Theme</DropdownMenuLabel>
          <DropdownMenuRadioGroup v-model="ui.theme">
            <DropdownMenuRadioItem value="system"><MonitorIcon /> System</DropdownMenuRadioItem>
            <DropdownMenuRadioItem value="light"><SunIcon /> Light</DropdownMenuRadioItem>
            <DropdownMenuRadioItem value="dark"><MoonIcon /> Dark</DropdownMenuRadioItem>
          </DropdownMenuRadioGroup>
          <DropdownMenuSeparator />
          <DropdownMenuLabel>Time zone</DropdownMenuLabel>
          <DropdownMenuRadioGroup v-model="vs.tz">
            <DropdownMenuRadioItem value="local">Local</DropdownMenuRadioItem>
            <DropdownMenuRadioItem value="utc">UTC</DropdownMenuRadioItem>
          </DropdownMenuRadioGroup>
          <DropdownMenuSeparator />
          <label class="flex items-center justify-between px-2 py-1.5 text-sm">
            Render ANSI colors
            <Switch v-model="ui.showAnsi" />
          </label>
        </DropdownMenuContent>
      </DropdownMenu>
      <Tooltip>
        <TooltipTrigger as-child>
          <Button variant="ghost" size="icon-sm" aria-label="Export timeline" :disabled="!tl.rows.value.length" @click="ui.showExport = true"><DownloadIcon /></Button>
        </TooltipTrigger>
        <TooltipContent>Export timeline (e)</TooltipContent>
      </Tooltip>
      <Tooltip>
        <TooltipTrigger as-child>
          <Button variant="ghost" size="icon-sm" aria-label="Keyboard shortcuts" @click="ui.showShortcuts = true"><KeyboardIcon /></Button>
        </TooltipTrigger>
        <TooltipContent>Keyboard shortcuts (?)</TooltipContent>
      </Tooltip>
    </div>
  </header>
</template>
