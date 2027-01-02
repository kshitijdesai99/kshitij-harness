import type {} from 'remark-parse'
import type {} from 'mdast-util-math'
import type { Root } from 'mdast'
import type { Construct, State, Tokenizer } from 'micromark-util-types'
import type { Plugin } from 'unified'
import { markdownLineEnding, markdownSpace } from 'micromark-util-character'
import { visit } from 'unist-util-visit'

declare module 'micromark-util-types' {
  interface TokenTypeMap {
    texDelimited: 'texDelimited'
    texBoundary: 'texBoundary'
    texFlow: 'texFlow'
    texFlowFenceOpen: 'texFlowFenceOpen'
    texFlowFenceClose: 'texFlowFenceClose'
    texFlowValue: 'texFlowValue'
  }
}

const nonLazyContinuation: Construct = {
  partial: true,
  tokenize(effects, ok, nok) {
    const self = this
    const start: State = code => {
      if (code === null) return ok(code)
      effects.enter('lineEnding')
      effects.consume(code)
      effects.exit('lineEnding')
      return lineStart
    }
    const lineStart: State = code =>
      self.parser.lazy[self.now().line] ? nok(code) : ok(code)
    return start
  },
}

const closingDelimiter: Construct = {
  partial: true,
  tokenize(effects, ok, nok) {
    const start: State = code => {
      if (code !== 92) return nok(code) // \
      effects.enter('texFlowFenceClose')
      effects.consume(code)
      return bracket
    }
    const bracket: State = code => {
      if (code !== 93) return nok(code) // ]
      effects.consume(code)
      effects.exit('texFlowFenceClose')
      return trailingSpace
    }
    const trailingSpace: State = code => {
      if (markdownSpace(code)) {
        effects.consume(code)
        return trailingSpace
      }
      if (code === null || markdownLineEnding(code)) return ok(code)
      return nok(code)
    }
    return start
  },
}

// Parse block-level \[ ... \] before CommonMark flow constructs (such as
// Setext headings on standalone `=` or `-` lines, blank lines, `#`, `>`).
const tokenizeFlow: Tokenizer = function (effects, ok, nok) {
  const self = this

  const start: State = code => {
    if (code !== 92) return nok(code)
    effects.enter('texFlow')
    effects.enter('texFlowFenceOpen')
    effects.consume(code)
    return open
  }

  const open: State = code => {
    if (code !== 91) return nok(code) // [
    effects.consume(code)
    effects.exit('texFlowFenceOpen')
    return openingLine
  }

  const openingLine: State = code => {
    if (code === null) return endBlock(code)
    if (markdownLineEnding(code)) {
      if (self.interrupt) return endBlock(code)
      return effects.attempt(nonLazyContinuation, bodyLineStart, endBlock)(code)
    }
    if (code === 92) {
      return effects.attempt(closingDelimiter, endBlock, openingBackslash)(code)
    }
    effects.enter('texFlowValue')
    effects.consume(code)
    return openingInValue
  }

  const openingInValue: State = code => {
    if (code === null) {
      effects.exit('texFlowValue')
      return endBlock(code)
    }
    if (markdownLineEnding(code)) {
      effects.exit('texFlowValue')
      if (self.interrupt) return endBlock(code)
      return effects.attempt(nonLazyContinuation, bodyLineStart, endBlock)(code)
    }
    if (code === 92) {
      effects.exit('texFlowValue')
      return effects.attempt(closingDelimiter, endBlock, openingBackslash)(code)
    }
    effects.consume(code)
    return openingInValue
  }

  const openingBackslash: State = code => {
    effects.enter('texFlowValue')
    effects.consume(code)
    return openingAfterBackslash
  }

  const openingAfterBackslash: State = code => {
    // `\]` followed by non-whitespace on the opening line (e.g. `\[a\] and \[b\]`)
    // belongs to the paragraph text tokenizer instead of a flow block.
    if (code === 93) return nok(code)
    if (code === null) {
      effects.exit('texFlowValue')
      return endBlock(code)
    }
    if (markdownLineEnding(code)) {
      effects.exit('texFlowValue')
      if (self.interrupt) return endBlock(code)
      return effects.attempt(nonLazyContinuation, bodyLineStart, endBlock)(code)
    }
    effects.consume(code)
    return openingInValue
  }

  const bodyLineStart: State = code => {
    if (code === null) return endBlock(code)
    if (markdownLineEnding(code)) {
      return effects.attempt(nonLazyContinuation, bodyLineStart, endBlock)(code)
    }
    if (code === 92) {
      return effects.attempt(closingDelimiter, endBlock, bodyBackslash)(code)
    }
    effects.enter('texFlowValue')
    effects.consume(code)
    return bodyInValue
  }

  const bodyInValue: State = code => {
    if (code === null) {
      effects.exit('texFlowValue')
      return endBlock(code)
    }
    if (markdownLineEnding(code)) {
      effects.exit('texFlowValue')
      return effects.attempt(nonLazyContinuation, bodyLineStart, endBlock)(code)
    }
    if (code === 92) {
      effects.exit('texFlowValue')
      return effects.attempt(closingDelimiter, endBlock, bodyBackslash)(code)
    }
    effects.consume(code)
    return bodyInValue
  }

  const bodyBackslash: State = code => {
    effects.enter('texFlowValue')
    effects.consume(code)
    return bodyAfterBackslash
  }

  const bodyAfterBackslash: State = code => {
    if (code === null) {
      effects.exit('texFlowValue')
      return endBlock(code)
    }
    if (markdownLineEnding(code)) {
      effects.exit('texFlowValue')
      return effects.attempt(nonLazyContinuation, bodyLineStart, endBlock)(code)
    }
    effects.consume(code)
    return bodyInValue
  }

  const endBlock: State = code => {
    effects.exit('texFlow')
    return ok(code)
  }

  return start
}

