<script setup lang="ts">
import type { ViewFilter } from '@/lib/filter'
import { CopyCheckIcon, PlusIcon } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { Toggle } from '@/components/ui/toggle'
import { excludePlacement, includePlacement, newCondition } from '@/lib/filter'
import { useConfigStore } from '@/stores/config'
import ConditionRow from './ConditionRow.vue'
import LevelSelect from './LevelSelect.vue'

const props = defineProps<{ multipleViews: boolean }>()
const emit = defineEmits<{ applyAll: [] }>()
const f = defineModel<ViewFilter>({ required: true })
const cfg = useConfigStore()

function toggleNoise(label: string, on: boolean) {
  f.value.noise = on ? [...f.value.noise, label] : f.value.noise.filter(n => n !== label)
}
</script>

<template>
  <div class="flex flex-col gap-4">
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

    <Button v-if="props.multipleViews" variant="outline" size="sm" @click="emit('applyAll')">
      <CopyCheckIcon /> Apply these filters to all views
    </Button>
  </div>
</template>
