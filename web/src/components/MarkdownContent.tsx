import React, { useState } from 'react'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import remarkMath from 'remark-math'
import rehypeKatex from 'rehype-katex'
import rehypeHighlight from 'rehype-highlight'
import { Check, Copy, ExternalLink } from 'lucide-react'

interface MarkdownContentProps {
  content: string
  streaming?: boolean
  onImageClick?: (src: string) => void
}

function resolveLocalUrl(raw?: string): string | undefined {
  if (!raw) return raw
  const trimmed = raw.trim()
  if (
    trimmed.startsWith('http://') ||
    trimmed.startsWith('https://') ||
    trimmed.startsWith('data:') ||
    trimmed.startsWith('mailto:') ||
    trimmed.startsWith('#') ||
    trimmed.startsWith('/api/')
  ) {
    return trimmed
  }
  return `/api/file?path=${encodeURIComponent(trimmed)}`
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
        remarkPlugins={[remarkGfm, remarkMath]}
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
