import { createHash } from 'node:crypto'
import { readdirSync, readFileSync } from 'node:fs'
import { join, relative } from 'node:path'
import react from '@vitejs/plugin-react'
import { defineConfig, type Plugin } from 'vite'

// `scripts/dev.sh` starts the server. In `npm run dev`, Vite serves the app and forwards
// the API there.
const backend = process.env['SHOPCOM_DEV_API'] ?? 'http://localhost:8098'

const publicFiles = (dir: string): string[] =>
  readdirSync(dir, { withFileTypes: true }).flatMap((entry) =>
    entry.isDirectory() ? publicFiles(join(dir, entry.name)) : [join(dir, entry.name)],
  )

/** Tells the service worker which files make up this version of the app. */
function serviceWorkerFiles(): Plugin {
  return {
    name: 'shopcom:service-worker-files',
    apply: 'build',
    enforce: 'post',
    generateBundle(_, bundle) {
      const worker = bundle['sw.js']
      if (worker?.type !== 'chunk') throw new Error('sw.js was not built')
      const root = join(import.meta.dirname, 'public')
      const files = [
        '/',
        ...Object.keys(bundle)
          // Other alphabets than the Latin one are fetched when a product name needs them.
          .filter((name) => name !== 'sw.js' && name !== 'index.html' && !/-(cyrillic|vietnamese)/.test(name))
          .map((name) => `/${name}`),
        ...publicFiles(root).map((file) => `/${relative(root, file)}`),
      ].toSorted()
      const hash = createHash('sha256').update(worker.code)
      for (const [name, output] of Object.entries(bundle)) {
        hash.update(name).update(output.type === 'chunk' ? output.code : output.source)
      }
      for (const file of publicFiles(root)) hash.update(readFileSync(file))
      worker.code = worker.code
        .replaceAll('__APP_FILES__', JSON.stringify(files))
        .replaceAll('__APP_VERSION__', JSON.stringify(hash.digest('hex').slice(0, 12)))
    },
  }
}

// https://vite.dev/config/
export default defineConfig({
  plugins: [react(), serviceWorkerFiles()],
  build: {
    outDir: 'dist',
    // The server's content policy allows no fonts or pictures inside the CSS.
    assetsInlineLimit: 0,
    rolldownOptions: {
      input: { index: join(import.meta.dirname, 'index.html'), sw: join(import.meta.dirname, 'src/sw.ts') },
      output: {
        entryFileNames: (chunk: { name: string }) => (chunk.name === 'sw' ? 'sw.js' : 'assets/[name]-[hash].js'),
      },
    },
  },
  server: { proxy: { '/api': backend } },
})
