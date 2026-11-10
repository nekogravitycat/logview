<script setup lang="ts">
import { DownloadIcon, ShieldAlertIcon } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { useTimeline } from '@/composables/useTimeline'
import { download, exportRows, stamp } from '@/lib/export'
import { useUiStore } from '@/stores/ui'
import { useViewsStore } from '@/stores/views'

const ui = useUiStore()
const vs = useViewsStore()
const tl = useTimeline()

const format = ref<'text' | 'jsonl'>('text')
const scope = ref<'all' | 'selection'>('all')

watch(() => ui.showExport, (open) => {
  if (open)
    scope.value = ui.selection ? 'selection' : 'all'
})

const range = computed<[number, number]>(() =>
  scope.value === 'selection' && ui.selection ? ui.selection : [0, tl.rows.value.length - 1])

const count = computed(() => {
  let n = 0
  const [a, b] = range.value
  for (let i = a; i <= b; i++) {
    if (tl.rows.value[i]?.k === 'line')
      n++
  }
  return n
})

function run() {
  const [a, b] = range.value
  const views = vs.views.map(v => ({ host: v.host, container: v.container }))
  const { body, count: n } = exportRows(tl.rows.value, tl.sources.value, views, format.value, vs.tz, a, b)
  const ext = format.value === 'jsonl' ? 'jsonl' : 'log'
  download(`logview-${stamp()}.${ext}`, body, format.value === 'jsonl' ? 'application/x-ndjson' : 'text/plain')
  toast.success(`Exported ${n.toLocaleString('en-US')} lines`)
  ui.showExport = false
}
</script>

<template>
  <Dialog v-model:open="ui.showExport">
    <DialogContent class="max-w-md">
      <DialogHeader>
        <DialogTitle>Export timeline</DialogTitle>
        <DialogDescription>Lines are exported in timeline order with corrected times, exactly as currently filtered.</DialogDescription>
      </DialogHeader>
      <div class="flex flex-col gap-3 text-sm">
        <div class="flex items-center justify-between gap-2">
          <Label>Format</Label>
          <ToggleGroup v-model="format" type="single" variant="outline" size="sm">
            <ToggleGroupItem value="text">Text</ToggleGroupItem>
            <ToggleGroupItem value="jsonl">JSON Lines</ToggleGroupItem>
          </ToggleGroup>
        </div>
        <div class="flex items-center justify-between gap-2">
          <Label>Lines</Label>
          <ToggleGroup v-model="scope" type="single" variant="outline" size="sm">
            <ToggleGroupItem value="all">All visible</ToggleGroupItem>
            <ToggleGroupItem value="selection" :disabled="!ui.selection">Selection</ToggleGroupItem>
          </ToggleGroup>
        </div>
        <p class="text-xs text-muted-foreground">
          {{ format === 'jsonl' ? 'One JSON object per line: time, sourceTime, host, container, level, message, fields, raw.' : 'time [host/container] LEVEL raw line' }}
        </p>
        <div class="flex gap-2 rounded-md bg-amber-500/10 p-2.5 text-xs text-amber-800 dark:text-amber-200">
          <ShieldAlertIcon class="mt-0.5 size-4 shrink-0" />
          <span>The file will contain log content, which may include personal data, tokens or other secrets. Store and share it accordingly.</span>
        </div>
      </div>
      <DialogFooter>
        <Button variant="ghost" @click="ui.showExport = false">Cancel</Button>
        <Button :disabled="!count" @click="run">
          <DownloadIcon /> Download {{ count.toLocaleString('en-US') }} lines
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
