import type {} from 'remark-parse'
import type {} from 'mdast-util-math'
import type { Root } from 'mdast'
import type { State, Tokenizer } from 'micromark-util-types'
import type { Plugin } from 'unified'
import { markdownLineEnding } from 'micromark-util-character'
import { visit } from 'unist-util-visit'

declare module 'micromark-util-types' {
  interface TokenTypeMap {
    texDelimited: 'texDelimited'
    texBoundary: 'texBoundary'
  }
}

// Parse before Markdown consumes backslash escapes. Micromark handles code,
// links and escaped backslashes, and rolls back unclosed expressions.
const tokenize: Tokenizer = (effects, ok, nok) => {
  let close: number
  const start: State = code => {
    effects.enter('texDelimited')
    effects.consume(code)
    return open
  }
  const open: State = code => {
    if (code !== 40 && code !== 91) return nok(code) // ( or [
    close = code === 40 ? 41 : 93
    effects.consume(code)
    return body
  }
  // Mark line boundaries for micromark's paragraph splicing. The complete
  // original token is serialized below, including the line breaks.
  const consumeBody = (code: number) => {
    if (markdownLineEnding(code)) effects.enter('texBoundary')
    effects.consume(code)
    if (markdownLineEnding(code)) effects.exit('texBoundary')
  }
  const body: State = code => {
    if (code === null) return nok(code)
    consumeBody(code)
    return code === 92 ? escaped : body
  }
  const escaped: State = code => {
    if (code === null) return nok(code)
    if (code !== close) {
      consumeBody(code)
      return body
    }
    effects.enter('texBoundary')
    effects.consume(code)
    effects.exit('texBoundary')
    effects.exit('texDelimited')
    return ok
  }
  return start
}

export const remarkTex: Plugin<[], Root> = function () {
  const data = this.data()
  ;(data.micromarkExtensions ??= []).push({ text: { 92: { tokenize } } })
  ;(data.fromMarkdownExtensions ??= []).push({
    enter: {
      texDelimited(token) {
        const raw = this.sliceSerialize(token)
        const value = raw.slice(2, -2)
        this.enter({
          type: 'inlineMath',
          value,
          data: {
            hName: 'code',
            hProperties: { className: [raw[1] === '[' ? 'math-display' : 'math-inline'] },
            hChildren: [{ type: 'text', value }],
          },
        }, token)
      },
    },
    exit: { texDelimited(token) { this.exit(token) } },
  })
  return (tree, file) => {
    const source = String(file)
    // An open dollar block parses as math even before the closing fence
    // arrives. Keep it readable instead of sending partial TeX to KaTeX.
    visit(tree, 'math', node => {
      if (!node.position) return
      const raw = source.slice(node.position.start.offset, node.position.end.offset)
      if (!raw.trimEnd().includes('\n') || !raw.trimEnd().endsWith('$$')) {
        node.data = { hName: 'span', hChildren: [{ type: 'text', value: raw }] }
      }
    })
    // remark-math treats same-line double dollars as inline math.
    visit(tree, 'inlineMath', node => {
      const start = node.position?.start.offset
      if (start !== undefined && source.startsWith('$$', start) && node.data?.hProperties) {
        node.data.hProperties.className = ['math-display']
      }
    })
  }
}
