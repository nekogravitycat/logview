<script setup lang="ts">
import { ClockIcon, Loader2Icon, TriangleAlertIcon } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { formatDuration, formatOffset } from '@/lib/time'
import { useHostsStore } from '@/stores/hosts'

const props = defineProps<{ host: string }>()
const hs = useHostsStore()
const c = computed(() => hs.clocks[props.host])
const failed = computed(() => c.value?.source === 'failed')
const isLocal = computed(() => !!hs.host(props.host)?.local)
const manualMs = ref('')
watch(c, v => (manualMs.value = v ? String(Math.round(v.offsetUs / 1000)) : ''), { immediate: true })

const label = computed(() => {
  if (!c.value)
    return 'clock …'
  if (failed.value)
    return 'clock unknown'
  return `clock ${formatOffset(Math.round(c.value.offsetUs / 1000) * 1000)}`
})

function setManual() {
  const ms = Number(manualMs.value)
  if (Number.isFinite(ms))
    hs.setManual(props.host, Math.round(ms * 1000))
}
</script>

<template>
  <Popover>
    <PopoverTrigger as-child>
      <button
        type="button"
        class="inline-flex h-5 items-center gap-1 rounded-full px-1.5 text-[11px] whitespace-nowrap hover:bg-muted"
        :class="failed ? 'bg-amber-500/15 text-amber-700 dark:text-amber-300' : 'text-muted-foreground'"
      >
        <TriangleAlertIcon v-if="failed" class="size-3" />
        <ClockIcon v-else class="size-3" />
        {{ label }}
        <span v-if="c && !failed" class="opacity-70">({{ c.source === 'manual' ? 'manual' : isLocal ? 'local daemon' : 'auto' }})</span>
      </button>
    </PopoverTrigger>
    <PopoverContent class="w-80 text-xs" align="start">
      <div class="font-medium text-sm">Clock offset · {{ hs.host(host)?.label }}</div>
      <p class="text-muted-foreground">
        Difference between this host's Docker daemon clock and your clock. Every line from this host is shifted by it so that
        hosts line up on one timeline.
      </p>
      <template v-if="c">
        <div v-if="failed" class="rounded-md bg-amber-500/15 p-2 text-amber-800 dark:text-amber-200">
          Measurement failed, so the offset is treated as 0. Cross-host ordering may be wrong.
          <div v-if="c.error" class="mt-1 opacity-80">{{ c.error.message }}</div>
        </div>
        <dl v-else class="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5">
          <dt class="text-muted-foreground">Offset</dt><dd class="font-log">{{ formatOffset(c.offsetUs) }}</dd>
          <dt class="text-muted-foreground">Source</dt><dd>{{ c.source === 'manual' ? 'Manual override' : 'Measured automatically' }}</dd>
          <template v-if="c.rttUs">
            <dt class="text-muted-foreground">Precision</dt><dd class="font-log">± {{ formatDuration(c.rttUs / 2) }} (RTT/2)</dd>
          </template>
          <template v-if="c.measuredAt && c.source !== 'manual'">
            <dt class="text-muted-foreground">Measured</dt><dd>{{ new Date(c.measuredAt).toLocaleTimeString() }}</dd>
          </template>
        </dl>
      </template>
      <div class="flex items-center gap-1.5">
        <Input v-model="manualMs" type="number" class="h-7 flex-1 font-log text-xs" aria-label="Manual offset in ms" @keydown.enter="setManual" />
        <span class="text-muted-foreground">ms</span>
        <Button size="xs" variant="outline" @click="setManual">Set</Button>
      </div>
      <div class="flex gap-1.5">
        <Button size="xs" variant="secondary" :disabled="hs.clockLoading[host]" @click="hs.remeasure(host)">
          <Loader2Icon v-if="hs.clockLoading[host]" class="animate-spin" /> Remeasure
        </Button>
        <Button v-if="c?.source === 'manual'" size="xs" variant="ghost" @click="hs.clearManual(host)">Clear manual</Button>
      </div>
    </PopoverContent>
  </Popover>
</template>
