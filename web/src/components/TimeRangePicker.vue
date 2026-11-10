<script setup lang="ts">
import { CalendarClockIcon, CheckIcon } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Separator } from '@/components/ui/separator'
import { rangeLabel, RELATIVE_PRESETS, resolveRange, toLocalInput, tzLabel } from '@/lib/time'
import { useViewsStore } from '@/stores/views'

const vs = useViewsStore()
const open = ref(false)
const from = ref('')
const to = ref('')
const error = ref('')

watch(open, (o) => {
  if (!o)
    return
  const r = resolveRange(vs.range)
  from.value = toLocalInput(r.since)
  to.value = toLocalInput(r.until)
  error.value = ''
})

const label = computed(() => rangeLabel(vs.range, vs.tz))

function pick(minutes: number) {
  vs.range = { kind: 'relative', minutes }
  open.value = false
}

function applyCustom() {
  const f = new Date(from.value)
  const t = new Date(to.value)
  if (Number.isNaN(f.getTime()) || Number.isNaN(t.getTime()) || t <= f) {
    error.value = 'End must be after start.'
    return
  }
  vs.range = { kind: 'absolute', from: f.toISOString(), to: t.toISOString() }
  open.value = false
}
</script>

<template>
  <Popover v-model:open="open">
    <PopoverTrigger as-child>
      <Button variant="outline" size="sm" class="gap-1.5">
        <CalendarClockIcon /> <span class="max-w-72 truncate">{{ label }}</span>
      </Button>
    </PopoverTrigger>
    <PopoverContent class="w-80" align="start">
      <div class="flex flex-col">
        <button
          v-for="p in RELATIVE_PRESETS" :key="p.minutes" type="button"
          class="flex items-center justify-between rounded-md px-2 py-1.5 text-left text-sm hover:bg-muted"
          @click="pick(p.minutes)"
        >
          {{ p.label }}
          <CheckIcon v-if="vs.range.kind === 'relative' && vs.range.minutes === p.minutes" class="size-4" />
        </button>
      </div>
      <Separator />
      <div class="flex flex-col gap-2">
        <div class="text-xs font-medium">Custom range</div>
        <div class="grid grid-cols-[3rem_1fr] items-center gap-2">
          <Label for="range-from" class="text-xs text-muted-foreground">From</Label>
          <Input id="range-from" v-model="from" type="datetime-local" step="1" class="h-7 text-xs" />
          <Label for="range-to" class="text-xs text-muted-foreground">To</Label>
          <Input id="range-to" v-model="to" type="datetime-local" step="1" class="h-7 text-xs" />
        </div>
        <p class="text-[11px] text-muted-foreground">Times are in your local time zone: {{ tzLabel('local') }}</p>
        <p v-if="error" class="text-xs text-destructive">{{ error }}</p>
        <Button size="sm" @click="applyCustom">Apply</Button>
      </div>
    </PopoverContent>
  </Popover>
</template>
