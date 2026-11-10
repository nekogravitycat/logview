<script setup lang="ts">
import type { ViewState } from '@/stores/views'
import { ChevronRightIcon, CopyCheckIcon, PlusIcon } from '@lucide/vue'
import { computed, ref, useId } from 'vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Toggle } from '@/components/ui/toggle'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { excludePlacement, includePlacement, newCondition, newFieldCondition } from '@/lib/filter'
import { useConfigStore } from '@/stores/config'
import { useViewsStore } from '@/stores/views'
import ConditionRow from './ConditionRow.vue'
import FieldConditionRow from './FieldConditionRow.vue'
import LevelSelect from './LevelSelect.vue'

const props = defineProps<{ view: ViewState, multipleViews: boolean }>()
const emit = defineEmits<{ applyAll: [] }>()
const cfg = useConfigStore()
const vs = useViewsStore()
const listId = `fields-${useId()}`
const f = computed(() => props.view.filter)

function toggleNoise(label: string, on: boolean) {
  f.value.noise = on ? [...f.value.noise, label] : f.value.noise.filter(n => n !== label)
}

/** Field names seen in this view's loaded lines, most frequent first, for autocomplete. */
const fieldKeys = computed(() => {
  const d = vs.dataOf(props.view.id)
  void d.version
  const counts = new Map<string, number>()
  const lines = d.lines
  const step = Math.max(1, Math.floor(lines.length / 3000))
  for (let i = 0; i < lines.length; i += step) {
    for (const [k] of lines[i]!.f ?? []) counts.set(k, (counts.get(k) ?? 0) + 1)
  }
  const p = cfg.config.parse
  const extracted = [...(props.view.parse?.levelKeys ?? p.levelKeys).slice(0, 1), ...(props.view.parse?.messageKeys ?? p.messageKeys).slice(0, 1)]
  return [...[...counts.entries()].sort((a, b) => b[1] - a[1]).map(([k]) => k).slice(0, 100), ...extracted]
})

// ── Parsing (F-3.6) ───────────────────────────────────────
const showParse = ref(!!props.view.parse || !props.view.multiline)
type ParseKey = 'levelKeys' | 'messageKeys' | 'timeKeys'
const parseFields: { key: ParseKey, label: string }[] = [
  { key: 'levelKeys', label: 'Level fields' },
  { key: 'messageKeys', label: 'Message fields' },
  { key: 'timeKeys', label: 'Service time fields' },
]

function parseText(k: ParseKey) {
  return props.view.parse?.[k]?.join(', ') ?? ''
}

function setParse(k: ParseKey, text: string) {
  const list = text.split(',').map(s => s.trim()).filter(Boolean)
  const next = { ...(props.view.parse ?? {}) }
  if (list.length)
    next[k] = list
  else
    delete next[k]
  // eslint-disable-next-line vue/no-mutating-props
  props.view.parse = Object.keys(next).length ? next : null
}
</script>

