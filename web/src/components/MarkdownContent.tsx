import React, { useState } from 'react'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import remarkMath from 'remark-math'
import { remarkTex } from './remarkTex'
import rehypeKatex from 'rehype-katex'
import rehypeHighlight from 'rehype-highlight'
import { Check, Copy, ExternalLink } from 'lucide-react'

interface MarkdownContentProps {
  content: string
  streaming?: boolean
  onImageClick?: (src: string) => void
}

function markdownUrlTransform(url: string, key: string): string {
  const trimmed = url.trim()
  if (!trimmed) return ''
  const normalized = trimmed.replace(/[\u0000-\u001f\u007f]+/g, '').trim().toLowerCase()
  if (normalized.startsWith('javascript:') || normalized.startsWith('vbscript:')) {
    return ''
  }
  if (normalized.startsWith('data:')) {
    return key === 'src' && normalized.startsWith('data:image/') ? trimmed : ''
  }
  if (
    normalized.startsWith('http://') ||
    normalized.startsWith('https://') ||
    normalized.startsWith('mailto:') ||
    normalized.startsWith('file://') ||
    trimmed.startsWith('#') ||
    trimmed.startsWith('/api/') ||
    trimmed.startsWith('/')
  ) {
    return trimmed
  }
  const colon = normalized.indexOf(':')
  if (colon !== -1) {
    const slash = normalized.indexOf('/')
    const question = normalized.indexOf('?')
    const hash = normalized.indexOf('#')
    if (
      (slash === -1 || colon < slash) &&
      (question === -1 || colon < question) &&
      (hash === -1 || colon < hash)
    ) {
      return ''
    }
  }
  return trimmed
}

export function resolveLocalUrl(raw?: string): string | undefined {
  if (!raw) return raw
  const trimmed = raw.trim()
  const lower = trimmed.toLowerCase()
  if (
    lower.startsWith('http://') ||
    lower.startsWith('https://') ||
    lower.startsWith('data:') ||
    lower.startsWith('mailto:') ||
    trimmed.startsWith('#') ||
    trimmed.startsWith('/api/')
  ) {
    return trimmed
  }
  const hashIdx = trimmed.indexOf('#')
  const basePath = hashIdx >= 0 ? trimmed.slice(0, hashIdx) : trimmed
  const fragment = hashIdx >= 0 ? trimmed.slice(hashIdx) : ''
  if (!basePath) return fragment || undefined
  return `/api/file?path=${encodeURIComponent(basePath)}${fragment}`
}

function extractText(node: React.ReactNode): string {
  if (typeof node === 'string' || typeof node === 'number') return String(node)
  if (Array.isArray(node)) return node.map(extractText).join('')
  if (React.isValidElement(node)) {
    const props = node.props as { children?: React.ReactNode }
    return extractText(props.children)
  }
  return ''
}

function CodeBlock({
  className,
  children,
}: {
  className?: string
  children: React.ReactNode
}) {
  const [copied, setCopied] = useState(false)
  const match = /language-([\w+-]+)/.exec(className || '')
  const language = match?.[1] || 'text'
  const rawCode = extractText(children).replace(/\n$/, '')

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(rawCode)
      setCopied(true)
      setTimeout(() => setCopied(false), 1600)
    } catch {
      // fallback ignored
    }
  }

  return (
    <div className="code-block">
      <div className="code-block-header">
        <span className="code-lang">{language}</span>
        <button
          type="button"
          className="code-copy-btn"
          onClick={handleCopy}
          title="Copy code"
        >
          {copied ? <Check size={13} /> : <Copy size={13} />}
          <span>{copied ? 'Copied' : 'Copy'}</span>
        </button>
      </div>
      <pre>
        <code className={className}>{children}</code>
      </pre>
    </div>
  )
}

export const MarkdownContent = React.memo(function MarkdownContent({
  content,
  streaming,
  onImageClick,
}: MarkdownContentProps) {
  return (
    <div className={`markdown-body ${streaming ? 'is-streaming' : ''}`}>
      <ReactMarkdown
        urlTransform={markdownUrlTransform}
        remarkPlugins={[remarkGfm, remarkMath, remarkTex]}
        rehypePlugins={[rehypeKatex, [rehypeHighlight, { detect: true, ignoreMissing: true }]]}
        components={{
          pre({ children }) {
            const child = React.Children.toArray(children)[0]
            if (React.isValidElement(child)) {
              const props = child.props as {
                className?: string
                children?: React.ReactNode
              }
              return <CodeBlock className={props.className}>{props.children}</CodeBlock>
            }
            return <pre>{children}</pre>
          },
          img({ src, alt }) {
            const resolved = resolveLocalUrl(src)
            if (!resolved) return null
            return (
              <span className="md-image-wrap">
                <img
                  src={resolved}
                  alt={alt || 'Generated image'}
                  className="md-inline-image"
                  loading="lazy"
                  onClick={() => onImageClick?.(resolved)}
                />
                <span className="md-image-bar">
                  <span className="md-image-caption">{alt || src}</span>
                  <a
                    href={resolved}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="md-image-open"
                  >
                    <ExternalLink size={12} />
                    <span>Open</span>
                  </a>
                </span>
              </span>
            )
          },
          a({ href, children }) {
            const resolved = resolveLocalUrl(href)
            return (
              <a href={resolved} target="_blank" rel="noopener noreferrer">
                {children}
              </a>
            )
          },
        }}
      >
        {content}
      </ReactMarkdown>
      {streaming && <span className="stream-cursor" aria-hidden="true" />}
    </div>
  )
})
