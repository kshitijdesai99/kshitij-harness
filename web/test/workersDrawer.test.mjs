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

const { WorkersDrawer } = await server.ssrLoadModule('/src/components/WorkersDrawer.tsx')

function renderDrawer(workers) {
  return renderToStaticMarkup(
    createElement(WorkersDrawer, {
      open: true,
      workers,
      onClose: () => {},
      onError: () => {},
    }),
  )
}

const baseWorker = {
  id: 'w-1',
  name: 'worker-1',
  address: 'kh:main/worker-1',
  role: 'worker',
  parent_id: 'root-1',
  headless: true,
  has_log: true,
  created_at: '2027-01-01T00:00:00Z',
  heartbeat: '2027-01-01T00:00:05Z',
}

test('completed warm idle worker shows completed · warm badge and muted Retire button instead of red Stop', () => {
  const html = renderDrawer([
    {
      ...baseWorker,
      state: 'idle',
      conclusion: 'Implemented fix and verified tests pass.',
    },
  ])
  assert.match(html, /completed · warm/)
  assert.match(html, /dot-completed/)
  assert.match(html, /is-completed-warm/)
  assert.match(html, /mini-secondary-btn/)
  assert.match(html, />Retire</)
  assert.doesNotMatch(html, /mini-danger-btn/)
  assert.doesNotMatch(html, />Stop</)
  assert.doesNotMatch(html, />idle</)
})

test('idle warm worker with blank conclusion stays idle without red Stop button', () => {
  const html = renderDrawer([
    {
      ...baseWorker,
      state: 'idle',
      conclusion: '   ',
    },
  ])
  assert.doesNotMatch(html, /completed · warm/)
  assert.match(html, />idle</)
  assert.match(html, /mini-secondary-btn/)
  assert.doesNotMatch(html, /mini-danger-btn/)
})

test('active workers keep red Stop button while stopping does not', () => {
  for (const state of ['reserved', 'starting', 'running']) {
    const html = renderDrawer([
      {
        ...baseWorker,
        id: `w-${state}`,
        name: `worker-${state}`,
        state,
      },
    ])
    assert.match(html, new RegExp(`>${state}<`))
    assert.match(html, /mini-danger-btn/)
    assert.match(html, />Stop</)
    assert.doesNotMatch(html, /mini-secondary-btn/)
  }

  const stoppingHtml = renderDrawer([
    {
      ...baseWorker,
      state: 'stopping',
    },
  ])
  assert.match(stoppingHtml, />stopping</)
  assert.doesNotMatch(stoppingHtml, /mini-danger-btn/)
  assert.doesNotMatch(stoppingHtml, /mini-secondary-btn/)
})
