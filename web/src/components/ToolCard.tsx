import { useState } from 'react'
import {
  AlertCircle,
  BarChart2,
  Bot,
  Brain,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Copy,
  FileCode2,
  FolderSearch,
  Globe,
  Image as ImageIcon,
  Loader2,
  Terminal,
  Wrench,
} from 'lucide-react'
import type { TimelineItem } from '../types'

function toolIcon(name?: string) {
  switch (name) {
    case 'bash':
      return <Terminal size={14} />
    case 'edit':
      return <FileCode2 size={14} />
    case 'delegate':
    case 'agents':
      return <Bot size={14} />
    case 'workspace':
      return <FolderSearch size={14} />
    case 'memory':
      return <Brain size={14} />
    case 'view_image':
      return <ImageIcon size={14} />
    case 'visual':
      return <BarChart2 size={14} />
    case 'enable_web_search':
    case 'web_search':
      return <Globe size={14} />
    default:
      return <Wrench size={14} />
  }
}

function formatInput(name: string | undefined, input: unknown): string {
  if (!input) return ''
  if (typeof input === 'string') return input
  if (typeof input === 'object' && input !== null) {
    const obj = input as Record<string, unknown>
    if (name === 'bash' && typeof obj.command === 'string') {
      return obj.command
    }
    try {
      return JSON.stringify(obj, null, 2)
    } catch {
      return String(input)
    }
  }
  return String(input)
}

function summarizeInput(item: TimelineItem): string {
  if (item.description) return item.description
  if (item.input && typeof item.input === 'object' && item.input !== null) {
    const obj = item.input as Record<string, unknown>
    if (typeof obj.command === 'string') return obj.command
    if (typeof obj.path === 'string') return obj.path
    if (typeof obj.action === 'string') return obj.action
    if (typeof obj.name === 'string') return obj.name
  }
  return item.name || 'tool'
}

export function ToolCard({ item }: { item: TimelineItem }) {
  const [expanded, setExpanded] = useState(item.is_error || false)
  const [copied, setCopied] = useState(false)

  const summary = summarizeInput(item)
  const formattedIn = formatInput(item.name, item.input)
  const status = item.status || 'done'

  const copyOutput = async () => {
    if (!item.output) return
    try {
      await navigator.clipboard.writeText(item.output)
      setCopied(true)
      setTimeout(() => setCopied(false), 1400)
    } catch {
      // ignore
    }
  }

  return (
    <div className={`tool-card tool-status-${status}`}>
      <button
        type="button"
        className="tool-card-header"
        onClick={() => setExpanded((v) => !v)}
        aria-expanded={expanded}
      >
        <span className="tool-chevron">
          {expanded ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
        </span>
        <span className="tool-icon">{toolIcon(item.name)}</span>
        <span className="tool-name">{item.name || 'tool'}</span>
        <span className="tool-summary" title={summary}>
          {summary}
        </span>
        <span className="tool-state">
          {status === 'running' && <Loader2 size={14} className="spin" />}
          {status === 'done' && <CheckCircle2 size={14} className="state-ok" />}
          {status === 'error' && <AlertCircle size={14} className="state-err" />}
        </span>
      </button>
      {expanded && (
        <div className="tool-card-body">
          {formattedIn && (
            <div className="tool-section">
              <div className="tool-section-label">
                {item.name === 'bash' ? 'Command' : 'Arguments'}
              </div>
              <pre className="tool-pre">{formattedIn}</pre>
            </div>
          )}
          {item.output !== undefined && item.output !== '' && (
            <div className="tool-section">
              <div className="tool-section-label-row">
                <span className="tool-section-label">
                  {item.is_error ? 'Error Output' : 'Output'}
                </span>
                <button
                  type="button"
                  className="mini-copy-btn"
                  onClick={copyOutput}
                >
                  {copied ? <Check size={12} /> : <Copy size={12} />}
                  <span>{copied ? 'Copied' : 'Copy'}</span>
                </button>
              </div>
              <pre className={`tool-pre ${item.is_error ? 'tool-pre-error' : ''}`}>
                {item.output}
              </pre>
            </div>
          )}
        </div>
      )}
    </div>
  )
}
