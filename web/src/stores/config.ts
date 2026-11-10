import type { AppConfig } from '@/lib/types'
import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { api, errorOf } from '@/lib/api'
import { parseGoDuration } from '@/lib/time'

const fallback: AppConfig = {
  limits: { maxLinesPerView: 20000, maxLineBytes: 65536, queryTimeout: '1m0s', liveBufferLines: 50000 },
  timeline: { gapThreshold: '1s', timezone: 'local' },
  parse: { levelKeys: [], messageKeys: [], timeKeys: [], stripPrefixes: [], multiline: true, multilineContinuation: '', multilineWindow: '100ms' },
  correlation: { keys: [] },
  noise: [],
  alias: [],
}

export const useConfigStore = defineStore('config', () => {
  const config = ref<AppConfig>(fallback)
  const error = ref<string | null>(null)
  const loaded = ref(false)

  async function load() {
    try {
      config.value = await api.config()
    }
    catch (e) {
      error.value = errorOf(e).message
    }
    loaded.value = true
  }

  const gapUs = computed(() => parseGoDuration(config.value.timeline.gapThreshold))
  const correlation = computed(() => new Set(config.value.correlation.keys))

  return { config, error, loaded, load, gapUs, correlation }
})
