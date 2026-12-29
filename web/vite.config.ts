import { writeFileSync } from 'node:fs'
import { fileURLToPath, URL } from 'node:url'
import vue from '@vitejs/plugin-vue'
import { marked } from 'marked'
import vuetify from 'vite-plugin-vuetify'
import { defineConfig, type Plugin } from 'vitest/config'

const outDir = fileURLToPath(new URL('../internal/webui/dist', import.meta.url))
const goServer = 'http://127.0.0.1:8080'

// emptyOutDir wipes dist/, but go:embed needs dist/.gitkeep to compile a
// fresh clone without a web build, so it is recreated after every build.
const keepGitkeep: Plugin = {
  name: 'gorage-keep-gitkeep',
  apply: 'build',
  closeBundle() {
    writeFileSync(`${outDir}/.gitkeep`, '')
  },
}

// Markdown is rendered while building: the browser gets ready HTML and no
// parser. Only for files of this repository: their HTML is not sanitized.
const markdown: Plugin = {
  name: 'gorage-markdown',
  transform(code, id) {
    if (!id.endsWith('.md')) return
    return { code: `export default ${JSON.stringify(marked.parse(code, { async: false }))}`, map: null }
  },
}

export default defineConfig({
  plugins: [vue(), vuetify({ autoImport: true }), markdown, keepGitkeep],
  build: {
    outDir,
    emptyOutDir: true,
    rolldownOptions: {
      output: {
        // Libraries change far less often than the app: separate chunks stay
        // cached across releases (routes are already lazy-loaded).
        codeSplitting: {
          groups: [
            { name: 'vue', test: /node_modules[\\/](@vue|vue|vue-router|vue-i18n|@intlify|pinia)[\\/]/ },
          ],
        },
      },
    },
  },
  server: {
    // currencies.json and catalog.json are shared with the Go backend; the policy is a document.
    fs: { allow: ['.', '../internal/money', '../internal/catalog', '../docs/privacy'] },
    proxy: {
      '/api': goServer,
      '/telegram': goServer,
    },
  },
  test: {
    environment: 'jsdom',
    setupFiles: ['src/test/setup.ts'],
    // Vuetify ships ESM that imports CSS; let Vite transform it.
    server: { deps: { inline: ['vuetify'] } },
  },
})
