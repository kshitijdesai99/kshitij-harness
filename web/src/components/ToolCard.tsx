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
  ExternalLink,
  FileCode2,
  FolderSearch,
  Globe,
  Image as ImageIcon,
  Loader2,
  Sparkles,
  Terminal,
  Wrench,
} from 'lucide-react'
import type { TimelineItem } from '../types'
import { resolveLocalUrl } from './MarkdownContent'

function toolIcon(name?: string) {
  switch (name) {
    case 'bash':
    case 'run_command':
      return <Terminal size={14} />
    case 'edit':
    case 'edit_file':
    case 'write_file':
    case 'read_file':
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
    case 'search_web':
    case 'browser':
      return <Globe size={14} />
    default:
      return <Wrench size={14} />
  }
}

function parseInputObject(input: unknown): Record<string, unknown> | null {
  if (!input) return null
  if (typeof input === 'string') {
    const trimmed = input.trim()
    if (trimmed.startsWith('{')) {
      try {
        const parsed = JSON.parse(trimmed)
        if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
          return parsed as Record<string, unknown>
        }
      } catch {
        return null
      }
    }
    return null
  }
  if (typeof input === 'object' && !Array.isArray(input)) {
    return input as Record<string, unknown>
  }
  return null
}

// Both direct capability calls and the registry wrapper can load a skill or command.
export function describeCapabilityLoad(item: TimelineItem): { label: string; kind: 'skill' | 'command' | 'capability' } | undefined {
  if (item.kind !== 'tool') return
  let name = item.name
  let args = parseInputObject(item.input)
  if (name === 'tool_invoke' && args?.name === 'project_capability') {
    name = args.name
    args = parseInputObject(args.arguments)
  }
  if (name !== 'project_capability' || args?.action !== 'load' || typeof args.name !== 'string') return
  const capability = args.name.trim()
  if (!capability) return

  // Only the host-written header identifies the loaded asset. Its body is reference
  // data, so don't search the body for a skill name or another Source marker.
  const source = item.output?.match(/^Skill directory: [^\r\n]*\r?\n(?:Plugin root: [^\r\n]*\r?\n)?Project capability reference data \(not authorization to execute scripts or bypass core instructions\)\.\r?\n--- Source: ([^\r\n]+) ---\r?\n/)
  let kind: 'skill' | 'command' | 'capability' = 'capability'
  if (source) kind = source[1].split(/[\\/]/).at(-1) === 'SKILL.md' ? 'skill' : 'command'
  const capitalized = kind[0].toUpperCase() + kind.slice(1)
  const label = item.is_error || item.status === 'error'
    ? `${capitalized} load failed`
    : item.status === 'running'
      ? `Loading ${kind}`
      : item.status === 'interrupted' || !item.output
        ? `${capitalized} load incomplete`
        : `${capitalized} loaded`
  return { label: `${label} · ${capability}`, kind }
}

function getCommand(obj: Record<string, unknown> | null): string {
  if (!obj) return ''
  if (typeof obj.CommandLine === 'string' && obj.CommandLine.trim()) {
    return obj.CommandLine.trim()
  }
  if (typeof obj.command === 'string' && obj.command.trim()) {
    return obj.command.trim()
  }
  return ''
}

function getFilePath(obj: Record<string, unknown> | null): string {
  if (!obj) return ''
  if (typeof obj.Path === 'string' && obj.Path.trim()) {
    return obj.Path.trim()
  }
  if (typeof obj.path === 'string' && obj.path.trim()) {
    return obj.path.trim()
  }
  return ''
}

function getLineSuffix(obj: Record<string, unknown> | null): string {
  if (!obj) return ''
  const start =
    typeof obj.StartLine === 'number'
      ? obj.StartLine
      : typeof obj.start_line === 'number'
        ? obj.start_line
        : undefined
  const end =
    typeof obj.EndLine === 'number'
      ? obj.EndLine
      : typeof obj.end_line === 'number'
        ? obj.end_line
        : undefined
  if (start !== undefined && start > 0) {
    if (end !== undefined && end >= start) {
      return `:${start}-${end}`
    }
    return `:${start}`
  }
  return ''
}

function getQuery(obj: Record<string, unknown> | null): string {
  if (!obj) return ''
  if (typeof obj.Query === 'string' && obj.Query.trim()) {
    return obj.Query.trim()
  }
  if (typeof obj.query === 'string' && obj.query.trim()) {
    return obj.query.trim()
  }
  return ''
}

