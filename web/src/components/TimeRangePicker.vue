<script setup lang="ts">
import type { TimeRange } from '@/lib/time'
import { CalendarClockIcon, CheckIcon } from '@lucide/vue'
import { computed, ref, useId, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Separator } from '@/components/ui/separator'
import { rangeLabel, RELATIVE_PRESETS, resolveRange, toLocalInput, tzLabel } from '@/lib/time'
import { useViewsStore } from '@/stores/views'

/**
 * Picks a time range. With `inherit`, null means "use the global range"
 * and the picker is rendered compactly for a view header (F-2.3).
 */
const props = defineProps<{ inherit?: boolean }>()
const range = defineModel<TimeRange | null>({ required: true })

const vs = useViewsStore()
const uid = useId()
const open = ref(false)
const from = ref('')
const to = ref('')
const error = ref('')

const effective = computed(() => range.value ?? vs.range)

watch(open, (o) => {
  if (!o)
    return
  const r = resolveRange(effective.value)
  from.value = toLocalInput(r.since)
  to.value = toLocalInput(r.until)
  error.value = ''
})

const label = computed(() => rangeLabel(effective.value, vs.tz))

function pick(minutes: number) {
  range.value = { kind: 'relative', minutes }
  open.value = false
}

function applyCustom() {
  const f = new Date(from.value)
  const t = new Date(to.value)
  if (Number.isNaN(f.getTime()) || Number.isNaN(t.getTime()) || t <= f) {
    error.value = 'End must be after start.'
    return
  }
  range.value = { kind: 'absolute', from: f.toISOString(), to: t.toISOString() }
  open.value = false
}
</script>

<template>
  <Popover v-model:open="open">
    <PopoverTrigger as-child>
      <button
        v-if="props.inherit" type="button"
        class="inline-flex h-5 max-w-full items-center gap-1 rounded-full px-1.5 text-[11px] whitespace-nowrap hover:bg-muted"
        :class="range ? 'bg-primary/10 text-primary' : 'text-muted-foreground'"
        :title="range ? 'This view has its own time range' : 'Uses the global time range; click to override'"
      >
        <CalendarClockIcon class="size-3" /> <span class="truncate">{{ range ? label : 'global range' }}</span>
      </button>
      <Button v-else variant="outline" size="sm" class="gap-1.5">
        <CalendarClockIcon /> <span class="max-w-72 truncate">{{ label }}</span>
      </Button>
    </PopoverTrigger>
    <PopoverContent class="w-80" align="start">
      <div class="flex flex-col">
        <button
          v-if="props.inherit" type="button"
          class="flex items-center justify-between rounded-md px-2 py-1.5 text-left text-sm hover:bg-muted"
          @click="range = null; open = false"
        >
          Use the global range ({{ rangeLabel(vs.range, vs.tz) }})
          <CheckIcon v-if="!range" class="size-4" />
        </button>
        <button
          v-for="p in RELATIVE_PRESETS" :key="p.minutes" type="button"
          class="flex items-center justify-between rounded-md px-2 py-1.5 text-left text-sm hover:bg-muted"
          @click="pick(p.minutes)"
        >
          {{ p.label }}
          <CheckIcon v-if="range?.kind === 'relative' && range.minutes === p.minutes" class="size-4" />
        </button>
      </div>
      <Separator />
      <div class="flex flex-col gap-2">
        <div class="text-xs font-medium">Custom range</div>
        <div class="grid grid-cols-[3rem_1fr] items-center gap-2">
          <Label :for="`range-from-${uid}`" class="text-xs text-muted-foreground">From</Label>
          <Input :id="`range-from-${uid}`" v-model="from" type="datetime-local" step="1" class="h-7 text-xs" />
          <Label :for="`range-to-${uid}`" class="text-xs text-muted-foreground">To</Label>
          <Input :id="`range-to-${uid}`" v-model="to" type="datetime-local" step="1" class="h-7 text-xs" />
        </div>
        <p class="text-[11px] text-muted-foreground">Times are in your local time zone: {{ tzLabel('local') }}</p>
        <p v-if="error" class="text-xs text-destructive">{{ error }}</p>
        <Button size="sm" @click="applyCustom">Apply</Button>
      </div>
    </PopoverContent>
  </Popover>
</template>
