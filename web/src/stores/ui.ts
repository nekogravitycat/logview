import { useLocalStorage, usePreferredDark } from '@vueuse/core'
import { defineStore } from 'pinia'
import { computed, ref, watchEffect } from 'vue'

export type ThemePref = 'system' | 'light' | 'dark'

/** Reference to one line: view id plus index into that view's lines. */
export interface LineRef { view: string, index: number }

export const useUiStore = defineStore('ui', () => {
  const theme = useLocalStorage<ThemePref>('logview.theme', 'system')
  const prefersDark = usePreferredDark()
  const dark = computed(() => theme.value === 'dark' || (theme.value === 'system' && prefersDark.value))
  watchEffect(() => document.documentElement.classList.toggle('dark', dark.value))

  /** Highlight term shared by value clicks (F-5.1) and the search box (F-5.5). */
  const highlight = ref('')
  /** Field the highlight came from, when set by clicking a field value. */
  const highlightKey = ref<string | null>(null)
  /** Index into the hit list of the current timeline. */
  const hitIndex = ref(-1)
  /** Selected line (detail pane) and the anchor of a shift-click range. */
  const selected = ref<LineRef | null>(null)
  /** Row indices [from, to] of a multi-line selection in the merged timeline. */
  const selection = ref<[number, number] | null>(null)
  const focusedView = ref<string | null>(null)
  const showAnsi = useLocalStorage('logview.ansi', true)
  const showShortcuts = ref(false)

  function setHighlight(v: string, key: string | null = null) {
    highlight.value = v
    highlightKey.value = v ? key : null
    hitIndex.value = -1
  }
  const showExport = ref(false)

  return { theme, dark, highlight, highlightKey, showExport, hitIndex, selected, selection, focusedView, showAnsi, showShortcuts, setHighlight }
})
