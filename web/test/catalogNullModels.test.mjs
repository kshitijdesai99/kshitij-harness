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

const { ModelPicker } = await server.ssrLoadModule('/src/components/ModelPicker.tsx')
const { SettingsPage } = await server.ssrLoadModule('/src/components/SettingsPage.tsx')

function render(Component, props) {
  return renderToStaticMarkup(createElement(Component, props))
}

test('ModelPicker renders without throwing when catalog models is null', () => {
  const html = render(ModelPicker, {
    provider: 'agy',
    model: 'gemini-3-flash',
    running: false,
    catalogs: [
      {
        id: 'agy',
        display_name: 'Antigravity',
        available: false,
        error: 'login required',
        models: null,
      },
    ],
    providers: [],
    loading: false,
    onRefresh: async () => {},
    onSelect: async () => {},
  })
  assert.match(html, /Antigravity/)
})

test('SettingsPage handles null catalog models without throwing', () => {
  const html = render(SettingsPage, {
    catalogs: [
      {
        id: 'agy',
        display_name: 'Antigravity',
        available: false,
        error: 'login required',
        models: null,
      },
    ],
    onClose: () => {},
    onError: () => {},
  })
  assert.match(html, /Loading harness configuration/)
})
