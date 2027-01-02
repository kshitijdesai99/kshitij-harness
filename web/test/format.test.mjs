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
  fmtTokens,
  fmtSecs,
  fmtMs,
  fmtTime,
  formatDuration,
  fmtDate,
  formatRelativeTime,
} = await server.ssrLoadModule('/src/format.ts')

test('fmtTokens formats zero, small, thousands, millions, and non-finite inputs', () => {
  assert.equal(fmtTokens(0), '0')
  assert.equal(fmtTokens(-5), '0')
  assert.equal(fmtTokens(Number.NaN), '0')
  assert.equal(fmtTokens(Number.POSITIVE_INFINITY), '0')
  assert.equal(fmtTokens(42), '42')
  assert.equal(fmtTokens(999.4), '999')
  assert.equal(fmtTokens(1000), '1.0k')
  assert.equal(fmtTokens(12500), '12.5k')
  assert.equal(fmtTokens(1_000_000), '1.00M')
  assert.equal(fmtTokens(2_345_678), '2.35M')
})

test('fmtSecs formats milliseconds to seconds and em-dash on falsy input', () => {
  assert.equal(fmtSecs(0), '—')
  assert.equal(fmtSecs(Number.NaN), '—')
  assert.equal(fmtSecs(450), '0.5s')
  assert.equal(fmtSecs(1234), '1.2s')
})

test('fmtMs formats milliseconds, seconds, and dash on invalid/non-positive values', () => {
  assert.equal(fmtMs(0), '-')
  assert.equal(fmtMs(-10), '-')
  assert.equal(fmtMs(Number.NaN), '-')
  assert.equal(fmtMs(250.6), '251ms')
  assert.equal(fmtMs(999), '999ms')
  assert.equal(fmtMs(1000), '1.0s')
  assert.equal(fmtMs(2550), '2.5s')
})

test('fmtTime handles empty, invalid, and valid ISO timestamps', () => {
  assert.equal(fmtTime(''), '-')
  assert.equal(fmtTime('not-a-date'), '-')
  const iso = '2026-01-02T03:04:05Z'
  const expected = new Date(iso).toLocaleTimeString([], {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })
  assert.equal(fmtTime(iso), expected)
})

test('formatDuration handles undefined, invalid, ms, seconds, and minutes', () => {
  assert.equal(formatDuration(undefined), '')
  assert.equal(formatDuration(0), '')
  assert.equal(formatDuration(-1), '')
  assert.equal(formatDuration(Number.NaN), '')
  assert.equal(formatDuration(500), '500ms')
  assert.equal(formatDuration(1500), '1.5s')
  assert.equal(formatDuration(59_999), '60.0s')
  assert.equal(formatDuration(60_000), '1m 0s')
  assert.equal(formatDuration(125_400), '2m 5s')
})

test('fmtDate formats valid ISO strings with locale formatting', () => {
  const iso = '2026-06-15T14:30:00Z'
  const expected = new Date(iso).toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  })
  assert.equal(fmtDate(iso), expected)
})

test('formatRelativeTime formats just now, minutes, hours, and older dates', () => {
  const now = Date.parse('2026-06-15T12:00:00Z')
  assert.equal(formatRelativeTime('2026-06-15T11:59:30Z', now), 'Just now')
  assert.equal(formatRelativeTime('2026-06-15T11:45:00Z', now), '15m ago')
  assert.equal(formatRelativeTime('2026-06-15T09:00:00Z', now), '3h ago')
  const older = '2026-06-10T12:00:00Z'
  const expected = new Date(older).toLocaleDateString(undefined, {
    month: 'short',
    day: 'numeric',
  })
  assert.equal(formatRelativeTime(older, now), expected)
})
