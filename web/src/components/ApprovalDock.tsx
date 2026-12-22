import { useState } from 'react'
import { Check, ShieldAlert, X } from 'lucide-react'
import type { ApprovalPrompt } from '../types'

interface ApprovalDockProps {
  approvals: ApprovalPrompt[]
  onDecide: (id: string, approved: boolean, note?: string) => Promise<void>
}

export function ApprovalDock({ approvals, onDecide }: ApprovalDockProps) {
  const [notes, setNotes] = useState<Record<string, string>>({})
  const [busyId, setBusyId] = useState<string | null>(null)

  if (approvals.length === 0) return null

  const decide = async (id: string, approved: boolean) => {
    setBusyId(id)
    try {
      await onDecide(id, approved, notes[id]?.trim() || undefined)
      setNotes((prev) => {
        const next = { ...prev }
        delete next[id]
        return next
      })
    } finally {
      setBusyId(null)
    }
  }

  return (
    <div className="approval-dock" role="region" aria-label="Command approval requests">
      {approvals.map((item) => {
        const busy = busyId === item.id
        return (
          <div key={item.id} className="approval-card">
            <div className="approval-header">
              <ShieldAlert size={16} className="approval-icon" />
              <span className="approval-title">Permission required</span>
              <span className="approval-hint">Auto-approve is off</span>
            </div>
            <pre className="approval-command">{item.command}</pre>
            <div className="approval-actions">
              <input
                type="text"
                className="approval-note-input"
                placeholder="Optional steering note for the model..."
                value={notes[item.id] ?? ''}
                onChange={(e) =>
                  setNotes((prev) => ({ ...prev, [item.id]: e.target.value }))
                }
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
                    e.preventDefault()
                    void decide(item.id, true)
                  }
                }}
                disabled={busy}
              />
              <button
                type="button"
                className="btn btn-danger"
                onClick={() => void decide(item.id, false)}
                disabled={busy}
              >
                <X size={14} />
                <span>Deny</span>
              </button>
              <button
                type="button"
                className="btn btn-approve"
                onClick={() => void decide(item.id, true)}
                disabled={busy}
              >
                <Check size={14} />
                <span>Approve</span>
              </button>
            </div>
          </div>
        )
      })}
    </div>
  )
}
