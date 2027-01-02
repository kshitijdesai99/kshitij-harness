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

test('multi-line \\[ ... \\] display blocks resist Markdown block constructs', () => {
  const cases = [
    {
      name: 'standalone = line (would otherwise trigger Setext H1)',
      input: String.raw`\[
\text{Loss reduction}
=
\frac{0.313-0.224}{0.313}\times100
\]`,
      forbidden: /<h1[\s>]/,
    },
    {
      name: 'standalone - line (would otherwise trigger Setext H2)',
      input: String.raw`\[
a
-
b
\]`,
      forbidden: /<h2[\s>]/,
    },
    {
      name: 'blank line inside display math',
      input: String.raw`\[
a = 1

b = 2
\]`,
      forbidden: /<p>b = 2/,
    },
    {
      name: 'blockquote marker (>) inside display math',
      input: String.raw`\[
a
> b
\]`,
      forbidden: /<blockquote[\s>]/,
    },
    {
      name: 'up to 3 leading spaces before \\[',
      input: String.raw`   \[
a
=
b
   \]`,
      forbidden: /<h1[\s>]/,
    },
    {
      name: 'interrupting a paragraph without a blank line',
      input: String.raw`Intro line
\[
a
=
b
\]`,
      forbidden: /<h1[\s>]/,
    },
  ]

  for (const { name, input, forbidden } of cases) {
    const html = render(input)
    assert.match(html, /class="katex"/, name)
    assert.match(html, /class="katex-display"/, name)
    assert.doesNotMatch(html, /katex-error/, name)
    assert.doesNotMatch(html, forbidden, name)
  }

  // A bare `# ` line is an ATX heading in Markdown (and a macro-parameter error
  // in KaTeX); verify the block is kept intact and never parsed as <h1>.
  const withHash = render(String.raw`\[
x = 1
# not a heading
\]`)
  assert.doesNotMatch(withHash, /<h1[\s>]/)
  assert.doesNotMatch(withHash, /<p[\s>]/)

  // Multi-line \[ ... \] inside a blockquote still renders as display math.
  const inBlockquote = render(String.raw`> \[
> a
> =
> b
> \]`)
  assert.match(inBlockquote, /<blockquote>/)
  assert.match(inBlockquote, /class="katex-display"/)
  assert.doesNotMatch(inBlockquote, /katex-error/)
  assert.doesNotMatch(inBlockquote, /<h1[\s>]/)
})

test('streaming multi-line \\[ ... \\] with standalone = avoids Setext H1 flicker and partial KaTeX', () => {
  const input = String.raw`\[
\text{Loss reduction}
=
\frac{0.313-0.224}{0.313}\times100
\]`
  for (let end = 0; end < input.length; end++) {
    const html = render(input.slice(0, end), true)
    assert.doesNotMatch(html, /class="katex"/, `prefix length ${end}`)
    assert.doesNotMatch(html, /<h1[\s>]/, `prefix length ${end}`)
  }
  const complete = render(input, true)
  assert.match(complete, /class="katex-display"/)
  assert.doesNotMatch(complete, /katex-error/)
  assert.doesNotMatch(complete, /<h1[\s>]/)
})

test('inline and edge-case \\[ ... \\] expressions behave properly', () => {
  const twoOnOneLine = render(String.raw`\[a\] and \[b\]`)
  assert.equal((twoOnOneLine.match(/class="katex"/g) || []).length, 2)
  assert.match(twoOnOneLine, /and/)
  assert.doesNotMatch(twoOnOneLine, /katex-error/)

  const escapedOpen = render(String.raw`\\[
a = b
\]`)
  assert.doesNotMatch(escapedOpen, /class="katex"/)

  const indentedCode = render('    \\[\n    a = b\n    \\]')
  assert.doesNotMatch(indentedCode, /class="katex"/)
  assert.match(indentedCode, /<pre>/)
})
