import { useMemo, useState } from 'react'
import {
  AlertCircle,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  FileCode2,
  Globe,
  Loader2,
  Sparkles,
  Terminal,
  Workflow,
} from 'lucide-react'
import { formatDuration } from '../format'
import type { TimelineItem } from '../types'
import { describeCapabilityLoad, summarizeInput, ToolCard } from './ToolCard'

function truncate(text: string, max: number): string {
  const clean = text.replace(/\s+/g, ' ').trim()
  if (clean.length <= max) return clean
  return `${clean.slice(0, max - 1)}…`
}

function isHookAction(item: TimelineItem): boolean {
  return item.kind === 'action' && Boolean(item.text?.startsWith('Hook · '))
}

function itemLabel(item: TimelineItem): string {
  if (item.kind === 'tool') {
    return describeCapabilityLoad(item)?.label || item.name || 'tool'
  }
  if (isHookAction(item)) return 'Hook'
  const raw = (item.text || item.name || item.kind).trim()
  const colonIdx = raw.indexOf(':')
  if (colonIdx > 0 && colonIdx <= 28) {
    return raw.slice(0, colonIdx).trim()
  }
  return truncate(raw, 28)
}

function buildRunningSummary(items: TimelineItem[]): string {
  let active = items[items.length - 1]
  for (let i = items.length - 1; i >= 0; i--) {
    if (items[i].status === 'running') {
      active = items[i]
      break
    }
  }

  let head: string
  if (active.kind === 'tool') {
    const name = active.name || 'tool'
    const detail = summarizeInput(active)
    head = describeCapabilityLoad(active)?.label || (
      detail && detail !== name
        ? `Running ${name}: ${truncate(detail, 48)}`
        : `Running ${name}`
    )
  } else {
    const txt = (active.text || active.name || 'step').trim()
    head = `Running ${truncate(txt, 52)}`
  }

  if (items.length > 1) {
    return `${head} · ${items.length} steps`
  }
  return head
}

function buildDoneSummary(items: TimelineItem[]): string {
  const totalMs = items.reduce(
    (sum, item) => sum + (item.duration_ms && item.duration_ms > 0 ? item.duration_ms : 0),
    0,
  )
  const dur = formatDuration(totalMs)

  if (items.length === 1) {
    const only = items[0]
    let base: string
    if (only.kind === 'tool') {
      const name = only.name || 'tool'
      const detail = summarizeInput(only)
      base = describeCapabilityLoad(only)?.label || (
        detail && detail !== name
          ? `1 step · ${name}: ${truncate(detail, 48)}`
          : `1 step · ${name}`
      )
    } else {
      const txt = (only.text || only.name || 'step').trim()
      base = isHookAction(only) ? txt : `1 step · ${truncate(txt, 56)}`
    }
    return dur ? `${base} · ${dur}` : base
  }

  const counts = new Map<string, number>()
  for (const item of items) {
    const label = itemLabel(item)
    counts.set(label, (counts.get(label) || 0) + 1)
  }

  const allNonTool = items.every((i) => i.kind !== 'tool')
  if (counts.size === 1 && allNonTool) {
    const [onlyLabel] = counts.keys()
    const clean = onlyLabel.replace(/\s*·\s*/g, ' ').replace(/\s+/g, ' ').trim()
    const base = `${items.length} ${clean} steps`
    return dur ? `${base} · ${dur}` : base
  }

  const sorted = Array.from(counts.entries()).sort((a, b) => b[1] - a[1])
  const top = sorted.slice(0, 3).map(([label, count]) => `${count} ${label}`)
  if (sorted.length > 3) {
    top.push(`+${sorted.length - 3} more`)
  }
  const base = `${items.length} steps · ${top.join(', ')}`
  return dur ? `${base} · ${dur}` : base
}

type ExpandedEntry =
  | { type: 'tool'; item: TimelineItem }
  | {
      type: 'folded'
      key: string
      kind: 'hosted_action' | 'action'
      isHook: boolean
      text: string
      count: number
      duration_ms: number
      is_error: boolean
    }

