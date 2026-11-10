<script setup lang="ts">
import {
  CheckIcon, ChevronDownIcon, DownloadIcon, FilePlusIcon, FolderOpenIcon, PencilIcon, SaveIcon, TrashIcon, UploadIcon,
} from '@lucide/vue'
import { computed, ref } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuShortcut, DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { api, errorOf } from '@/lib/api'
import { nameFromFile, useWorkspacesStore, validWorkspaceName } from '@/stores/workspaces'

const ws = useWorkspacesStore()
const fileInput = ref<HTMLInputElement | null>(null)

// One dialog serves every action that needs a name or a confirmation.
type Action =
  | { kind: 'saveAs' }
  | { kind: 'rename', from: string }
  | { kind: 'import', file: File }
  | { kind: 'delete', name: string }
  | { kind: 'discard', then: string }
const action = ref<Action | null>(null)
const name = ref('')
const busy = ref(false)

const nameError = computed(() => (action.value && ['saveAs', 'rename', 'import'].includes(action.value.kind) ? validWorkspaceName(name.value) : null))
const exists = computed(() => ws.list.some(w => w.name.toLowerCase() === name.value.toLowerCase()))

const title = computed(() => {
  switch (action.value?.kind) {
    case 'saveAs': return 'Save workspace as'
    case 'rename': return `Rename "${action.value.from}"`
    case 'import': return 'Import workspace'
    case 'delete': return `Delete "${action.value.name}"?`
    case 'discard': return 'Discard unsaved changes?'
    default: return ''
  }
})

function open(a: Action, initial = '') {
  action.value = a
  name.value = initial
}

async function run(f: () => Promise<unknown>, ok?: string) {
  busy.value = true
  try {
    await f()
    if (ok)
      toast.success(ok)
    action.value = null
  }
  catch (e) {
    toast.error(errorOf(e).message)
  }
  finally {
    busy.value = false
  }
}

function load(n: string) {
  // Reloading the current workspace also throws away unsaved changes.
  if (ws.dirty) {
    open({ kind: 'discard', then: n })
    return
  }
  run(() => ws.load(n), `Loaded "${n}"`)
}

function save() {
  if (ws.current)
    run(() => ws.save(), `Saved "${ws.current}"`)
  else
    open({ kind: 'saveAs' })
}

function confirm() {
  const a = action.value
  if (!a || nameError.value)
    return
  switch (a.kind) {
    case 'saveAs': return run(() => ws.save(name.value), `Saved "${name.value}"`)
    case 'rename': return run(() => ws.rename(a.from, name.value), `Renamed to "${name.value}"`)
    case 'import': return run(() => ws.importFile(a.file, name.value), `Imported "${name.value}"`)
    case 'delete': return run(() => ws.remove(a.name), `Deleted "${a.name}"`)
    case 'discard': return run(() => ws.load(a.then), `Loaded "${a.then}"`)
  }
}

function onFile(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (file)
    open({ kind: 'import', file }, nameFromFile(file.name))
}

defineExpose({ save })
</script>

<template>
  <DropdownMenu @update:open="(o: boolean) => o && ws.refresh()">
    <DropdownMenuTrigger as-child>
      <Button variant="ghost" size="sm" class="max-w-56 gap-1">
        <FolderOpenIcon />
        <span class="truncate">{{ ws.current ?? 'Workspace' }}</span>
        <span v-if="ws.dirty" class="size-1.5 shrink-0 rounded-full bg-amber-500" title="Unsaved changes" />
        <ChevronDownIcon class="opacity-50" />
      </Button>
    </DropdownMenuTrigger>
    <DropdownMenuContent align="start" class="w-64">
      <DropdownMenuItem @select="save">
        <SaveIcon /> Save<template v-if="ws.current"> "{{ ws.current }}"</template><DropdownMenuShortcut>Ctrl+S</DropdownMenuShortcut>
      </DropdownMenuItem>
      <DropdownMenuItem @select="open({ kind: 'saveAs' }, ws.current ?? '')"><FilePlusIcon /> Save as…</DropdownMenuItem>
      <DropdownMenuItem v-if="ws.current" @select="open({ kind: 'rename', from: ws.current }, ws.current)"><PencilIcon /> Rename…</DropdownMenuItem>
      <DropdownMenuItem v-if="ws.current" as-child>
        <a :href="api.workspaceFileUrl(ws.current)" :download="`${ws.current}.toml`"><DownloadIcon /> Export file</a>
      </DropdownMenuItem>
      <DropdownMenuItem @select="fileInput?.click()"><UploadIcon /> Import file…</DropdownMenuItem>
      <DropdownMenuItem v-if="ws.current" variant="destructive" @select="open({ kind: 'delete', name: ws.current })"><TrashIcon /> Delete…</DropdownMenuItem>
      <DropdownMenuSeparator />
      <DropdownMenuLabel class="text-xs text-muted-foreground">Saved workspaces</DropdownMenuLabel>
      <div v-if="ws.error" class="px-2 py-1 text-xs text-destructive">{{ ws.error.message }}</div>
      <div v-else-if="!ws.list.length" class="px-2 py-1 text-xs text-muted-foreground">None yet.</div>
      <DropdownMenuItem v-for="w in ws.list" :key="w.name" @select="load(w.name)">
        <span class="truncate">{{ w.name }}</span>
        <CheckIcon v-if="w.name === ws.current" class="ml-auto" />
      </DropdownMenuItem>
    </DropdownMenuContent>
  </DropdownMenu>
  <input ref="fileInput" type="file" accept=".toml,application/toml,text/plain" class="hidden" @change="onFile">

  <Dialog :open="!!action" @update:open="(o: boolean) => !o && (action = null)">
    <DialogContent class="max-w-sm">
      <DialogHeader>
        <DialogTitle>{{ title }}</DialogTitle>
        <DialogDescription v-if="action?.kind === 'delete'">The workspace file is removed. This cannot be undone.</DialogDescription>
        <DialogDescription v-else-if="action?.kind === 'discard'">The current screen has changes that are not saved to "{{ ws.current }}".</DialogDescription>
        <DialogDescription v-else>Workspaces store hosts, containers and filters, never log content.</DialogDescription>
      </DialogHeader>
      <form v-if="action && ['saveAs', 'rename', 'import'].includes(action.kind)" class="flex flex-col gap-1.5" @submit.prevent="confirm">
        <Input v-model="name" autofocus placeholder="Workspace name" :aria-invalid="!!nameError && !!name" />
        <p v-if="name && nameError" class="text-xs text-destructive">{{ nameError }}</p>
        <p v-else-if="exists && action.kind !== 'rename'" class="text-xs text-amber-600">A workspace with this name exists and will be overwritten.</p>
        <p v-else-if="exists" class="text-xs text-destructive">A workspace with this name already exists.</p>
      </form>
      <DialogFooter>
        <Button variant="ghost" @click="action = null">Cancel</Button>
        <Button
          :variant="action?.kind === 'delete' || action?.kind === 'discard' ? 'destructive' : 'default'"
          :disabled="busy || !!nameError || (action?.kind === 'rename' && exists && name !== action.from)"
          @click="confirm"
        >
          {{ action?.kind === 'delete' ? 'Delete' : action?.kind === 'discard' ? 'Discard and load' : action?.kind === 'import' ? 'Import' : action?.kind === 'rename' ? 'Rename' : 'Save' }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
