import { useMemo, useState } from 'react'
import {
  Bot,
  Check,
  ChevronDown,
  ChevronRight,
  GitFork,
  MessageSquare,
  Minimize2,
  Plus,
  Search,
  Trash2,
  X,
} from 'lucide-react'
import type { SessionSummary } from '../types'

interface SessionsSidebarProps {
  open: boolean
  sessions: SessionSummary[]
  running: boolean
  hasConversation: boolean
  onNew: () => Promise<void>
  onResume: (id: string) => Promise<void>
  onDelete: (id: string) => Promise<void>
  onFork: () => Promise<void>
  onCompact: () => Promise<void>
}

function formatRelativeTime(iso: string): string {
  try {
    const d = new Date(iso)
    const diffMs = Date.now() - d.getTime()
    if (diffMs < 60_000) return 'Just now'
    if (diffMs < 3_600_000) return `${Math.floor(diffMs / 60_000)}m ago`
    if (diffMs < 86_400_000) return `${Math.floor(diffMs / 3_600_000)}h ago`
    return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric' })
  } catch {
    return ''
  }
}

export function SessionsSidebar({
  open,
  sessions,
  running,
  hasConversation,
  onNew,
  onResume,
  onDelete,
  onFork,
  onCompact,
}: SessionsSidebarProps) {
  const [query, setQuery] = useState('')
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null)
  const [busyId, setBusyId] = useState<string | null>(null)
  const [expandedParents, setExpandedParents] = useState<Record<string, boolean>>({})

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return sessions
    return sessions.filter((s) => {
      const selfMatch =
        (s.title || '').toLowerCase().includes(q) ||
        (s.preview || '').toLowerCase().includes(q) ||
        s.id.toLowerCase().includes(q)
      const childMatch = (s.children ?? []).some(
        (c) =>
          (c.title || '').toLowerCase().includes(q) ||
          (c.agent_name || '').toLowerCase().includes(q) ||
          (c.preview || '').toLowerCase().includes(q),
      )
      return selfMatch || childMatch
    })
  }, [sessions, query])

  if (!open) return null

  const handleConfirmDelete = async (id: string) => {
    setBusyId(id)
    try {
      await onDelete(id)
      setConfirmDeleteId(null)
    } finally {
      setBusyId(null)
    }
  }

  const toggleExpand = (id: string) => {
    setExpandedParents((prev) => ({ ...prev, [id]: !prev[id] }))
  }

  const renderDeleteControls = (s: SessionSummary) => {
    const confirming = confirmDeleteId === s.id
    const busy = busyId === s.id
    const disableDelete = busy || (s.active && running)
    return (
      <div className="sidebar-item-actions">
        {confirming ? (
          <>
            <button
              type="button"
              className="sidebar-confirm-del"
              disabled={disableDelete}
              onClick={() => void handleConfirmDelete(s.id)}
              title="Confirm delete"
            >
              <Check size={12} />
            </button>
            <button
              type="button"
              className="sidebar-cancel-del"
              onClick={() => setConfirmDeleteId(null)}
              title="Cancel"
            >
              <X size={12} />
            </button>
          </>
        ) : (
          <button
            type="button"
            className="sidebar-del-btn"
            disabled={disableDelete}
            onClick={(e) => {
              e.stopPropagation()
              setConfirmDeleteId(s.id)
            }}
            title={
              s.active && running
                ? 'Stop the active turn before deleting'
                : 'Delete session'
            }
          >
            <Trash2 size={13} />
          </button>
        )}
      </div>
    )
  }

  return (
    <aside className="sessions-sidebar" aria-label="Chat sessions">
      <div className="sidebar-header">
        <div className="sidebar-title-group">
          <span className="sidebar-title">Sessions</span>
          <span className="pill-count">{sessions.length}</span>
        </div>
        <button
          type="button"
          className="sidebar-new-btn"
          disabled={running}
          onClick={() => void onNew()}
          title="Start a new chat session"
        >
          <Plus size={14} />
          <span>New</span>
        </button>
      </div>

      <div className="sidebar-search">
        <Search size={13} className="sidebar-search-icon" />
        <input
          type="text"
          placeholder="Filter sessions…"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
        {query && (
          <button
            type="button"
            className="sidebar-search-clear"
            onClick={() => setQuery('')}
            title="Clear filter"
          >
            <X size={12} />
          </button>
        )}
      </div>

      <div className="sidebar-list">
        {filtered.length === 0 ? (
          <div className="sidebar-empty">No matching sessions</div>
        ) : (
          filtered.map((s) => {
            const children = s.children ?? []
            const hasChildren = children.length > 0
            const anyChildActive = children.some((c) => c.active)
            const isExpanded =
              Boolean(expandedParents[s.id]) ||
              anyChildActive ||
              Boolean(query.trim())

            return (
              <div key={s.id} className="sidebar-group">
                <div className={`sidebar-item ${s.active ? 'is-active' : ''}`}>
                  <button
                    type="button"
                    className="sidebar-item-main"
                    disabled={running && !s.active}
                    onClick={() => {
                      if (!s.active && !running) {
                        setConfirmDeleteId(null)
                        void onResume(s.id)
                      }
                    }}
                    title={s.title || s.id}
                  >
                    <MessageSquare size={13} className="sidebar-item-icon" />
                    <div className="sidebar-item-text">
                      <div className="sidebar-item-title">
                        {s.title || 'New chat'}
                      </div>
                      <div className="sidebar-item-meta">
                        <span>{formatRelativeTime(s.saved_at)}</span>
                        {hasChildren && (
                          <span
                            role="button"
                            tabIndex={0}
                            className="sidebar-workers-toggle"
                            onClick={(e) => {
                              e.stopPropagation()
                              toggleExpand(s.id)
                            }}
                            onKeyDown={(e) => {
                              if (e.key === 'Enter' || e.key === ' ') {
                                e.preventDefault()
                                e.stopPropagation()
                                toggleExpand(s.id)
                              }
                            }}
                            title="Show or hide worker sessions"
                          >
                            {isExpanded ? (
                              <ChevronDown size={11} />
                            ) : (
                              <ChevronRight size={11} />
                            )}
                            <Bot size={11} />
                            <span>
                              {children.length}{' '}
                              {children.length === 1 ? 'worker' : 'workers'}
                            </span>
                          </span>
                        )}
                      </div>
                    </div>
                  </button>
                  {renderDeleteControls(s)}
                </div>

                {hasChildren && isExpanded && (
                  <div className="sidebar-children">
                    {children.map((child) => (
                      <div
                        key={child.id}
                        className={`sidebar-item sidebar-child-item ${child.active ? 'is-active' : ''}`}
                      >
                        <button
                          type="button"
                          className="sidebar-item-main"
                          disabled={running && !child.active}
                          onClick={() => {
                            if (!child.active && !running) {
                              setConfirmDeleteId(null)
                              void onResume(child.id)
                            }
                          }}
                          title={`${child.agent_name ? child.agent_name + ': ' : ''}${child.title || child.id}`}
                        >
                          <Bot size={12} className="sidebar-item-icon" />
                          <div className="sidebar-item-text">
                            <div className="sidebar-item-title">
                              {child.agent_name && (
                                <span className="sidebar-worker-tag">
                                  {child.agent_name}
                                </span>
                              )}
                              <span>{child.title || 'Worker task'}</span>
                            </div>
                            <div className="sidebar-item-meta">
                              <span>{formatRelativeTime(child.saved_at)}</span>
                            </div>
                          </div>
                        </button>
                        {renderDeleteControls(child)}
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )
          })
        )}
      </div>

      <div className="sidebar-footer">
        <button
          type="button"
          className="sidebar-footer-btn"
          disabled={running || !hasConversation}
          onClick={() => void onFork()}
          title={
            hasConversation
              ? 'Fork current session into a new copy'
              : 'Send at least one message before forking'
          }
        >
          <GitFork size={13} />
          <span>Fork</span>
        </button>
        <button
          type="button"
          className="sidebar-footer-btn"
          disabled={running || !hasConversation}
          onClick={() => void onCompact()}
          title={
            hasConversation
              ? 'Summarize and compact conversation context'
              : 'Send at least one message before compacting'
          }
        >
          <Minimize2 size={13} />
          <span>Compact</span>
        </button>
      </div>
    </aside>
  )
}
