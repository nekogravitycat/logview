import type { ApiError } from '@/lib/types'
import { useSessionStorage } from '@vueuse/core'
import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { api, errorOf } from '@/lib/api'
import { clean, fromWorkspace, toWorkspace } from '@/lib/workspace'
import { useViewsStore } from './views'

export interface WorkspaceMeta { name: string, updated: string }

const NAME_RE = /^[A-Z0-9][\w .-]{0,63}$/i

export function validWorkspaceName(name: string): string | null {
  if (!NAME_RE.test(name) || /[. ]$/.test(name))
    return 'Use letters, digits, space, ".", "_" or "-" (max 64), starting with a letter or digit.'
  return null
}

/**
 * Named workspaces (F-7.2) with explicit save: loading replaces the screen,
 * and `dirty` compares the screen with what was last loaded or saved.
 */
export const useWorkspacesStore = defineStore('workspaces', () => {
  const vs = useViewsStore()
  const list = ref<WorkspaceMeta[]>([])
  const error = ref<ApiError | null>(null)
  /** Workspace the screen came from; per tab, so a shared link opens detached. */
  const current = useSessionStorage<string | null>('logview.workspace', null)
  const savedSig = useSessionStorage<string>('logview.workspaceSig', '')

  const signature = () => JSON.stringify(clean(toWorkspace(vs.snapshot())))
  const dirty = computed(() => !!current.value && signature() !== savedSig.value)

  async function refresh() {
    try {
      list.value = await api.workspaces()
      error.value = null
    }
    catch (e) {
      error.value = errorOf(e)
    }
  }

  async function load(name: string) {
    const doc = await api.workspace(name)
    vs.restore(fromWorkspace(doc))
    current.value = name
    savedSig.value = signature()
  }

  async function save(name = current.value) {
    if (!name)
      throw new Error('No workspace name')
    await api.saveWorkspace(name, clean(toWorkspace(vs.snapshot())))
    current.value = name
    savedSig.value = signature()
    await refresh()
  }

  async function rename(from: string, to: string) {
    await api.renameWorkspace(from, to)
    if (current.value === from)
      current.value = to
    await refresh()
  }

  async function remove(name: string) {
    await api.deleteWorkspace(name)
    if (current.value === name) {
      current.value = null
      savedSig.value = ''
    }
    await refresh()
  }

  /** Imports a TOML file under a name derived from the file name, then loads it. */
  async function importFile(file: File, name: string) {
    await api.importWorkspace(name, await file.text())
    await refresh()
    await load(name)
  }

  function detach() {
    current.value = null
    savedSig.value = ''
  }

  return { list, error, current, dirty, refresh, load, save, rename, remove, importFile, detach }
})

/** Suggests a workspace name from an imported file name. */
export function nameFromFile(file: string): string {
  const base = file.replace(/\.toml$/i, '').replace(/[^\w .-]/g, '_').replace(/^[^A-Z0-9]+/i, '').slice(0, 64).replace(/[. ]+$/, '')
  return base || 'imported'
}
