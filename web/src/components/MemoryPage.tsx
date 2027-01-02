import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  Brain,
  Check,
  Database,
  Flame,
  Globe,
  GraduationCap,
  Plus,
  RefreshCw,
  Search,
  SlidersHorizontal,
  Trash2,
  X,
} from 'lucide-react'
import {
  addMemoryNote,
  fetchConfig,
  fetchMemory,
  forgetMemoryNote,
  saveConfig,
  setMemoryImportance,
} from '../api'
import { tokenizeMemoryTrace } from '../memoryTrace'
import type { MemoryNoteView, MemoryOverviewPayload } from '../types'
import type { SettingsSection } from './SettingsPage'

interface MemoryPageProps {
  onOpenSettings: (section: SettingsSection) => void
  onError: (msg: string) => void
}

const KINDS = ['', 'instruction', 'gotcha', 'fact', 'decision', 'summary', 'reference']

export function canToggleImportance(kind: string): boolean {
  return kind !== 'summary' && kind !== 'reference'
}

function fmtDate(iso: string): string {
  try {
    return new Date(iso).toLocaleString(undefined, {
      month: 'short',
      day: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    })
  } catch {
    return iso
  }
}

export function MemoryPage({ onOpenSettings, onError }: MemoryPageProps) {
  const [data, setData] = useState<MemoryOverviewPayload | null>(null)
  const [scope, setScope] = useState<'repo' | 'global'>('repo')
  const [kind, setKind] = useState('')
  const [query, setQuery] = useState('')
  const [loading, setLoading] = useState(true)
  const [toggling, setToggling] = useState(false)

  const [showAdd, setShowAdd] = useState(false)
  const [newScope, setNewScope] = useState<'repo' | 'global'>('repo')
  const [newKind, setNewKind] = useState('instruction')
  const [newKey, setNewKey] = useState('')
  const [newText, setNewText] = useState('')
  const [newImportance, setNewImportance] = useState<'normal' | 'critical'>('normal')
  const [submitting, setSubmitting] = useState(false)
  const [confirmForgetKey, setConfirmForgetKey] = useState<string | null>(null)
  const [notesById, setNotesById] = useState<Record<number, MemoryNoteView>>({})
  const [pendingJumpId, setPendingJumpId] = useState<number | null>(null)
  const [highlightedId, setHighlightedId] = useState<number | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const [res, repoAll, globalAll] = await Promise.all([
        fetchMemory({ scope, kind, q: query }),
        scope === 'repo' && !kind && !query
          ? Promise.resolve(null)
          : fetchMemory({ scope: 'repo', kind: '', q: '' }).catch(() => null),
        scope === 'global' && !kind && !query
          ? Promise.resolve(null)
          : fetchMemory({ scope: 'global', kind: '', q: '' }).catch(() => null),
      ])
      setData(res)
      const nextIndex: Record<number, MemoryNoteView> = {}
      const repoList =
        repoAll?.notes ?? (scope === 'repo' && !kind && !query ? res.notes : [])
      const globalList =
        globalAll?.notes ?? (scope === 'global' && !kind && !query ? res.notes : [])
      for (const n of repoList) nextIndex[n.id] = n
      for (const n of globalList) nextIndex[n.id] = n
      for (const n of res.notes) nextIndex[n.id] = n
      setNotesById(nextIndex)
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err))
    } finally {
      setLoading(false)
    }
  }, [scope, kind, query, onError])

  useEffect(() => {
    const t = window.setTimeout(() => void load(), query ? 180 : 0)
    return () => window.clearTimeout(t)
  }, [load, query])

  useEffect(() => {
    if (highlightedId === null) return
    const t = window.setTimeout(() => setHighlightedId(null), 2200)
    return () => window.clearTimeout(t)
  }, [highlightedId])

  useEffect(() => {
    if (pendingJumpId === null || !data?.notes.some((n) => n.id === pendingJumpId)) {
      return
    }
    const el = document.getElementById(`memory-note-${pendingJumpId}`)
    if (el) {
      el.scrollIntoView({ behavior: 'smooth', block: 'center' })
      setHighlightedId(pendingJumpId)
      setPendingJumpId(null)
    }
  }, [data, pendingJumpId])

  const traceTokens = useMemo(
    () => tokenizeMemoryTrace(data?.last_diagnostic ?? ''),
    [data?.last_diagnostic],
  )

  const handleJumpToNote = (id: number) => {
    if (data?.notes.some((n) => n.id === id)) {
      const el = document.getElementById(`memory-note-${id}`)
      if (el) {
        el.scrollIntoView({ behavior: 'smooth', block: 'center' })
        setHighlightedId(id)
        return
      }
    }
    const target = notesById[id]
    if (!target) return
    const targetScope: 'repo' | 'global' = target.repo === 'global' ? 'global' : 'repo'
    setPendingJumpId(id)
    if (scope !== targetScope) {
      setScope(targetScope)
    }
    if (kind !== '' && kind !== target.kind) {
      setKind('')
    }
    if (query !== '') {
      setQuery('')
    }
  }

  const toggleHybrid = async () => {
    if (!data) return
    setToggling(true)
    try {
      const cfgPayload = await fetchConfig()
      await saveConfig({
        ...cfgPayload.config,
        memory_hybrid: !data.hybrid_configured,
      })
      await load()
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err))
    } finally {
      setToggling(false)
    }
  }

  const toggleLearning = async () => {
    if (!data) return
    setToggling(true)
    try {
      const cfgPayload = await fetchConfig()
      const nextModel = data.learning_enabled ? 'off' : ''
      await saveConfig({
        ...cfgPayload.config,
        memory_model: nextModel,
      })
      await load()
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err))
    } finally {
      setToggling(false)
    }
  }

  const handleAdd = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!newKey.trim() || !newText.trim()) return
    setSubmitting(true)
    try {
      await addMemoryNote({
        scope: newScope,
        kind: newKind,
        key: newKey.trim(),
        text: newText.trim(),
        importance: newImportance,
      })
      setNewKey('')
      setNewText('')
      setShowAdd(false)
      setScope(newScope)
      await load()
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err))
    } finally {
      setSubmitting(false)
    }
  }

  const handleForget = async (note: MemoryNoteView) => {
    try {
      await forgetMemoryNote(note.repo, note.key)
      setConfirmForgetKey(null)
      await load()
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err))
    }
  }

  const handleToggleImportance = async (note: MemoryNoteView) => {
    if (!canToggleImportance(note.kind)) return
    const next = note.importance === 'critical' ? 'normal' : 'critical'
    try {
      await setMemoryImportance(note.id, next)
      await load()
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err))
    }
  }

  return (
    <div className="page-shell">
      <div className="memory-page">
        <div className="memory-header">
          <div>
            <h1>Memory &amp; Learning</h1>
            <p className="card-desc">
              Durable SQLite knowledge store ({data?.db_path || '~/.kh/memory.db'}),
              recall pipeline, and selective background learning.
            </p>
          </div>
          <div className="memory-header-actions">
            <button
              type="button"
              className="secondary-btn"
              onClick={() => onOpenSettings('memory')}
            >
              <SlidersHorizontal size={14} />
              <span>Configure Budgets</span>
            </button>
            <button
              type="button"
              className="primary-btn"
              onClick={() => setShowAdd((v) => !v)}
            >
              <Plus size={14} />
              <span>Remember Note</span>
            </button>
          </div>
        </div>

        {/* Status Cards */}
        <div className="memory-stats-grid">
          <div className="stat-card">
            <div className="stat-card-top">
              <span className="stat-label">
                <Brain size={14} /> Retrieval Pipeline
              </span>
              <button
                type="button"
                className={`mini-toggle ${data?.hybrid_configured ? 'is-on' : ''}`}
                disabled={toggling}
                onClick={() => void toggleHybrid()}
              >
                {data?.hybrid_configured ? 'Hybrid ON' : 'Keyword Only'}
              </button>
            </div>
            <div className="stat-value">
              {data?.hybrid_active
                ? 'Semantic + Keyword + Rerank'
                : 'Keyword Recall'}
            </div>
            <div className="stat-sub">
              Top {data?.memory_max_notes ?? 5} notes · Summary max{' '}
              {data?.summary_max_tokens ?? 2500} tokens · Last recalled:{' '}
              {data?.last_recalled_bytes ?? 0} bytes
            </div>
          </div>

          <div className="stat-card">
            <div className="stat-card-top">
              <span className="stat-label">
                <GraduationCap size={14} /> Background Learning
              </span>
              <button
                type="button"
                className={`mini-toggle ${data?.learning_enabled ? 'is-on' : ''}`}
                disabled={toggling}
                onClick={() => void toggleLearning()}
              >
                {data?.learning_enabled ? 'Learning ON' : 'Learning OFF'}
              </button>
            </div>
            <div className="stat-value">
              {data?.learning_enabled
                ? data.learning_model || 'Active chat model'
                : 'Disabled (opt-in)'}
            </div>
            <div className="stat-sub">
              <button
                type="button"
                className="text-link-btn"
                onClick={() => onOpenSettings('learning')}
              >
                Change learning model →
              </button>
            </div>
          </div>

          <div className="stat-card">
            <div className="stat-card-top">
              <span className="stat-label">
                <Database size={14} /> Stored Notes
              </span>
              <button
                type="button"
                className="icon-btn-sm"
                onClick={() => void load()}
                title="Refresh memory"
              >
                <RefreshCw size={12} className={loading ? 'spin' : ''} />
              </button>
            </div>
            <div className="stat-value">
              {(data?.repo_count ?? 0) + (data?.global_count ?? 0)} active
            </div>
            <div className="stat-sub">
              {data?.repo_count ?? 0} in this repo · {data?.global_count ?? 0} global
            </div>
          </div>
        </div>

        {data?.last_diagnostic && (
          <div className="diagnostic-banner">
            <strong>Last recall trace:</strong>{' '}
            <span>
              {traceTokens.map((tok, idx) => {
                if (tok.type === 'text') {
                  return <span key={idx}>{tok.text}</span>
                }
                const target = notesById[tok.id]
                const tooltip = target
                  ? `#${target.id} · ${target.key} (${target.kind})`
                  : `#${tok.id} (not in active notes)`
                return (
                  <button
                    key={idx}
                    type="button"
                    className="trace-note-link"
                    title={tooltip}
                    disabled={!target}
                    onClick={() => handleJumpToNote(tok.id)}
                  >
                    {tok.text}
                  </button>
                )
              })}
            </span>
          </div>
        )}

        {showAdd && (
          <form className="settings-card add-memory-form" onSubmit={(e) => void handleAdd(e)}>
            <div className="field-label-row">
              <h3>Add Durable Memory Note</h3>
              <button
                type="button"
                className="icon-btn-sm"
                onClick={() => setShowAdd(false)}
              >
                <X size={14} />
              </button>
            </div>
            <div className="form-grid-3">
              <label className="form-field">
                <span>Scope</span>
                <select
                  value={newScope}
                  onChange={(e) => setNewScope(e.target.value as 'repo' | 'global')}
                >
                  <option value="repo">This repository</option>
                  <option value="global">Global (all repos)</option>
                </select>
              </label>
              <label className="form-field">
                <span>Kind</span>
                <select value={newKind} onChange={(e) => setNewKind(e.target.value)}>
                  <option value="instruction">instruction</option>
                  <option value="gotcha">gotcha</option>
                  <option value="fact">fact</option>
                  <option value="decision">decision</option>
                </select>
              </label>
              <label className="form-field">
                <span>Importance</span>
                <select
                  value={newImportance}
                  onChange={(e) =>
                    setNewImportance(e.target.value as 'normal' | 'critical')
                  }
                >
                  <option value="normal">normal</option>
                  <option value="critical">critical (always prioritized)</option>
                </select>
              </label>
            </div>
            <label className="form-field">
              <span>Topic Key</span>
              <input
                type="text"
                placeholder="e.g. test-runner-convention"
                value={newKey}
                onChange={(e) => setNewKey(e.target.value)}
                required
              />
            </label>
            <label className="form-field">
              <span>Note Text</span>
              <textarea
                rows={3}
                placeholder="Concise rule, gotcha, or decision (max 800 chars)…"
                value={newText}
                onChange={(e) => setNewText(e.target.value)}
                required
              />
            </label>
            <div className="form-actions-end">
              <button
                type="button"
                className="secondary-btn"
                onClick={() => setShowAdd(false)}
              >
                Cancel
              </button>
              <button type="submit" className="primary-btn" disabled={submitting}>
                <Check size={14} />
                <span>{submitting ? 'Saving…' : 'Save Note'}</span>
              </button>
            </div>
          </form>
        )}

        {/* Filter Bar */}
        <div className="memory-toolbar">
          <div className="provider-tabs">
            <button
              type="button"
              className={`provider-tab ${scope === 'repo' ? 'is-active' : ''}`}
              onClick={() => setScope('repo')}
            >
              <Database size={13} />
              <span>This Repo</span>
              <span className="provider-tab-count">{data?.repo_count ?? 0}</span>
            </button>
            <button
              type="button"
              className={`provider-tab ${scope === 'global' ? 'is-active' : ''}`}
              onClick={() => setScope('global')}
            >
              <Globe size={13} />
              <span>Global</span>
              <span className="provider-tab-count">{data?.global_count ?? 0}</span>
            </button>
          </div>

          <div className="kind-pills">
            {KINDS.map((k) => (
              <button
                key={k || 'all'}
                type="button"
                className={`kind-pill ${kind === k ? 'is-active' : ''}`}
                onClick={() => setKind(k)}
              >
                {k || 'all'}
              </button>
            ))}
          </div>

          <div className="memory-search">
            <Search size={13} className="sidebar-search-icon" />
            <input
              type="text"
              placeholder="Search memory notes…"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
          </div>
        </div>

        {/* Notes Grid */}
        <div className="memory-notes-list">
          {loading && !data ? (
            <div className="popover-empty">Loading memory notes…</div>
          ) : (data?.notes.length ?? 0) === 0 ? (
            <div className="memory-empty-state">
              <Brain size={28} />
              <p>No memory notes in this view yet.</p>
              <span>
                Click <strong>Remember Note</strong> above to save durable instructions,
                gotchas, facts, or decisions, or enable Background Learning to extract them
                automatically.
              </span>
            </div>
          ) : (
            data?.notes.map((n) => {
              const forgetId = `${n.repo}:${n.key}`
              const confirming = confirmForgetKey === forgetId
              return (
                <article
                  key={n.id}
                  id={`memory-note-${n.id}`}
                  className={`memory-note-card ${highlightedId === n.id ? 'memory-note-highlight' : ''}`}
                >
                  <div className="memory-note-top">
                    <span className="memory-note-id">#{n.id}</span>
                    <span className="memory-note-key">{n.key}</span>
                    <span className="worker-badge">{n.kind}</span>
                    <span className="worker-badge">{n.source}</span>
                    {canToggleImportance(n.kind) && (
                      <button
                        type="button"
                        className={`importance-pill ${n.importance === 'critical' ? 'is-critical' : ''}`}
                        onClick={() => void handleToggleImportance(n)}
                        title="Toggle critical importance"
                      >
                        <Flame size={11} />
                        <span>{n.importance === 'critical' ? 'critical' : 'normal'}</span>
                      </button>
                    )}
                    <span className="memory-note-date">{fmtDate(n.created_at)}</span>
                    <div className="memory-note-actions">
                      {confirming ? (
                        <>
                          <button
                            type="button"
                            className="sidebar-confirm-del"
                            onClick={() => void handleForget(n)}
                            title="Confirm forget"
                          >
                            <Check size={12} />
                          </button>
                          <button
                            type="button"
                            className="sidebar-cancel-del"
                            onClick={() => setConfirmForgetKey(null)}
                            title="Cancel"
                          >
                            <X size={12} />
                          </button>
                        </>
                      ) : (
                        <button
                          type="button"
                          className="icon-btn-sm"
                          onClick={() => setConfirmForgetKey(forgetId)}
                          title="Forget note"
                        >
                          <Trash2 size={12} />
                        </button>
                      )}
                    </div>
                  </div>
                  <div className="memory-note-body">{n.text}</div>
                  {n.context_summary && (
                    <div className="memory-note-context">
                      Context: {n.context_summary}
                    </div>
                  )}
                </article>
              )
            })
          )}
        </div>
      </div>
    </div>
  )
}
