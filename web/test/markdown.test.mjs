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
const { MarkdownContent } = await server.ssrLoadModule('/src/components/MarkdownContent.tsx')
const render = (content, streaming = false) =>
  renderToStaticMarkup(createElement(MarkdownContent, { content, streaming }))

test('TeX delimiters and dollar math render with the right display mode', () => {
  for (const [input, display] of [
    [String.raw`Example \(3 \times 3\) inline.`, false],
    [String.raw`\[x_1 * x_2 = \frac{a}{b}\]`, true],
    [String.raw`\[
\begin{aligned}
a &= b \\
c &= d
\end{aligned}
\]`, true],
    ['$x^2$', false],
    ['$$x^2$$', true],
    ['$$\nx^2\n$$', true],
  ]) {
    const html = render(input)
    assert.match(html, /class="katex"/, input)
    assert.equal(html.includes('class="katex-display"'), display, input)
    assert.doesNotMatch(html, /katex-error/)
  }
})

test('streaming only commits completed TeX and preserves code', () => {
  const code = '`\\(literal\\)`\n\n~~~text\n\\[literal\\] $x$\n~~~\n\n'
  const input = String.raw`Text \(x^2\) and \[3 \times 3\]`
  for (let end = 0; end <= input.length; end++) {
    const fragment = input.slice(0, end)
    const html = render(code + fragment, true)
    assert.match(html, /<code>\\\(literal\\\)<\/code>/)
    assert.match(html, /\\\[literal\\\] \$x\$/)
    assert.equal((html.match(/class="katex"/g) || []).length,
      Number(fragment.includes('\\)')) + Number(fragment.includes('\\]')))
  }
  assert.doesNotMatch(render(String.raw`\\(escaped\\) and \[unclosed`), /class="katex"/)
})

test('a streaming dollar block waits for the closing fence', () => {
  const input = '$$\n\\frac{1}{2}\n$$'
  for (let end = 0; end < input.length; end++) {
    assert.doesNotMatch(render(input.slice(0, end), true), /katex/)
  }
  assert.match(render(input, true), /katex-display/)
})
