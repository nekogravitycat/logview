<script setup lang="ts">
import type { Level } from '@/lib/types'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { LEVELS } from '@/lib/types'
import LevelMark from './LevelMark.vue'

const level = defineModel<Level>({ required: true })
</script>

<template>
  <Select v-model="level">
    <SelectTrigger size="sm" class="h-7 gap-1 px-2 text-xs" aria-label="Minimum level">
      <span class="text-muted-foreground">≥</span>
      <SelectValue />
    </SelectTrigger>
    <SelectContent>
      <SelectItem v-for="l in LEVELS" :key="l" :value="l" class="text-xs">
        <LevelMark :level="l" /> {{ l }}
      </SelectItem>
    </SelectContent>
  </Select>
</template>
