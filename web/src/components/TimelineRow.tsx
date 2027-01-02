import { useEffect, useRef, useState } from 'react'
import {
  AlertTriangle,
  Bot,
  Check,
  Copy,
  Info,
  Sparkles,
} from 'lucide-react'
import { MarkdownContent } from './MarkdownContent'
import type { TimelineItem } from '../types'

export function TimelineRow({
  item,
  onImageClick,
}: {
  item: TimelineItem
  onImageClick: (src: string) => void
}) {
  switch (item.kind) {
    case 'user':
      return (
        <div className="msg-user-row">
          <div className="msg-user-bubble">
            {item.loaded_skill && (
              <span className="msg-loaded-skill">
                <Sparkles size={13} aria-hidden="true" />
                Skill loaded · /{item.loaded_skill}
              </span>
            )}
            {item.image_preview && (
              <button
                type="button"
                className="msg-image-btn"
                onClick={() => onImageClick(item.image_preview!)}
              >
                <img
                  src={item.image_preview}
                  alt="Attached"
                  className="msg-image-preview"
                />
              </button>
            )}
            <div className="msg-user-text">{item.text}</div>
          </div>
        </div>
      )

    case 'commentary':
      return (
        <div className="msg-commentary">
          <MarkdownContent
            content={item.text || ''}
            streaming={item.streaming}
            onImageClick={onImageClick}
          />
        </div>
      )

    case 'assistant':
      return (
        <div className="msg-assistant">
          <MarkdownContent
            content={item.text || ''}
            streaming={item.streaming}
            onImageClick={onImageClick}
          />
          {!item.streaming && item.text && (
            <CopyMarkdownButton text={item.text} />
          )}
        </div>
      )

    case 'notice': {
      const txt = item.text || ''
      if (
        txt.startsWith('Memory search:') ||
        txt.startsWith('(context)') ||
        txt.startsWith('(project config)')
      ) {
        return null
      }
      return (
        <div className="inline-pill pill-notice">
          <Info size={13} />
          <span>{txt}</span>
        </div>
      )
    }

    case 'warning':
      return (
        <div className="inline-pill pill-warning">
          <AlertTriangle size={13} />
          <span>{item.text}</span>
        </div>
      )

    case 'error':
      return (
        <div className="error-card">
          <AlertTriangle size={15} />
          <span>{item.text}</span>
        </div>
      )

    case 'agent_result':
      return (
        <div className="agent-result-card">
          <div className="agent-result-header">
            <Bot size={15} />
            <span className="agent-result-name">
              Worker result — {item.agent_name}
              {item.task_id ? ` (${item.task_id})` : ''}
            </span>
            {item.truncated && <span className="agent-truncated">truncated</span>}
          </div>
          {item.task && (
            <details className="agent-task-details">
              <summary>Assigned task</summary>
              <pre>{item.task}</pre>
            </details>
          )}
          <div className="agent-result-body">
            <MarkdownContent
              content={item.conclusion || '_No final conclusion reported._'}
              onImageClick={onImageClick}
            />
          </div>
        </div>
      )

    default:
      return null
  }
}

export function CopyMarkdownButton({ text }: { text: string }) {
  const [copied, setCopied] = useState(false)
  const timerRef = useRef<number | null>(null)

  useEffect(() => {
    return () => {
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current)
      }
    }
  }, [])

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current)
      }
      timerRef.current = window.setTimeout(() => {
        setCopied(false)
        timerRef.current = null
      }, 1800)
    } catch {
      // ignore clipboard errors
    }
  }

  return (
    <div className="msg-actions">
      <button
        type="button"
        className={`copy-md-btn ${copied ? 'is-copied' : ''}`}
        onClick={() => void handleCopy()}
        title={copied ? 'Copied' : 'Copy markdown'}
        aria-label={copied ? 'Copied' : 'Copy markdown'}
      >
        {copied ? <Check size={13} /> : <Copy size={13} />}
        {copied && <span>Copied</span>}
      </button>
    </div>
  )
}
