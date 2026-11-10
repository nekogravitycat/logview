<script setup lang="ts">
import type { FieldCondition, FieldOp } from '@/lib/filter'
import { LaptopIcon, XIcon } from '@lucide/vue'
import { computed } from 'vue'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Toggle } from '@/components/ui/toggle'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { FIELD_OP_LABELS, FIELD_OPS, fieldConditionError } from '@/lib/filter'

const props = defineProps<{ listId: string }>()
const emit = defineEmits<{ remove: [] }>()
const cond = defineModel<FieldCondition>({ required: true })

const err = computed(() => (cond.value.enabled ? fieldConditionError(cond.value) : null))
</script>

<template>
  <div class="flex flex-col gap-1">
    <div class="flex items-center gap-1">
      <Checkbox v-model="cond.enabled" aria-label="Enabled" />
      <Input
        v-model="cond.key" placeholder="field" class="h-7 w-32 font-log text-xs" :list="props.listId"
        spellcheck="false" autocomplete="off" aria-label="Field name"
      />
      <Select :model-value="cond.op" @update:model-value="(v) => (cond.op = v as FieldOp)">
        <SelectTrigger size="sm" class="h-7 w-24 px-2 text-xs" aria-label="Operator"><SelectValue /></SelectTrigger>
        <SelectContent>
          <SelectItem v-for="op in FIELD_OPS" :key="op" :value="op" class="text-xs">{{ FIELD_OP_LABELS[op] }}</SelectItem>
        </SelectContent>
      </Select>
      <Input
        v-if="cond.op !== 'exists'" v-model="cond.value" placeholder="value" class="h-7 min-w-0 flex-1 font-log text-xs"
        :aria-invalid="!!err" spellcheck="false" autocomplete="off" aria-label="Value"
      />
      <span v-else class="flex-1" />
      <Tooltip v-if="cond.op !== 'exists'">
        <TooltipTrigger as-child>
          <Toggle v-model="cond.caseSensitive" size="sm" class="h-7 min-w-7 px-1.5 text-xs" aria-label="Case sensitive">Aa</Toggle>
        </TooltipTrigger>
        <TooltipContent>Case sensitive</TooltipContent>
      </Tooltip>
      <Tooltip>
        <TooltipTrigger as-child>
          <span class="inline-flex size-7 shrink-0 items-center justify-center text-muted-foreground" aria-label="Runs locally">
            <LaptopIcon class="size-4" />
          </span>
        </TooltipTrigger>
        <TooltipContent class="max-w-72">
          <div class="font-medium">Local</div>
          Field conditions need the line to be parsed first, so they always run in the browser.
        </TooltipContent>
      </Tooltip>
      <Button variant="ghost" size="icon-sm" aria-label="Remove condition" @click="emit('remove')"><XIcon /></Button>
    </div>
    <p v-if="err" class="pl-6 text-xs text-destructive">{{ err }}</p>
  </div>
</template>
