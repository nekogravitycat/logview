<script setup lang="ts">
import type { Level } from '@/lib/types'

const props = defineProps<{ level?: Level, guessed?: boolean }>()
</script>

<template>
  <span
    class="inline-block size-2 shrink-0 rounded-full"
    :class="{ 'ring-1 ring-current bg-transparent': props.guessed || !props.level, 'rounded-[2px] rotate-45': props.level === 'error' || props.level === 'fatal' }"
    :style="{ backgroundColor: props.level ? `var(--level-${props.level})` : undefined, color: `var(--level-${props.level ?? 'info'})` }"
    :aria-label="props.level ?? 'unknown level'"
  />
</template>
