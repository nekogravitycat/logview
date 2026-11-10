<script setup lang="ts">
import type { Container } from '@/lib/types'
import { CheckIcon, ChevronsUpDownIcon, HistoryIcon, Loader2Icon, RefreshCwIcon, ServerIcon, BoxIcon } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList, CommandSeparator } from '@/components/ui/command'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useHostsStore } from '@/stores/hosts'

const host = defineModel<string | null>('host', { required: true })
const container = defineModel<string | null>('container', { required: true })

const hs = useHostsStore()
const hostOpen = ref(false)
const ctOpen = ref(false)

const groups = computed(() => {
  const map = new Map<string, typeof hs.hosts>()
  for (const h of hs.hosts) {
    const g = h.group ?? (h.local ? '' : 'SSH hosts')
    if (!map.has(g))
      map.set(g, [])
    map.get(g)!.push(h)
  }
  return [...map.entries()]
})

const recents = computed(() => hs.recents.filter(r => hs.host(r.host)))

const hostLabel = computed(() => hs.host(host.value)?.label ?? host.value)
const ctState = computed(() => (host.value ? hs.containers[host.value] : undefined))

const duplicateNames = computed(() => {
  const seen = new Map<string, number>()
  for (const c of ctState.value?.list ?? []) seen.set(c.name, (seen.get(c.name) ?? 0) + 1)
  return seen
})

const selectedContainer = computed(() => ctState.value?.list.find(c => c.name === container.value))

function statusDot(id: string) {
  switch (hs.status[id]) {
    case 'ok': return 'bg-emerald-500'
    case 'connecting': return 'bg-amber-400 animate-pulse'
    case 'failed': return 'bg-red-500'
    default: return 'bg-muted-foreground/30'
  }
}

function statusText(id: string) {
  switch (hs.status[id]) {
    case 'ok': return 'Available'
    case 'connecting': return 'Connecting…'
    case 'failed': return `Failed: ${hs.statusError[id]?.message ?? ''}`
    default: return 'Not probed'
  }
}

// Set when a new host was picked: the container picker opens once the host
// popover has finished closing, otherwise its focus restore dismisses it.
let openContainersNext = false

function pickHost(id: string) {
  hostOpen.value = false
  if (host.value !== id) {
    host.value = id
    container.value = null
    openContainersNext = true
  }
  hs.loadContainers(id)
}

function onHostClosed(e: Event) {
  if (!openContainersNext)
    return
  openContainersNext = false
  e.preventDefault()
  ctOpen.value = true
}

function pickRecent(h: string, c: string) {
  hostOpen.value = false
  host.value = h
  container.value = c
  hs.loadContainers(h)
}

function pickContainer(c: Container) {
  container.value = c.name
  ctOpen.value = false
}

watch(ctOpen, (open) => {
  if (open && host.value)
    hs.loadContainers(host.value)
})

watch(host, (h) => {
  if (h && !hs.containers[h])
    hs.loadContainers(h)
}, { immediate: true })

function ago(iso: string) {
  const d = Date.parse(iso)
  if (Number.isNaN(d))
    return ''
  return new Date(d).toLocaleString()
}

function containerLabel(c: Container) {
  return (duplicateNames.value.get(c.name) ?? 0) > 1 ? `${c.name} · ${ago(c.created)}` : c.name
}
</script>

