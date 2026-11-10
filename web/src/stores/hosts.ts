import type { ApiError, ClockOffset, Container, Host } from '@/lib/types'
import { useLocalStorage } from '@vueuse/core'
import { defineStore } from 'pinia'
import { reactive, ref } from 'vue'
import { api, errorOf } from '@/lib/api'

export type HostStatus = 'unprobed' | 'connecting' | 'ok' | 'failed'

export interface ContainerState {
  list: Container[]
  loading: boolean
  error: ApiError | null
  fetchedAt: string | null
}

export interface Recent { host: string, container: string }

export const useHostsStore = defineStore('hosts', () => {
  const hosts = ref<Host[]>([])
  const loading = ref(false)
  const error = ref<ApiError | null>(null)
  const status = reactive<Record<string, HostStatus>>({})
  const statusError = reactive<Record<string, ApiError | null>>({})
  const containers = reactive<Record<string, ContainerState>>({})
  const clocks = reactive<Record<string, ClockOffset>>({})
  const clockLoading = reactive<Record<string, boolean>>({})
  /** Bumped when a host's offset changes so dependent views re-query. */
  const clockVersion = reactive<Record<string, number>>({})
  const recents = useLocalStorage<Recent[]>('logview.recent', [])

  async function loadHosts() {
    loading.value = true
    try {
      hosts.value = await api.hosts()
      error.value = null
    }
    catch (e) {
      error.value = errorOf(e)
    }
    finally {
      loading.value = false
    }
  }

  function host(id: string | null | undefined) {
    return hosts.value.find(h => h.id === id)
  }

  const inflight = new Map<string, Promise<void>>()

  /** Loads a host's containers; this is also what connects to the host. */
  function loadContainers(id: string, refresh = false): Promise<void> {
    const existing = inflight.get(id)
    if (existing && !refresh)
      return existing
    const st = (containers[id] ??= { list: [], loading: false, error: null, fetchedAt: null })
    st.loading = true
    if (status[id] !== 'ok')
      status[id] = 'connecting'
    const p = api.containers(id, refresh).then((r) => {
      st.list = r.containers
      st.fetchedAt = r.fetchedAt
      st.error = null
      status[id] = 'ok'
      statusError[id] = null
    }).catch((e) => {
      st.error = errorOf(e)
      status[id] = 'failed'
      statusError[id] = st.error
    }).finally(() => {
      st.loading = false
      inflight.delete(id)
    })
    inflight.set(id, p)
    return p
  }

  function setClock(id: string, c: ClockOffset) {
    const prev = clocks[id]
    clocks[id] = c
    if (!prev || prev.offsetUs !== c.offsetUs || prev.source !== c.source)
      clockVersion[id] = (clockVersion[id] ?? 0) + 1
  }

  /** Records an offset reported with query results without forcing a re-query. */
  function noteClock(id: string, c: ClockOffset) {
    clocks[id] = c
  }

  async function withClock(id: string, f: () => Promise<ClockOffset>) {
    clockLoading[id] = true
    try {
      setClock(id, await f())
    }
    finally {
      clockLoading[id] = false
    }
  }

  const remeasure = (id: string) => withClock(id, () => api.clock(id, true))
  const setManual = (id: string, us: number) => withClock(id, () => api.setClock(id, us))
  const clearManual = (id: string) => withClock(id, () => api.clearClock(id))

  function addRecent(host: string, container: string) {
    const list = recents.value.filter(r => !(r.host === host && r.container === container))
    list.unshift({ host, container })
    recents.value = list.slice(0, 8)
  }

  return {
    hosts, loading, error, status, statusError, containers, clocks, clockLoading, clockVersion, recents,
    loadHosts, host, loadContainers, noteClock, remeasure, setManual, clearManual, addRecent,
  }
})
