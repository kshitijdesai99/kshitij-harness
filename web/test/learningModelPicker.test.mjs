import { createServer as createHTTPServer } from 'node:http'
import assert from 'node:assert/strict'
import { test, after } from 'node:test'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer } from 'vite'

const server = await createServer({
  configFile: false,
  server: { middlewareMode: true, hmr: { server: createHTTPServer() }, watch: null },
  optimizeDeps: { noDiscovery: true },
})
after(() => server.close())

const {
  resolveLearningProvider,
  applyLearningModelSelection,
} = await server.ssrLoadModule('/src/components/SettingsPage.tsx')
const { ModelPicker } = await server.ssrLoadModule('/src/components/ModelPicker.tsx')

test('resolveLearningProvider uses memory_provider override or falls back to active provider', () => {
  assert.equal(
    resolveLearningProvider({ provider: 'openai', memory_provider: '' }),
    'openai',
  )
  assert.equal(
    resolveLearningProvider({ provider: 'openai', memory_provider: undefined }),
    'openai',
  )
  assert.equal(
    resolveLearningProvider({ provider: 'openai', memory_provider: 'agy' }),
    'agy',
  )
})

test('applyLearningModelSelection updates both memory_provider and memory_model immutably', () => {
  const initial = {
    provider: 'openai',
    model: 'gpt-6.2',
    memory_provider: '',
    memory_model: 'gpt-6.2-sol',
  }

  const next = applyLearningModelSelection(initial, 'agy', 'gemini-helium-low')
  assert.equal(next.memory_provider, 'agy')
  assert.equal(next.memory_model, 'gemini-helium-low')
  assert.equal(next.provider, 'openai')
  assert.equal(next.model, 'gpt-6.2')
  // Original object must remain untouched
  assert.equal(initial.memory_provider, '')
  assert.equal(initial.memory_model, 'gpt-6.2-sol')
})

test('ModelPicker renders selected learning provider and model display name', () => {
  const catalogs = [
    {
      id: 'agy',
      display_name: 'Antigravity',
      available: true,
      models: [
        {
          id: 'gemini-helium-low',
          display_name: 'Gemini Helium Low',
          provider: 'agy',
          context_window: 1000000,
        },
      ],
    },
  ]

  const html = renderToStaticMarkup(
    createElement(ModelPicker, {
      provider: 'agy',
      model: 'gemini-helium-low',
      running: false,
      catalogs,
      providers: [],
      loading: false,
      onRefresh: async () => {},
      onSelect: async () => {},
    }),
  )

  assert.match(html, /Antigravity/)
  assert.match(html, /Gemini Helium Low/)
})
