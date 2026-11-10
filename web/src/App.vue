<script setup lang="ts">
import { useDebounceFn, useEventListener } from '@vueuse/core'
import { onMounted, ref, watch } from 'vue'
import AppHeader from '@/components/AppHeader.vue'
import DetailPane from '@/components/DetailPane.vue'
import ExportDialog from '@/components/ExportDialog.vue'
import ShortcutsDialog from '@/components/ShortcutsDialog.vue'
import Timeline from '@/components/Timeline.vue'
import { Toaster } from '@/components/ui/sonner'
import { TooltipProvider } from '@/components/ui/tooltip'
import { useTimeline } from '@/composables/useTimeline'
import { readHashState, writeHashState } from '@/lib/url'
import { useConfigStore } from '@/stores/config'
import { useHostsStore } from '@/stores/hosts'
import { useUiStore } from '@/stores/ui'
import { useViewsStore } from '@/stores/views'

const cfg = useConfigStore()
const hs = useHostsStore()
const vs = useViewsStore()
const ui = useUiStore()
const tl = useTimeline()

const header = ref<InstanceType<typeof AppHeader> | null>(null)
const detail = ref<InstanceType<typeof DetailPane> | null>(null)
const ready = ref(false)

onMounted(async () => {
  await Promise.all([cfg.load(), hs.loadHosts()])
  const saved = readHashState()
  if (saved && saved.views.length) {
    vs.restore(saved)
  }
  else {
    if (saved)
      vs.restore(saved)
    vs.tz = saved?.tz ?? cfg.config.timeline.timezone
    vs.add()
  }
  ready.value = true
})

// F-7.1: keep the screen state in the URL.
const persist = useDebounceFn(() => writeHashState(vs.snapshot()), 300)
watch(() => [vs.views, vs.range, vs.tz], () => ready.value && persist(), { deep: true })

// A pasted link that differs only in the hash does not reload the page.
useEventListener(window, 'hashchange', () => {
  const s = readHashState()
  if (s && ready.value)
    vs.restore(s)
})

function typing(e: KeyboardEvent) {
  const t = e.target
  if (!(t instanceof HTMLElement))
    return false
  return t.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(t.tagName) || !!t.closest('[role="dialog"],[role="listbox"],[role="menu"]')
}

function focusView(dir: 1 | -1) {
  const list = vs.views
  if (!list.length)
    return
  const i = list.findIndex(v => v.id === ui.focusedView)
  const next = list[(i < 0 ? (dir > 0 ? 0 : list.length - 1) : (i + dir + list.length) % list.length)]!
  ui.focusedView = next.id
  document.querySelector(`[data-view-id="${next.id}"]`)?.scrollIntoView({ inline: 'nearest', block: 'nearest' })
}

useEventListener(window, 'keydown', (e: KeyboardEvent) => {
  if (e.key === 'F3') {
    e.preventDefault()
    tl.gotoHit(e.shiftKey ? -1 : 1)
    return
  }
  if ((e.ctrlKey || e.metaKey) && e.key === 's') {
    e.preventDefault()
    header.value?.saveWorkspace()
    return
  }
  if (typing(e))
    return
  if ((e.ctrlKey || e.metaKey) && e.key === 'c' && ui.selection && !window.getSelection()?.toString()) {
    e.preventDefault()
    detail.value?.copySelection()
    return
  }
  if (e.ctrlKey || e.metaKey || e.altKey)
    return
  switch (e.key) {
    case '/': e.preventDefault(); header.value?.focusSearch(); break
    case 'n': tl.gotoHit(1); break
    case 'N': tl.gotoHit(-1); break
    case 'j': case 'ArrowDown': e.preventDefault(); tl.moveSelection(1); break
    case 'k': case 'ArrowUp': e.preventDefault(); tl.moveSelection(-1); break
    case '[': focusView(-1); break
    case ']': focusView(1); break
    case 'l': vs.setAllLive(!vs.anyLive); break
    case 'a': header.value?.addView(); break
    case 'r': vs.refresh(); break
    case 'e': ui.showExport = true; break
    case '?': ui.showShortcuts = true; break
    case 'Escape':
      if (ui.selected || ui.selection) {
        ui.selected = null
        ui.selection = null
      }
      else {
        ui.setHighlight('')
      }
      break
  }
})
</script>

<template>
  <TooltipProvider :delay-duration="400">
    <div class="flex h-full flex-col bg-background text-foreground">
      <AppHeader ref="header" />
      <div v-if="cfg.error || hs.error" class="border-b bg-destructive/10 px-3 py-1.5 text-xs text-destructive">
        {{ cfg.error ?? hs.error?.message }}
      </div>
      <Timeline v-if="ready" />
      <div v-else class="flex-1" />
      <DetailPane ref="detail" />
    </div>
    <ShortcutsDialog />
    <ExportDialog />
    <Toaster position="bottom-right" :theme="ui.dark ? 'dark' : 'light'" />
  </TooltipProvider>
</template>