<template>
  <div class="flex max-h-[70vh] min-w-0 flex-col gap-4 overflow-x-hidden overflow-y-auto pr-1">
    <div class="flex items-center justify-between gap-2">
      <Label class="text-xs text-muted-foreground">Minimum level</Label>
      <LevelSelect v-model="f.minLevel" />
    </div>

    <section class="flex flex-col gap-1.5">
      <div class="flex items-center justify-between">
        <Label class="text-xs text-muted-foreground">Include</Label>
        <div class="flex items-center gap-1">
          <ToggleGroup
            v-if="f.include.length > 1" type="single" size="sm" variant="outline"
            :model-value="f.includeMode" @update:model-value="(v: any) => v && (f.includeMode = v)"
          >
            <ToggleGroupItem value="and" class="h-6 px-2 text-xs">AND</ToggleGroupItem>
            <ToggleGroupItem value="or" class="h-6 px-2 text-xs">OR</ToggleGroupItem>
          </ToggleGroup>
          <Button variant="ghost" size="xs" @click="f.include.push(newCondition())">
            <PlusIcon /> Add
          </Button>
        </div>
      </div>
      <ConditionRow
        v-for="(c, i) in f.include" :key="c.id" v-model="f.include[i]!" placeholder="text or regex"
        :placement="includePlacement(f, c)" @remove="f.include.splice(i, 1)"
      />
      <p v-if="!f.include.length" class="text-xs text-muted-foreground">Show all lines.</p>
    </section>

    <section class="flex flex-col gap-1.5">
      <div class="flex items-center justify-between">
        <Label class="text-xs text-muted-foreground">Exclude (any match hides the line)</Label>
        <Button variant="ghost" size="xs" @click="f.exclude.push(newCondition('', { caseSensitive: true }))">
          <PlusIcon /> Add
        </Button>
      </div>
      <ConditionRow
        v-for="(c, i) in f.exclude" :key="c.id" v-model="f.exclude[i]!" placeholder="text or regex"
        :placement="excludePlacement(c)" @remove="f.exclude.splice(i, 1)"
      />
      <div v-if="cfg.config.noise.length" class="flex flex-wrap gap-1 pt-1">
        <Toggle
          v-for="n in cfg.config.noise" :key="n.label" size="sm" variant="outline" class="h-6 rounded-full px-2.5 text-xs"
          :model-value="f.noise.includes(n.label)" :title="n.exclude.join('\n')"
          @update:model-value="(on: boolean) => toggleNoise(n.label, on)"
        >
          {{ n.label }}
        </Toggle>
      </div>
    </section>

    <section class="flex flex-col gap-1.5">
      <div class="flex items-center justify-between">
        <Label class="text-xs text-muted-foreground">Field conditions (all must hold)</Label>
        <Button variant="ghost" size="xs" @click="f.fields.push(newFieldCondition())">
          <PlusIcon /> Add
        </Button>
      </div>
      <datalist :id="listId">
        <option v-for="k in fieldKeys" :key="k" :value="k" />
      </datalist>
      <FieldConditionRow
        v-for="(c, i) in f.fields" :key="c.id" v-model="f.fields[i]!" :list-id="listId"
        @remove="f.fields.splice(i, 1)"
      />
    </section>

    <section class="flex items-center justify-between gap-2">
      <div class="flex flex-col">
        <Label class="text-xs text-muted-foreground" for="view-offset">View offset (ms)</Label>
        <span class="text-[11px] text-muted-foreground/80">Added to every line's time in this view.</span>
      </div>
      <Input
        id="view-offset" type="number" step="1" class="h-7 w-28 text-right font-log text-xs"
        :model-value="f.offsetMs" @update:model-value="(v) => (f.offsetMs = Number(v) || 0)"
      />
    </section>

    <section class="flex flex-col gap-2">
      <button type="button" class="flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground" @click="showParse = !showParse">
        <ChevronRightIcon class="size-3.5 transition-transform" :class="{ 'rotate-90': showParse }" />
        Parsing
        <span v-if="view.parse || !view.multiline" class="text-primary">· customized</span>
      </button>
      <template v-if="showParse">
        <label class="flex items-center justify-between gap-2 text-xs">
          <span>
            Merge multi-line entries
            <span class="block text-[11px] text-muted-foreground">Stack traces: indented lines, "Caused by:", "... N more" within {{ cfg.config.parse.multilineWindow }}.</span>
          </span>
          <Switch v-model="view.multiline" />
        </label>
        <div v-for="p in parseFields" :key="p.key" class="grid grid-cols-[7.5rem_minmax(0,1fr)] items-center gap-2">
          <Label class="text-xs text-muted-foreground">{{ p.label }}</Label>
          <Input
            :model-value="parseText(p.key)" class="h-7 font-log text-xs" spellcheck="false"
            :placeholder="cfg.config.parse[p.key].join(', ') || 'default'"
            @change="(e: Event) => setParse(p.key, (e.target as HTMLInputElement).value)"
          />
        </div>
        <p class="text-[11px] text-muted-foreground">Comma-separated; empty uses the configuration. Changing these reloads the view.</p>
      </template>
    </section>

    <Button v-if="props.multipleViews" variant="outline" size="sm" @click="emit('applyAll')">
      <CopyCheckIcon /> Apply these filters to all views
    </Button>
  </div>
</template>
