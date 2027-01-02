export type TraceToken =
  | { type: 'text'; text: string }
  | { type: 'note'; id: number; text: string }

function pushText(tokens: TraceToken[], text: string): void {
  if (!text) return
  const prev = tokens[tokens.length - 1]
  if (prev && prev.type === 'text') {
    prev.text += text
    return
  }
  tokens.push({ type: 'text', text })
}

function tokenizeSegment(segment: string, insideBrackets: boolean, tokens: TraceToken[]): void {
  // Inside [...], match #ID (e.g. #33 in #33=0.5262) or standalone positive integers (e.g. [33 37 35]).
  // Outside [...], match only explicit #ID references (e.g. loaded: #42, #35).
  const pattern = insideBrackets
    ? /(?<![A-Za-z0-9_])#([1-9]\d*)(?![.\d])|(?<![#.\d=A-Za-z_-])([1-9]\d*)(?![.\d=A-Za-z_-])/g
    : /(?<![A-Za-z0-9_])#([1-9]\d*)(?![.\d])/g

  let lastIndex = 0
  for (const match of segment.matchAll(pattern)) {
    const idx = match.index ?? 0
    if (idx > lastIndex) {
      pushText(tokens, segment.slice(lastIndex, idx))
    }
    const raw = match[0]
    const idStr = match[1] ?? match[2]
    const id = Number(idStr)
    if (Number.isSafeInteger(id) && id > 0) {
      tokens.push({ type: 'note', id, text: raw })
    } else {
      pushText(tokens, raw)
    }
    lastIndex = idx + raw.length
  }
  if (lastIndex < segment.length) {
    pushText(tokens, segment.slice(lastIndex))
  }
}

/**
 * Tokenize a sanitized RecallTrace diagnostic string into plain text and
 * clickable note-ID tokens without matching floats (0.35, 0.5262) or durations (4.184s).
 */
export function tokenizeMemoryTrace(trace: string): TraceToken[] {
  if (!trace) return []
  const tokens: TraceToken[] = []
  let i = 0
  while (i < trace.length) {
    const open = trace.indexOf('[', i)
    if (open === -1) {
      tokenizeSegment(trace.slice(i), false, tokens)
      break
    }
    if (open > i) {
      tokenizeSegment(trace.slice(i, open), false, tokens)
    }
    const close = trace.indexOf(']', open + 1)
    if (close === -1) {
      tokenizeSegment(trace.slice(open), false, tokens)
      break
    }
    pushText(tokens, '[')
    tokenizeSegment(trace.slice(open + 1, close), true, tokens)
    pushText(tokens, ']')
    i = close + 1
  }
  return tokens
}
