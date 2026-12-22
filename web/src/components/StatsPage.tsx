import { useCallback, useEffect, useState } from 'react'
import {
  Activity,
  AlertTriangle,
  Bot,
  Brain,
  Cpu,
  Plug,
  RefreshCw,
  Terminal,
} from 'lucide-react'
import { fetchDiagnostics } from '../api'
import type { DiagnosticsPayload } from '../types'

function fmtTokens(n: number): string {
  if (n < 1000) return String(n)
  return `${(n / 1000).toFixed(1)}k`
}

function fmtSecs(ms: number): string {
  if (!ms) return '—'
  return `${(ms / 1000).toFixed(1)}s`
}

export function StatsPage({ onError }: { onError: (msg: string) => void }) {
  const [data, setData] = useState<DiagnosticsPayload | null>(null)
  const [loading, setLoading] = useState(true)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      setData(await fetchDiagnostics())
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err))
    } finally {
      setLoading(false)
    }
  }, [onError])

  useEffect(() => {
    void load()
  }, [load])

  const stats = data?.last_stats
  const ctxPct =
    stats && stats.window_tokens > 0
      ? Math.min(100, Math.round((stats.context_tokens / stats.window_tokens) * 100))
      : null

  return (
    <div className="page-shell">
      <div className="memory-page">
        <div className="memory-header">
          <div>
            <h1>Stats &amp; Diagnostics</h1>
            <p className="card-desc">
              Runtime context bootstrap, turn metrics, project configuration, MCP
              connectors, and memory recall diagnostics.
            </p>
          </div>
          <button
            type="button"
            className="secondary-btn"
            onClick={() => void load()}
            disabled={loading}
          >
            <RefreshCw size={14} className={loading ? 'spin' : ''} />
            <span>Refresh</span>
          </button>
        </div>

        {!data ? (
          <div className="page-loading">Loading diagnostics…</div>
        ) : (
          <>
            {/* Top Metrics Grid */}
            <div className="memory-stats-grid">
              <div className="stat-card">
                <div className="stat-card-top">
                  <span className="stat-label">
                    <Cpu size={14} /> Active Session
                  </span>
                  <span className="worker-badge">{data.provider}</span>
                </div>
                <div className="stat-value">{data.model}</div>
                <div className="stat-sub">
                  Effort: {data.effort || 'default'} · Session {data.session_id.slice(0, 15)}
                </div>
              </div>

              <div className="stat-card">
                <div className="stat-card-top">
                  <span className="stat-label">
                    <Activity size={14} /> Last Turn
                  </span>
                  {ctxPct !== null && <span className="worker-badge">{ctxPct}% ctx</span>}
                </div>
                <div className="stat-value">
                  {stats
                    ? `${fmtTokens(stats.in_tokens)} in / ${fmtTokens(stats.out_tokens)} out`
                    : 'No turns yet'}
                </div>
                <div className="stat-sub">
                  {stats
                    ? `TTFT ${fmtSecs(stats.ttft_ms)} · Total ${fmtSecs(stats.elapsed_ms)} · Cached ${fmtTokens(stats.cached_tokens)}`
                    : 'Send a message in Chat to record turn telemetry'}
                </div>
              </div>

              <div className="stat-card">
                <div className="stat-card-top">
                  <span className="stat-label">
                    <Bot size={14} /> Ecosystem &amp; Memory
                  </span>
                </div>
                <div className="stat-value">
                  {data.workers_live} live / {data.workers_total} total agents
                </div>
                <div className="stat-sub">
                  Memory budget: {data.memory_budget_bytes} B · Last recall:{' '}
                  {data.last_memory_bytes} B
                </div>
              </div>
            </div>

            {/* Bootstrap & Context Awareness */}
            <section className="settings-card">
              <div className="field-label-row">
                <h2>Context &amp; Tool Bootstrap</h2>
                <Terminal size={15} className="muted" />
              </div>
              {data.bootstrap_awareness && (
                <div className="diagnostic-banner">{data.bootstrap_awareness}</div>
              )}
              {data.bootstrap_warning && (
                <div className="error-card">
                  <AlertTriangle size={15} />
                  <span>{data.bootstrap_warning}</span>
                </div>
              )}
              {data.bootstrap_summary && (
                <pre className="raw-json-pre">{data.bootstrap_summary.trim()}</pre>
              )}
            </section>

            {/* Project Config & Skills */}
            <section className="settings-card">
              <h2>Project Configuration</h2>
              <div className="stat-sub mono-xs">{data.cwd}</div>
              {data.project_summary ? (
                <div className="diagnostic-banner">{data.project_summary}</div>
              ) : (
                <div className="muted">No project configuration discovered in this folder.</div>
              )}
              {data.project_commands && data.project_commands.length > 0 && (
                <div className="form-field">
                  <span>Project Commands / Skills</span>
                  <div className="chip-editor">
                    {data.project_commands.map((c) => (
                      <span key={c} className="cmd-chip">
                        <code>{c}</code>
                      </span>
                    ))}
                  </div>
                </div>
              )}
              {data.project_warnings && data.project_warnings.length > 0 && (
                <div className="form-field">
                  <span>Warnings</span>
                  {data.project_warnings.map((w, i) => (
                    <div key={i} className="inline-pill pill-warning">
                      <AlertTriangle size={13} />
                      <span>{w}</span>
                    </div>
                  ))}
                </div>
              )}
            </section>

            {/* Memory Recall Trace */}
            <section className="settings-card">
              <div className="field-label-row">
                <h2>Last Memory Recall Trace</h2>
                <Brain size={15} className="muted" />
              </div>
              {data.last_memory_trace ? (
                <pre className="raw-json-pre">{data.last_memory_trace}</pre>
              ) : (
                <div className="muted">No memory retrieval recorded in this session yet.</div>
              )}
            </section>

            {/* MCP Connectors */}
            <section className="settings-card">
              <div className="field-label-row">
                <h2>MCP Connectors</h2>
                <Plug size={15} className="muted" />
              </div>
              {data.connectors.length === 0 ? (
                <div className="muted">No MCP servers configured for this workspace.</div>
              ) : (
                <div className="memory-notes-list">
                  {data.connectors.map((c) => (
                    <div key={c.name} className="memory-note-card">
                      <div className="memory-note-top">
                        <span className="memory-note-key">{c.name}</span>
                        <span className="worker-badge">{c.status}</span>
                        {c.tools && c.tools.length > 0 && (
                          <span className="stat-sub">{c.tools.length} tools</span>
                        )}
                      </div>
                      {c.error && <div className="tool-pre-error">{c.error}</div>}
                    </div>
                  ))}
                </div>
              )}
            </section>
          </>
        )}
      </div>
    </div>
  )
}
