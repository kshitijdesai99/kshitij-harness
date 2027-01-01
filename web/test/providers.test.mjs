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

const {
  isImportChecked,
  toggleProviderImport,
  selectAllProviderImports,
  clearProviderImports,
  isProviderEnabled,
  setProviderEnabled,
} = await server.ssrLoadModule('/src/providerImports.ts')

test('default empty providers map returns false for every import item', () => {
  assert.equal(isImportChecked(undefined, 'openai', 'skills', 'skill-a'), false)
  assert.equal(isImportChecked({}, 'openai', 'skills', 'skill-a'), false)
  assert.equal(isImportChecked({ openai: {} }, 'openai', 'hooks', 'hook-1'), false)
  assert.equal(isImportChecked({ agy: { imports: {} } }, 'agy', 'plugins', 'plug-1'), false)
})

test('toggleProviderImport adds and removes a single item without mutating unrelated state', () => {
  const initial = {
    openai: {
      enabled: true,
      imports: {
        rules: ['rule-1'],
      },
    },
    agy: {
      enabled: false,
      imports: {
        skills: ['agy-skill'],
      },
    },
  }

  const added = toggleProviderImport(initial, 'openai', 'skills', 'skill-a')
  assert.equal(isImportChecked(added, 'openai', 'skills', 'skill-a'), true)
  assert.deepEqual(added.openai.imports.rules, ['rule-1'])
  assert.equal(added.openai.enabled, true)
  assert.deepEqual(added.agy, initial.agy)
  // Original object must not be mutated
  assert.equal(isImportChecked(initial, 'openai', 'skills', 'skill-a'), false)

  const addedSecond = toggleProviderImport(added, 'openai', 'skills', 'skill-b')
  assert.deepEqual(addedSecond.openai.imports.skills, ['skill-a', 'skill-b'])

  const removed = toggleProviderImport(addedSecond, 'openai', 'skills', 'skill-a')
  assert.equal(isImportChecked(removed, 'openai', 'skills', 'skill-a'), false)
  assert.deepEqual(removed.openai.imports.skills, ['skill-b'])
  assert.deepEqual(removed.openai.imports.rules, ['rule-1'])
})

test('selectAllProviderImports populates explicit item IDs and clearProviderImports empties them', () => {
  const inventoryItems = [
    { id: 'mcp-github', name: 'GitHub', facet: 'mcp' },
    { id: 'mcp-linear', name: 'Linear', facet: 'mcp' },
    { id: 'mcp-github', name: 'GitHub duplicate', facet: 'mcp' },
  ]

  const initial = {
    agy: {
      default_model: 'gemini-4-neon-high',
      imports: {
        hooks: ['hook-a'],
      },
    },
  }

  const selected = selectAllProviderImports(initial, 'agy', 'mcp', inventoryItems)
  assert.deepEqual(selected.agy.imports.mcp, ['mcp-github', 'mcp-linear'])
  assert.deepEqual(selected.agy.imports.hooks, ['hook-a'])
  assert.equal(selected.agy.default_model, 'gemini-4-neon-high')
  assert.equal(isImportChecked(selected, 'agy', 'mcp', 'mcp-github'), true)
  assert.equal(isImportChecked(selected, 'agy', 'mcp', 'mcp-linear'), true)

  const cleared = clearProviderImports(selected, 'agy', 'mcp')
  assert.deepEqual(cleared.agy.imports.mcp, [])
  assert.deepEqual(cleared.agy.imports.hooks, ['hook-a'])
  assert.equal(isImportChecked(cleared, 'agy', 'mcp', 'mcp-github'), false)
})

test('isProviderEnabled defaults to true and setProviderEnabled toggles immutably', () => {
  assert.equal(isProviderEnabled(undefined, 'openai'), true)
  assert.equal(isProviderEnabled({}, 'openai'), true)
  assert.equal(isProviderEnabled({ openai: {} }, 'openai'), true)
  assert.equal(isProviderEnabled({ openai: { enabled: false } }, 'openai'), false)

  const disabled = setProviderEnabled({ openai: { imports: { skills: ['s1'] } } }, 'openai', false)
  assert.equal(isProviderEnabled(disabled, 'openai'), false)
  assert.deepEqual(disabled.openai.imports.skills, ['s1'])
})
