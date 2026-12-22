import { useEffect, useRef, useState } from 'react'
import { ChevronDown, GitFork, History, Minimize2, Plus } from 'lucide-react'
import { listSessions } from '../api'
import type { SessionSummary } from '../types'

interface SessionPopoverProps {
  sessionId: string
  running: boolean
  onNew: () => Promise<void>
  onFork: () => Promise<void>
  onCompact: () => Promise<void>
  onResume: (id: string) => Promise<void>
}

function formatTime(iso: string): string {
  try {
    const d = new Date(iso)
    return d.toLocaleString(undefined, {
      month: 'short',
      day: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    })
  } catch {
    return iso
  }
}

export function SessionPopover({
  sessionId,
  running,
  onNew,
  onFork,
  onCompact,
  onResume,
}: SessionPopoverProps) {
  const [open, setOpen] = useState(false)
  const [sessions, setSessions] = useState<SessionSummary[]>([])
  const [loading, setLoading] = useState(false)
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    let active = true
    setLoading(true)
    listSessions()
      .then((list) => {
        if (active) setSessions(list)
      })
      .catch(() => {})
      .finally(() => {
        if (active) setLoading(false)
      })
    const onOutside = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) {
        setOpen(false)
      }
    }
    document.addEventListener('mousedown', onOutside)
    return () => {
      active = false
      document.removeEventListener('mousedown', onOutside)
    }
  }, [open])

  const shortId = sessionId ? sessionId.slice(0, 15) : 'session'

  return (
    <div className="popover-anchor" ref={ref}>
      <button
        type="button"
        className="topbar-pill"
        onClick={() => setOpen((v) => !v)}
        title={`Session ${sessionId}`}
      >
        <History size={14} />
        <span className="mono-sm">{shortId}</span>
        <ChevronDown size={13} />
      </button>

      {open && (
        <div className="popover-panel session-popover">
          <div className="popover-actions">
            <button
              type="button"
              className="popover-action-btn"
              disabled={running}
              onClick={async () => {
                setOpen(false)
                await onNew()
              }}
            >
              <Plus size={14} />
              <span>New</span>
            </button>
            <button
              type="button"
              className="popover-action-btn"
              disabled={running}
              onClick={async () => {
                setOpen(false)
                await onFork()
              }}
            >
              <GitFork size={14} />
              <span>Fork</span>
            </button>
            <button
              type="button"
              className="popover-action-btn"
              disabled={running}
              onClick={async () => {
                setOpen(false)
                await onCompact()
              }}
            >
              <Minimize2 size={14} />
              <span>Compact</span>
            </button>
          </div>

          <div className="popover-divider" />
          <div className="popover-section-title">Saved sessions in workspace</div>
          <div className="session-list">
            {loading && <div className="popover-empty">Loading sessions...</div>}
            {!loading && sessions.length === 0 && (
              <div className="popover-empty">No saved sessions yet</div>
            )}
            {!loading &&
              sessions.map((s) => (
                <button
                  key={s.id}
                  type="button"
                  className={`session-row ${s.active ? 'is-active' : ''}`}
                  disabled={running || s.active}
                  onClick={async () => {
                    setOpen(false)
                    await onResume(s.id)
                  }}
                >
                  <div className="session-row-top">
                    <span className="mono-sm">{s.id.slice(0, 15)}</span>
                    <span className="session-time">{formatTime(s.saved_at)}</span>
                  </div>
                  <div className="session-preview">{s.preview}</div>
                </button>
              ))}
          </div>
        </div>
      )}
    </div>
  )
}