<template>
  <div class="flex min-w-0 items-center gap-1">
    <Popover v-model:open="hostOpen">
      <PopoverTrigger as-child>
        <Button variant="outline" size="sm" class="min-w-0 max-w-[45%] justify-between gap-1.5 px-2" aria-label="Host">
          <span v-if="host" class="size-2 shrink-0 rounded-full" :class="statusDot(host)" />
          <ServerIcon v-else class="opacity-50" />
          <span class="truncate">{{ hostLabel ?? 'Host' }}</span>
          <ChevronsUpDownIcon class="opacity-50" />
        </Button>
      </PopoverTrigger>
      <PopoverContent class="w-80 p-0" align="start" @close-auto-focus="onHostClosed">
        <Command>
          <CommandInput placeholder="Filter hosts…" />
          <CommandList class="max-h-96">
            <CommandEmpty>No host matches.</CommandEmpty>
            <template v-if="recents.length">
              <CommandGroup heading="Recent">
                <CommandItem
                  v-for="r in recents" :key="`${r.host}/${r.container}`" :value="`recent:${r.host}/${r.container}`"
                  @select="pickRecent(r.host, r.container)"
                >
                  <HistoryIcon class="opacity-50" />
                  <span class="truncate">{{ hs.host(r.host)?.label }} / {{ r.container }}</span>
                </CommandItem>
              </CommandGroup>
              <CommandSeparator />
            </template>
            <CommandGroup v-for="[g, list] in groups" :key="g" :heading="g || undefined">
              <CommandItem v-for="h in list" :key="h.id" :value="h.id" @select="pickHost(h.id)">
                <span class="size-2 shrink-0 rounded-full" :class="statusDot(h.id)" />
                <div class="flex min-w-0 flex-1 flex-col">
                  <span class="truncate">{{ h.label }}<span v-if="h.label !== h.id" class="text-muted-foreground"> · {{ h.id }}</span></span>
                  <span class="truncate text-xs text-muted-foreground" :class="{ 'text-destructive': hs.status[h.id] === 'failed' }">{{ statusText(h.id) }}</span>
                </div>
                <CheckIcon v-if="host === h.id" class="ml-auto" />
              </CommandItem>
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>

    <Popover v-model:open="ctOpen">
      <PopoverTrigger as-child>
        <Button
          variant="outline" size="sm" class="min-w-0 flex-1 justify-between gap-1.5 px-2" :disabled="!host"
          aria-label="Container"
        >
          <Loader2Icon v-if="ctState?.loading && !container" class="animate-spin opacity-60" />
          <BoxIcon v-else class="opacity-50" />
          <span class="truncate" :class="{ 'text-muted-foreground': !container, 'opacity-60': selectedContainer && selectedContainer.state !== 'running' }">
            {{ container ?? 'Container' }}
          </span>
          <ChevronsUpDownIcon class="ml-auto opacity-50" />
        </Button>
      </PopoverTrigger>
      <PopoverContent class="w-96 p-0" align="start">
        <Command>
          <div class="flex items-center gap-1 pr-1">
            <CommandInput placeholder="Filter containers…" class="flex-1" />
            <Tooltip>
              <TooltipTrigger as-child>
                <Button variant="ghost" size="icon-sm" aria-label="Refresh containers" @click="host && hs.loadContainers(host, true)">
                  <RefreshCwIcon :class="{ 'animate-spin': ctState?.loading }" />
                </Button>
              </TooltipTrigger>
              <TooltipContent>Refresh container list</TooltipContent>
            </Tooltip>
          </div>
          <div v-if="ctState?.error" class="m-2 rounded-md bg-destructive/10 p-2 text-xs text-destructive">
            <div class="font-medium">{{ ctState.error.message }}</div>
            <div v-if="ctState.error.hint" class="mt-1 opacity-90">{{ ctState.error.hint }}</div>
            <pre v-if="ctState.error.detail" class="mt-1 whitespace-pre-wrap font-log opacity-75">{{ ctState.error.detail }}</pre>
          </div>
          <div v-else-if="ctState?.loading && !ctState.list.length" class="flex items-center gap-2 p-3 text-sm text-muted-foreground">
            <Loader2Icon class="size-4 animate-spin" /> Connecting to {{ hostLabel }}…
          </div>
          <p v-if="ctState && !ctState.loading && !ctState.error && !ctState.list.length" class="p-3 text-sm text-muted-foreground">
            No containers on {{ hostLabel }}.
          </p>
          <CommandList class="max-h-96">
            <CommandEmpty v-if="!ctState?.loading && !ctState?.error">No container matches.</CommandEmpty>
            <!-- CommandItem requires a CommandGroup parent; without it every item fails to render. -->
            <CommandGroup>
            <CommandItem
              v-for="c in ctState?.list ?? []" :key="c.id" :value="c.id"
              :class="{ 'opacity-55': c.state !== 'running' }" @select="pickContainer(c)"
            >
              <span class="size-2 shrink-0 rounded-full" :class="c.state === 'running' ? 'bg-emerald-500' : 'bg-muted-foreground/40'" />
              <div class="flex min-w-0 flex-1 flex-col">
                <span class="truncate font-medium">{{ containerLabel(c) }}</span>
                <span class="truncate text-xs text-muted-foreground">
                  <template v-if="c.composeProject">{{ c.composeProject }}/{{ c.composeService }} · </template>{{ c.status }} · {{ c.image }}
                </span>
              </div>
              <CheckIcon v-if="container === c.name" class="ml-auto" />
            </CommandItem>
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  </div>
</template>
