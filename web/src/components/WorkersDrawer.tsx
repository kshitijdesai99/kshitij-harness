import { useEffect, useState } from 'react'
import { Bot, RefreshCw, Square, Terminal, X } from 'lucide-react'
import { fetchWorkerLog, stopWorker } from '../api'
import type { WorkerInfo } from '../types'

interface WorkersDrawerProps {
  open: boolean
  workers: WorkerInfo[]
  onClose: () => void
  onError: (msg: string) => void
}

function isLiveState(state: string): boolean {
  return (
    state === 'reserved' ||
    state === 'starting' ||
    state === 'running' ||
    state === 'idle' ||
    state === 'stopping'
  )
}

function isActiveTaskState(state: string): boolean {
  return state === 'reserved' || state === 'starting' || state === 'running'
}

function isCompletedWarm(w: WorkerInfo): boolean {
  return w.state === 'idle' && Boolean(w.conclusion?.trim())
}

export function WorkersDrawer({
  open,
  workers,
  onClose,
  onError,
}: WorkersDrawerProps) {
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [logText, setLogText] = useState<string>('')
  const [loadingLog, setLoadingLog] = useState(false)
  const [stoppingId, setStoppingId] = useState<string | null>(null)

  const selected = workers.find((w) => w.id === selectedId) ?? null

  useEffect(() => {
    if (!open || !selectedId) return
    let active = true
    const load = async () => {
      setLoadingLog(true)
      try {
        const text = await fetchWorkerLog(selectedId)
        if (active) setLogText(text)
      } catch {
        if (active) setLogText('')
      } finally {
        if (active) setLoadingLog(false)
      }
    }
    void load()
    const timer = window.setInterval(() => {
      if (selected && isLiveState(selected.state)) {
        void load()
      }
    }, 1500)
    return () => {
      active = false
      window.clearInterval(timer)
    }
  }, [open, selectedId, selected?.state])

  if (!open) return null

  const nonRootWorkers = workers.filter((w) => w.parent_id)
  const rootWorker = workers.find((w) => !w.parent_id)

  const handleStop = async (w: WorkerInfo) => {
    setStoppingId(w.id)
    try {
      await stopWorker(w.id, w.address, 'subtree')
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err))
    } finally {
      setStoppingId(null)
    }
  }

  return (
    <aside className="workers-drawer" aria-label="Headless agent ecosystem">
      <div className="drawer-header">
        <div className="drawer-title-group">
          <Bot size={16} />
          <h2>Headless Workers</h2>
          <span className="pill-count">{nonRootWorkers.length}</span>
        </div>
        <button type="button" className="icon-btn" onClick={onClose} title="Close">
          <X size={16} />
        </button>
      </div>

      <div className="drawer-body">
        {rootWorker && (
          <div className="worker-root-summary">
            <span className={`status-dot dot-${rootWorker.state}`} />
            <span className="worker-name">{rootWorker.address}</span>
            <span className="worker-badge">{rootWorker.role}</span>
            <span className="worker-state-label">{rootWorker.state}</span>
          </div>
        )}

        {nonRootWorkers.length === 0 ? (
          <div className="drawer-empty">
            <Bot size={28} />
            <p>No spawned workers yet.</p>
            <span>
              When kh delegates work, headless workers appear here automatically
              without requiring tmux.
            </span>
          </div>
        ) : (
          <div className="worker-list">
            {nonRootWorkers.map((w) => {
              const completedWarm = isCompletedWarm(w)
              const activeTask = isActiveTaskState(w.state)
              const canRetire = w.state === 'idle'
              const dotClass = completedWarm ? 'dot-completed' : `dot-${w.state}`
              const stateLabel = completedWarm ? 'completed · warm' : w.state
              const active = selectedId === w.id
              return (
                <div
                  key={w.id}
                  className={`worker-card ${active ? 'is-selected' : ''}`}
                >
                  <div className="worker-card-top">
                    <button
                      type="button"
                      className="worker-select-btn"
                      onClick={() => setSelectedId(active ? null : w.id)}
                    >
                      <span className={`status-dot ${dotClass}`} />
                      <span className="worker-name">{w.name}</span>
                      <span className="worker-badge">{w.role}</span>
                      <span
                        className={`worker-state-label${completedWarm ? ' is-completed-warm' : ''}`}
                      >
                        {stateLabel}
                      </span>
                    </button>
                    {activeTask ? (
                      <button
                        type="button"
                        className="mini-danger-btn"
                        disabled={stoppingId === w.id}
                        onClick={() => void handleStop(w)}
                        title="Stop worker"
                      >
                        <Square size={11} />
                        <span>Stop</span>
                      </button>
                    ) : canRetire ? (
                      <button
                        type="button"
                        className="mini-secondary-btn"
                        disabled={stoppingId === w.id}
                        onClick={() => void handleStop(w)}
                        title="Retire warm worker"
                      >
                        <X size={11} />
                        <span>Retire</span>
                      </button>
                    ) : null}
                  </div>
                  {w.task_summary && (
                    <div className="worker-task">{w.task_summary}</div>
                  )}
                  {w.conclusion && (
                    <div className="worker-conclusion">{w.conclusion}</div>
                  )}
                  {w.has_log && (
                    <div className="worker-card-footer">
                      <button
                        type="button"
                        className="text-link-btn"
                        onClick={() => setSelectedId(active ? null : w.id)}
                      >
                        <Terminal size={12} />
                        <span>{active ? 'Hide log' : 'Inspect log'}</span>
                      </button>
                    </div>
                  )}
                </div>
              )
            })}
          </div>
        )}

        {selected && (
          <div className="worker-log-panel">
            <div className="worker-log-header">
              <span>Log: {selected.name}</span>
              <button
                type="button"
                className="icon-btn-sm"
                onClick={async () => {
                  setLoadingLog(true)
                  try {
                    setLogText(await fetchWorkerLog(selected.id))
                  } catch {
                    setLogText('')
                  } finally {
                    setLoadingLog(false)
                  }
                }}
                title="Refresh log"
              >
                <RefreshCw size={13} className={loadingLog ? 'spin' : ''} />
              </button>
            </div>
            <pre className="worker-log-pre">
              {logText || (loadingLog ? 'Loading worker output...' : '(no log output yet)')}
            </pre>
          </div>
        )}
      </div>
    </aside>
  )
}
