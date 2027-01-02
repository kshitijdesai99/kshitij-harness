import { createServer as createHTTPServer } from 'node:http'
import assert from 'node:assert/strict'
import { test, after } from 'node:test'
import { createServer } from 'vite'

const server = await createServer({
  configFile: false,
  server: { middlewareMode: true, hmr: { server: createHTTPServer() }, watch: null },
  optimizeDeps: { noDiscovery: true },
})
after(() => server.close())

const { canToggleImportance } = await server.ssrLoadModule('/src/components/MemoryPage.tsx')

test('canToggleImportance hides toggle for summary and reference notes', () => {
  assert.equal(canToggleImportance('summary'), false)
  assert.equal(canToggleImportance('reference'), false)
})

test('canToggleImportance allows toggle for regular memory note kinds', () => {
  for (const kind of ['instruction', 'gotcha', 'fact', 'decision']) {
    assert.equal(canToggleImportance(kind), true, `expected ${kind} to allow importance toggle`)
  }
})