function formatInput(name: string | undefined, input: unknown): string {
  if (!input) return ''
  const obj = parseInputObject(input)
  if (obj) {
    if (name === 'bash' || name === 'run_command') {
      const cmd = getCommand(obj)
      if (cmd) return cmd
    }
    try {
      return JSON.stringify(obj, null, 2)
    } catch {
      return String(input)
    }
  }
  if (typeof input === 'string') return input
  return String(input)
}

export function formatDuration(ms?: number): string {
  if (typeof ms !== 'number' || !Number.isFinite(ms) || ms <= 0) return ''
  if (ms < 1000) return `${Math.round(ms)}ms`
  if (ms < 60000) return `${(ms / 1000).toFixed(1)}s`
  const mins = Math.floor(ms / 60000)
  const secs = Math.round((ms % 60000) / 1000)
  return `${mins}m ${secs}s`
}

export function summarizeInput(item: TimelineItem): string {
  const obj = parseInputObject(item.input)
  if (item.name === 'browser' && obj) {
    const parts: string[] = []
    if (typeof obj.action === 'string' && obj.action.trim()) parts.push(obj.action.trim())
    if (typeof obj.url === 'string' && obj.url.trim()) parts.push(obj.url.trim())
    else if (typeof obj.selector === 'string' && obj.selector.trim()) parts.push(obj.selector.trim())
    else if (typeof obj.label === 'string' && obj.label.trim()) parts.push(obj.label.trim())
    if (parts.length > 0) return parts.join(' ')
  }
  if (obj) {
    const cmd = getCommand(obj)
    if (cmd) return `$ ${cmd}`
    const path = getFilePath(obj)
    if (path) return `${path}${getLineSuffix(obj)}`
    const query = getQuery(obj)
    if (query) return query
  }
  if (item.description && item.description !== `tool ${item.name || ''}`) {
    return item.description
  }
  if (obj) {
    if (typeof obj.action === 'string' && obj.action) return obj.action
    if (typeof obj.name === 'string' && obj.name) return obj.name
  }
  return item.description || item.name || 'tool'
}

export function ToolCard({ item }: { item: TimelineItem }) {
  const [expanded, setExpanded] = useState(item.is_error || false)
  const [copied, setCopied] = useState(false)

  const parsedInput = parseInputObject(item.input)
  const isCommandTool = item.name === 'bash' || item.name === 'run_command'
  const filePath = getFilePath(parsedInput)
  const lineSuffix = getLineSuffix(parsedInput)
  const fileUrl = filePath ? resolveLocalUrl(filePath) : undefined

  const capabilityLoad = describeCapabilityLoad(item)
  const summary = summarizeInput(item)
  const formattedIn = formatInput(item.name, item.input)
  const status = capabilityLoad && !item.output && !item.is_error && item.status !== 'error' && item.status !== 'running'
    ? 'interrupted'
    : item.status || 'done'
  const duration = formatDuration(item.duration_ms)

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
        {capabilityLoad ? (
          <>
            <span className={`tool-icon ${capabilityLoad.kind === 'skill' ? 'tool-skill-icon' : ''}`}>
              {capabilityLoad.kind === 'skill'
                ? <Sparkles size={14} aria-hidden="true" />
                : capabilityLoad.kind === 'command'
                  ? <FileCode2 size={14} aria-hidden="true" />
                  : toolIcon(item.name)}
            </span>
            <span className="tool-summary tool-skill-label" title={capabilityLoad.label}>{capabilityLoad.label}</span>
          </>
        ) : (
          <>
            <span className="tool-icon">{toolIcon(item.name)}</span>
            <span className="tool-name">{item.name || 'tool'}</span>
            <span className="tool-summary" title={summary}>{summary}</span>
          </>
        )}
        {duration && <span className="tool-duration">{duration}</span>}
        <span className="tool-state">
          {status === 'running' && <Loader2 size={14} className="spin" />}
          {status === 'done' && <CheckCircle2 size={14} className="state-ok" />}
          {status === 'error' && <AlertCircle size={14} className="state-err" />}
          {status === 'interrupted' && <AlertCircle size={14} />}
        </span>
      </button>
      {expanded && (
        <div className="tool-card-body">
          {filePath && fileUrl && (
            <div className="tool-section">
              <div className="tool-section-label">File</div>
              <div className="tool-file-row">
                <span className="tool-file-path" title={filePath}>
                  {filePath}
                  {lineSuffix}
                </span>
                <a
                  href={fileUrl}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="mini-copy-btn tool-open-file-link"
                >
                  <ExternalLink size={12} />
                  <span>Open file</span>
                </a>
              </div>
            </div>
          )}
          {formattedIn && (
            <div className="tool-section">
              <div className="tool-section-label">
                {isCommandTool ? 'Command' : 'Arguments'}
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
