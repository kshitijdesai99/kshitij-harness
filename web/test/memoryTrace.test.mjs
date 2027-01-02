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

const { tokenizeMemoryTrace } = await server.ssrLoadModule('/src/memoryTrace.ts')

test('tokenizeMemoryTrace extracts note IDs from real trace without matching floats or durations', () => {
  const trace =
    'Memory search: ok; keyword: ok [33 37 35 39 41]; semantic: ok [32 33 35]; rerank: ok; scores: [#33=0.5262 #35=0.41]; rejected (<0.35): []; loaded: #42, #35; critical: considered=[], selected=[], present=[], overflow=[]; procedure: selected=[], loaded=[], overflow=[] (4.184s)'

  const tokens = tokenizeMemoryTrace(trace)
  const reconstructed = tokens.map((t) => t.text).join('')
  assert.equal(reconstructed, trace)

  const noteTokens = tokens.filter((t) => t.type === 'note')
  assert.deepEqual(noteTokens, [
    { type: 'note', id: 33, text: '33' },
    { type: 'note', id: 37, text: '37' },
    { type: 'note', id: 35, text: '35' },
    { type: 'note', id: 39, text: '39' },
    { type: 'note', id: 41, text: '41' },
    { type: 'note', id: 32, text: '32' },
    { type: 'note', id: 33, text: '33' },
    { type: 'note', id: 35, text: '35' },
    { type: 'note', id: 33, text: '#33' },
    { type: 'note', id: 35, text: '#35' },
    { type: 'note', id: 42, text: '#42' },
    { type: 'note', id: 35, text: '#35' },
  ])
})

test('tokenizeMemoryTrace handles rejected IDs, procedure IDs, and skipped messages', () => {
  const trace =
    'Memory search: ok; keyword: ok [7]; semantic: off; rerank: ok; scores: [#7=0.91 #12=0.12]; rejected (<0.35): [12]; loaded: #7; procedure: selected=[7], loaded=[7], overflow=[] (12ms)'

  const tokens = tokenizeMemoryTrace(trace)
  assert.equal(tokens.map((t) => t.text).join(''), trace)
  assert.deepEqual(
    tokens.filter((t) => t.type === 'note').map((t) => t.id),
    [7, 7, 12, 12, 7, 7, 7],
  )

  const skipped =
    'Memory search: skipped (standalone greeting or acknowledgment); keyword: skipped (standalone greeting or acknowledgment); semantic: not run; rerank: not run; loaded: none (no new relevant memories or budget) (+5 more; /memory explain) (1ms)'
  const skippedTokens = tokenizeMemoryTrace(skipped)
  assert.equal(skippedTokens.filter((t) => t.type === 'note').length, 0)
  assert.equal(skippedTokens.map((t) => t.text).join(''), skipped)
})
