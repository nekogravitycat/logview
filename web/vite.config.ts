import path from 'node:path'
import tailwindcss from '@tailwindcss/vite'
import vue from '@vitejs/plugin-vue'
import type { Plugin } from 'vite'
import { defineConfig } from 'vite'

// logview must work offline and load nothing from third parties (spec N-2.7).
// `shadcn-vue add` re-inserts a Google Fonts @import into style.css, so fail
// the build if any external stylesheet, font or script reference slips in.
function noExternalResources(): Plugin {
  const banned = /fonts\.googleapis\.com|fonts\.gstatic\.com|cdn\.jsdelivr\.net|unpkg\.com|cdnjs\.cloudflare\.com/
  return {
    name: 'logview-no-external-resources',
    apply: 'build',
    generateBundle(_, bundle) {
      for (const [name, chunk] of Object.entries(bundle)) {
        const code = chunk.type === 'chunk' ? chunk.code : typeof chunk.source === 'string' ? chunk.source : ''
        const m = banned.exec(code)
        if (m)
          this.error(`${name} references external resource "${m[0]}"; self-host it instead.`)
      }
    },
  }
}

// https://vite.dev/config/
export default defineConfig({
  plugins: [vue(), tailwindcss(), noExternalResources()],
  server: {
    // Run the backend with: logview --no-open --dev-origin http://localhost:5173
    proxy: {
      '/api': { target: 'http://127.0.0.1:8765', changeOrigin: true },
    },
  },
  resolve: {
    alias: {
      '@': path.resolve(__dirname, './src'),
    },
  },
})