const texFlow: Construct = {
  name: 'texFlow',
  concrete: true,
  tokenize: tokenizeFlow,
}

// Parse before Markdown consumes backslash escapes. Micromark handles code,
// links and escaped backslashes, and rolls back unclosed expressions.
const tokenizeText: Tokenizer = (effects, ok, nok) => {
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
  let texFlowClosed = false

  ;(data.micromarkExtensions ??= []).push({
    flow: { 92: texFlow },
    text: { 92: { tokenize: tokenizeText } },
  })
  ;(data.fromMarkdownExtensions ??= []).push({
    enter: {
      texFlow(token) {
        texFlowClosed = false
        this.enter({
          type: 'math',
          meta: null,
          value: '',
          data: {
            hName: 'code',
            hProperties: { className: ['math-display'] },
            hChildren: [],
          },
        }, token)
        this.buffer()
      },
      texFlowFenceClose() {
        texFlowClosed = true
      },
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
    exit: {
      texFlowValue(token) {
        this.config.enter.data.call(this, token)
        this.config.exit.data.call(this, token)
      },
      texFlow(token) {
        const value = this.resume().replace(/^(\r?\n|\r)|(\r?\n|\r)$/g, '')
        const node = this.stack[this.stack.length - 1]
        this.exit(token)
        if (node && node.type === 'math') {
          if (texFlowClosed) {
            node.value = value
            node.data = {
              hName: 'code',
              hProperties: { className: ['math-display'] },
              hChildren: [{ type: 'text', value }],
            }
          } else {
            const raw = this.sliceSerialize(token)
            node.value = raw
            node.data = {
              hName: 'span',
              hChildren: [{ type: 'text', value: raw }],
            }
          }
        }
        texFlowClosed = false
      },
      texDelimited(token) { this.exit(token) },
    },
  })
  return (tree, file) => {
    const source = String(file)
    // An open dollar block parses as math even before the closing fence
    // arrives. Keep it readable instead of sending partial TeX to KaTeX.
    visit(tree, 'math', node => {
      if (!node.position) return
      const raw = source.slice(node.position.start.offset, node.position.end.offset)
      if (!raw.trimStart().startsWith('$$')) return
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
