<script setup lang="ts">
import type { Condition, Placement } from '@/lib/filter'
import { CloudIcon, LaptopIcon, XIcon } from '@lucide/vue'
import { computed } from 'vue'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Toggle } from '@/components/ui/toggle'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { conditionError } from '@/lib/filter'

const props = defineProps<{ placement: Placement, placeholder: string }>()
const emit = defineEmits<{ remove: [] }>()
const cond = defineModel<Condition>({ required: true })

const err = computed(() => (cond.value.enabled ? conditionError(cond.value) : null))
</script>

<template>
  <div class="flex flex-col gap-1">
    <div class="flex items-center gap-1">
      <Checkbox v-model="cond.enabled" aria-label="Enabled" />
      <Input
        v-model="cond.text" :placeholder="props.placeholder" class="h-7 flex-1 font-log text-xs"
        :aria-invalid="!!err" spellcheck="false" autocomplete="off"
      />
      <Tooltip>
        <TooltipTrigger as-child>
          <Toggle v-model="cond.regex" size="sm" class="h-7 min-w-7 px-1.5 font-log text-xs" aria-label="Regular expression">.*</Toggle>
        </TooltipTrigger>
        <TooltipContent>Regular expression (JavaScript syntax, evaluated locally)</TooltipContent>
      </Tooltip>
      <Tooltip>
        <TooltipTrigger as-child>
          <Toggle v-model="cond.caseSensitive" size="sm" class="h-7 min-w-7 px-1.5 text-xs" aria-label="Case sensitive">Aa</Toggle>
        </TooltipTrigger>
        <TooltipContent>Case sensitive</TooltipContent>
      </Tooltip>
      <Tooltip>
        <TooltipTrigger as-child>
          <span
            class="inline-flex size-7 shrink-0 items-center justify-center rounded-md"
            :class="{
              'text-primary': props.placement.where === 'remote',
              'text-muted-foreground': props.placement.where === 'local',
              'opacity-30': props.placement.where === 'off',
            }"
            :aria-label="props.placement.where === 'remote' ? 'Runs on remote host' : 'Runs locally'"
          >
            <CloudIcon v-if="props.placement.where === 'remote'" class="size-4" />
            <LaptopIcon v-else class="size-4" />
          </span>
        </TooltipTrigger>
        <TooltipContent class="max-w-72">
          <div class="font-medium">{{ props.placement.where === 'remote' ? 'Remote' : props.placement.where === 'local' ? 'Local' : 'Not applied' }}</div>
          <div>{{ props.placement.reason }}</div>
        </TooltipContent>
      </Tooltip>
      <Button variant="ghost" size="icon-sm" aria-label="Remove condition" @click="emit('remove')">
        <XIcon />
      </Button>
    </div>
    <p v-if="err" class="pl-6 text-xs text-destructive">{{ err }}</p>
  </div>
</template>
