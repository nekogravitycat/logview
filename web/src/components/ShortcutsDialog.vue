<script setup lang="ts">
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useUiStore } from '@/stores/ui'

const ui = useUiStore()

interface Shortcut { keys: string[], what: string }
const shortcuts: Shortcut[] = [
  { keys: ['/'], what: 'Focus the highlight search' },
  { keys: ['n', 'F3'], what: 'Next highlighted line' },
  { keys: ['Shift+N', 'Shift+F3'], what: 'Previous highlighted line' },
  { keys: ['j', '↓'], what: 'Select next line' },
  { keys: ['double-click'], what: 'Expand or collapse a line (stack traces)' },
  { keys: ['k', '↑'], what: 'Select previous line' },
  { keys: ['['], what: 'Focus previous view' },
  { keys: [']'], what: 'Focus next view' },
  { keys: ['l'], what: 'Toggle Live for all views' },
  { keys: ['a'], what: 'Add a view' },
  { keys: ['r'], what: 'Reload all views' },
  { keys: ['e'], what: 'Export the timeline' },
  { keys: ['Ctrl+S'], what: 'Save the workspace' },
  { keys: ['Ctrl+C'], what: 'Copy selected rows (when no text is selected)' },
  { keys: ['Esc'], what: 'Close details, then clear highlight' },
  { keys: ['?'], what: 'Show this help' },
]
</script>

<template>
  <Dialog v-model:open="ui.showShortcuts">
    <DialogContent class="max-w-md">
      <DialogHeader>
        <DialogTitle>Keyboard shortcuts</DialogTitle>
        <DialogDescription>Shortcuts are ignored while typing in a text field.</DialogDescription>
      </DialogHeader>
      <table class="w-full text-sm">
        <tbody>
          <tr v-for="s in shortcuts" :key="s.what" class="border-t">
            <td class="py-1.5 pr-4 whitespace-nowrap">
              <kbd v-for="k in s.keys" :key="k" class="mr-1 rounded border bg-muted px-1.5 py-0.5 font-log text-xs">{{ k }}</kbd>
            </td>
            <td class="py-1.5 text-muted-foreground">{{ s.what }}</td>
          </tr>
        </tbody>
      </table>
    </DialogContent>
  </Dialog>
</template>
