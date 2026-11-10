// @vitest-environment jsdom
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h, nextTick } from 'vue'
import { TooltipProvider } from '@/components/ui/tooltip'
import { useHostsStore } from '@/stores/hosts'
import HostContainerPicker from './HostContainerPicker.vue'

// jsdom lacks these; Reka's popper and listbox use them.
globalThis.ResizeObserver ??= class { observe() {} unobserve() {} disconnect() {} } as any
Element.prototype.scrollIntoView ??= () => {}

const containers = [
  { id: 'a1', name: 'api', image: 'img', state: 'running', status: 'Up', created: '2026-11-10T00:00:00Z', composeProject: 'shop', composeService: 'api' },
  { id: 'b2', name: 'old-job', image: 'img', state: 'exited', status: 'Exited (0)', created: '2026-11-09T00:00:00Z' },
]

describe('HostContainerPicker', () => {
  afterEach(() => {
    vi.restoreAllMocks()
    document.body.innerHTML = ''
  })

  it('lists the containers of the selected host when opened', async () => {
    setActivePinia(createPinia())
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ containers, fetchedAt: '', cached: false }))))
    const hs = useHostsStore()
    hs.hosts = [{ id: 'fai', label: 'fai', source: 'ssh_config' }]
    const errors: unknown[] = []
    // The app wraps everything in a TooltipProvider.
    const Harness = defineComponent(() => () => h(TooltipProvider, () => h(HostContainerPicker, {
      'host': 'fai', 'container': null, 'onUpdate:container': () => {}, 'onUpdate:host': () => {},
    })))
    const w = mount(Harness, {
      attachTo: document.body,
      global: { config: { errorHandler: e => errors.push(e) } },
    })
    await flushPromises()
    await w.get('button[aria-label="Container"]').trigger('click')
    await flushPromises()
    await nextTick()
    const text = document.body.textContent ?? ''
    expect(errors).toEqual([])
    expect(text).toContain('api')
    expect(text).toContain('shop/api')
    expect(text).toContain('old-job')
    w.unmount()
  })
})