function foldExpandedItems(items: TimelineItem[]): ExpandedEntry[] {
  const result: ExpandedEntry[] = []
  for (const item of items) {
    if (item.kind === 'tool') {
      result.push({ type: 'tool', item })
      continue
    }
    const kind: 'hosted_action' | 'action' =
      item.kind === 'hosted_action' ? 'hosted_action' : 'action'
    const text = (item.text || item.name || kind).trim()
    const itemErr = Boolean(item.is_error || item.status === 'error')
    const itemDur = item.duration_ms && item.duration_ms > 0 ? item.duration_ms : 0
    const prev = result[result.length - 1]
    if (prev && prev.type === 'folded' && prev.kind === kind && prev.text === text) {
      prev.count += 1
      prev.duration_ms += itemDur
      if (itemErr) prev.is_error = true
    } else {
      result.push({
        type: 'folded',
        key: item.id,
        kind,
        isHook: isHookAction(item),
        text,
        count: 1,
        duration_ms: itemDur,
        is_error: itemErr,
      })
    }
  }
  return result
}

export function ActivityGroup({ items }: { items: TimelineItem[] }) {
  const [userToggled, setUserToggled] = useState<boolean | null>(null)

  const hasRunning = useMemo(
    () => items.some((item) => item.status === 'running'),
    [items],
  )
  const errorCount = useMemo(
    () => items.filter((item) => item.is_error || item.status === 'error').length,
    [items],
  )
  const hasError = errorCount > 0
  const hasIncomplete = items.some((item) =>
    item.status === 'interrupted' ||
    (!item.output && item.status !== 'running' && Boolean(describeCapabilityLoad(item))),
  )
  const single = items.length === 1 ? items[0] : undefined
  const singleCapability = single && describeCapabilityLoad(single)
  const singleHook = single && isHookAction(single)
  const expanded = userToggled !== null ? userToggled : hasError

  const summaryText = useMemo(
    () => (hasRunning ? buildRunningSummary(items) : buildDoneSummary(items)),
    [items, hasRunning],
  )

  const expandedEntries = useMemo(
    () => (expanded ? foldExpandedItems(items) : []),
    [items, expanded],
  )

  const statusClass = hasRunning
    ? 'activity-status-running'
    : hasError
      ? 'activity-status-error'
      : 'activity-status-done'

  return (
    <div className={`activity-group ${statusClass}`}>
      <button
        type="button"
        className="activity-group-header"
        onClick={() => setUserToggled((prev) => !(prev !== null ? prev : hasError))}
        aria-expanded={expanded}
      >
        <span className="activity-status-icon">
          {hasRunning ? (
            <Loader2 size={13} className="spin" />
          ) : hasError ? (
            <AlertCircle size={13} className="state-err" />
          ) : hasIncomplete ? (
            <AlertCircle size={13} />
          ) : singleCapability?.kind === 'skill' ? (
            <Sparkles size={13} aria-hidden="true" />
          ) : singleCapability?.kind === 'command' ? (
            <FileCode2 size={13} aria-hidden="true" />
          ) : singleHook ? (
            <Workflow size={13} aria-hidden="true" />
          ) : (
            <CheckCircle2 size={13} className="state-ok" />
          )}
        </span>
        <span className="activity-summary-text" title={summaryText}>
          {summaryText}
        </span>
        <span className="activity-header-right">
          {errorCount > 0 && (
            <span className="activity-error-pill">
              {errorCount} {errorCount === 1 ? 'error' : 'errors'}
            </span>
          )}
          <span className="activity-chevron">
            {expanded ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
          </span>
        </span>
      </button>

      {expanded && (
        <div className="activity-group-body">
          {expandedEntries.map((entry) => {
            if (entry.type === 'tool') {
              return <ToolCard key={entry.item.id} item={entry.item} />
            }
            const dur = formatDuration(entry.duration_ms)
            return (
              <div
                key={entry.key}
                className={`activity-folded-row ${entry.kind === 'hosted_action' ? 'is-hosted' : entry.isHook ? 'is-hook' : 'is-action'} ${entry.is_error ? 'is-error' : ''}`}
              >
                <span className="activity-folded-icon">
                  {entry.kind === 'hosted_action' ? (
                    <Globe size={13} />
                  ) : entry.isHook ? (
                    <Workflow size={13} aria-hidden="true" />
                  ) : (
                    <Terminal size={13} />
                  )}
                </span>
                <span className="activity-folded-text">{entry.text}</span>
                {entry.count > 1 && (
                  <span className="activity-count-badge">× {entry.count}</span>
                )}
                {dur && <span className="tool-duration">{dur}</span>}
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
