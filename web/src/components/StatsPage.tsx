import { useCallback, useEffect, useRef, useState } from 'react'
import {
  Activity,
  AlertTriangle,
  Bot,
  Brain,
  ChevronRight,
  Cpu,
  Database,
  FolderGit2,
  Layers,
  Plug,
  RefreshCw,
  Server,
  Terminal,
  Wrench,
} from 'lucide-react'
import { fetchDiagnostics } from '../api'
import type { DiagnosticsPayload, TurnStatSummary, TurnStats } from '../types'

interface StatsPageProps {
  onError: (msg: string) => void
  liveVersion?: number
  connected?: boolean
}

function fmtTokens(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return '0'
  if (n < 1000) return String(Math.round(n))
  if (n < 1_000_000) return `${(n / 1000).toFixed(1)}k`
  return `${(n / 1_000_000).toFixed(2)}M`
}

function fmtBytes(b: number): string {
  if (!Number.isFinite(b) || b <= 0) return '0 B'
  if (b < 1024) return `${Math.round(b)} B`
  if (b < 1024 * 1024) return `${(b / 1024).toFixed(1)} KB`
  return `${(b / (1024 * 1024)).toFixed(2)} MB`
}

function fmtCharsAndTokens(chars: number): string {
  if (!Number.isFinite(chars) || chars <= 0) return '0 chars (~0 tok)'
  const estTok = Math.round(chars / 4)
  return `${chars.toLocaleString()} chars (~${fmtTokens(estTok)} tok)`
}

function fmtMs(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return '-'
  if (ms < 1000) return `${Math.round(ms)}ms`
  return `${(ms / 1000).toFixed(1)}s`
}

function fmtPct(num: number, den: number): number | null {
  if (!Number.isFinite(num) || !Number.isFinite(den) || den <= 0) return null
  return Math.min(100, Math.max(0, Math.round((num / den) * 100)))
}

function fmtTime(iso: string): string {
  if (!iso) return '-'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '-'
  return d.toLocaleTimeString([], {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })
}

function sortedEntries(map?: Record<string, number>): Array<[string, number]> {
  if (!map) return []
  return Object.entries(map).sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
}

function statusTone(status: string): 'ok' | 'warn' | 'err' | 'muted' {
  const s = status.toLowerCase()
  if (
    s === 'connected' ||
    s === 'ready' ||
    s === 'ok' ||
    s === 'running' ||
    s === 'idle' ||
    s === 'completed'
  ) {
    return 'ok'
  }
  if (s === 'starting' || s === 'reserved' || s === 'degraded' || s === 'stopping') {
    return 'warn'
  }
  if (s === 'error' || s === 'failed' || s === 'disconnected' || s === 'cancelled') {
    return 'err'
  }
  return 'muted'
}

export function StatsPage({
  onError,
  liveVersion = 0,
  connected = false,
}: StatsPageProps) {
  const [data, setData] = useState<DiagnosticsPayload | null>(null)
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const hasLoadedRef = useRef(false)

  const load = useCallback(
    async (background = false) => {
      if (background && hasLoadedRef.current) {
        setRefreshing(true)
      } else {
        setLoading(true)
      }
      try {
        const next = await fetchDiagnostics()
        hasLoadedRef.current = true
        setData(next)
      } catch (err) {
        onError(err instanceof Error ? err.message : String(err))
      } finally {
        setLoading(false)
        setRefreshing(false)
      }
    },
    [onError],
  )

  useEffect(() => {
    void load(false)
  }, [load])

  useEffect(() => {
    if (liveVersion <= 0 || !hasLoadedRef.current) return
    const timer = window.setTimeout(() => {
      void load(true)
    }, 400)
    return () => window.clearTimeout(timer)
  }, [liveVersion, load])

  const recentTurns = data?.session_stats?.recent_turns ?? []
  const latestPersisted: TurnStatSummary | undefined =
    recentTurns.length > 0 ? recentTurns[recentTurns.length - 1] : undefined
  const activeLastTurn: TurnStats | TurnStatSummary | undefined =
    data?.last_stats ?? latestPersisted
  const isPersistedFallback = !data?.last_stats && Boolean(latestPersisted)

  const lastUncached = activeLastTurn
    ? Math.max(0, activeLastTurn.in_tokens - activeLastTurn.cached_tokens)
    : 0
  const lastCachePct = activeLastTurn
    ? fmtPct(activeLastTurn.cached_tokens, activeLastTurn.in_tokens)
    : null
  const lastCtxPct = activeLastTurn
    ? fmtPct(activeLastTurn.context_tokens, activeLastTurn.window_tokens)
    : null

  const sessionStats = data?.session_stats
  const sessionUncached = sessionStats
    ? Math.max(0, sessionStats.in_tokens - sessionStats.cached_tokens)
    : 0
  const sessionCachePct = sessionStats
    ? fmtPct(sessionStats.cached_tokens, sessionStats.in_tokens)
    : null

  const ws = data?.workspace_stats
  const wsSuccessPct = ws ? fmtPct(ws.attempts_completed, ws.attempts_total) : null
  const wsCachePct = ws ? fmtPct(ws.total_cached_tokens, ws.total_in_tokens) : null
  const wsTotalTokens = ws
    ? ws.total_in_tokens + ws.total_out_tokens + ws.total_think_tokens
    : 0

  const mem = data?.memory_stats
  const hybrid = data?.hybrid_status
  const learner = data?.learner_stats
  const recall = data?.recall_stats
  const bs = data?.bootstrap_stats
  const eco = data?.ecosystem_stats

  const vecPct = mem
    ? fmtPct(mem.vectors_current_model, mem.vector_eligible_notes)
    : null

  const hybridBadge = (() => {
    if (!hybrid) return { label: 'Offline', tone: 'muted' as const }
    if (hybrid.ready && hybrid.revision_match) {
      return { label: 'Ready', tone: 'ok' as const }
    }
    if (hybrid.ready && !hybrid.revision_match) {
      return { label: 'Revision mismatch', tone: 'warn' as const }
    }
    return { label: 'Offline', tone: 'err' as const }
  })()

  const toolBoard = ws?.tool_leaderboard ?? []
  const maxToolCalls = toolBoard.reduce((acc, t) => Math.max(acc, t.calls), 0)

  const ecoPct = eco ? fmtPct(eco.live, eco.max_agents) : null

  const bsSegments = bs && bs.total_bytes > 0
    ? [
        { key: 'core', label: 'Core', bytes: bs.core_bytes, cls: 'seg-core' },
        { key: 'runtime', label: 'Runtime', bytes: bs.runtime_bytes, cls: 'seg-runtime' },
        { key: 'project', label: 'Project', bytes: bs.project_bytes, cls: 'seg-project' },
        {
          key: 'tools',
          label: 'Tool metadata',
          bytes: bs.tool_metadata_bytes,
          cls: 'seg-tools',
        },
      ]
    : []

  const reversedTurns = [...recentTurns].reverse()

  return (
    <div className="page-shell">
      <div className="stats-page">
        <div className="memory-header">
          <div>
            <h1>Stats &amp; Diagnostics</h1>
            <p className="card-desc">
              Live telemetry for turn usage, workspace sessions, memory retrieval,
              tool latency, worker capacity, and system configuration.
            </p>
          </div>
          <div className="stats-header-actions">
            <span
              className={`stats-live-pill ${connected ? 'is-live' : 'is-offline'}`}
              title={
                connected
                  ? 'Connected to live SSE updates'
                  : 'Waiting for SSE connection'
              }
            >
              <span className="stats-live-dot" />
              <span>{connected ? 'Live' : 'Reconnecting'}</span>
            </span>
            <button
              type="button"
              className="secondary-btn"
              onClick={() => void load(true)}
              disabled={loading || refreshing}
            >
              <RefreshCw size={14} className={loading || refreshing ? 'spin' : ''} />
              <span>Refresh</span>
            </button>
          </div>
        </div>

        {!data ? (
          <div className="page-loading">Loading diagnostics...</div>
        ) : (
          <>
            {/* Top 4 KPI Cards */}
            <div className="stats-kpi-grid">
              {/* 1. Last Turn & Context */}
              <div className="stat-card stats-kpi-card">
                <div className="stat-card-top">
                  <span className="stat-label">
                    <Activity size={14} /> Last Turn &amp; Context
                  </span>
                  <div className="stats-badge-row">
                    {isPersistedFallback && (
                      <span className="stats-pill tone-muted">persisted</span>
                    )}
                    {activeLastTurn && activeLastTurn.attempts > 0 && (
                      <span
                        className={`stats-pill ${
                          activeLastTurn.completed >= activeLastTurn.attempts
                            ? 'tone-ok'
                            : 'tone-warn'
                        }`}
                      >
                        {activeLastTurn.completed}/{activeLastTurn.attempts} att
                      </span>
                    )}
                  </div>
                </div>

                {activeLastTurn ? (
                  <>
                    <div className="stats-kpi-main">
                      <span>{fmtTokens(lastUncached)} uncached</span>
                      <span className="stats-sep">·</span>
                      <span className="stats-accent">
                        {fmtTokens(activeLastTurn.cached_tokens)} cached
                      </span>
                      {lastCachePct !== null && (
                        <span className="stats-pill tone-accent">
                          {lastCachePct}% hit
                        </span>
                      )}
                    </div>
                    <div className="stat-sub">
                      Out {fmtTokens(activeLastTurn.out_tokens)}
                      {activeLastTurn.think_tokens > 0 &&
                        ` (+${fmtTokens(activeLastTurn.think_tokens)} think)`}{' '}
                      · TTFT {fmtMs(activeLastTurn.ttft_ms)} · Total{' '}
                      {fmtMs(activeLastTurn.elapsed_ms)}
                    </div>
                    {lastCtxPct !== null ? (
                      <div className="stats-meter-block">
                        <div className="stats-meter-labels">
                          <span>Context window</span>
                          <span className="mono-xs">
                            {fmtTokens(activeLastTurn.context_tokens)} /{' '}
                            {fmtTokens(activeLastTurn.window_tokens)} ({lastCtxPct}%)
                          </span>
                        </div>
                        <div className="stats-progress-track">
                          <div
                            className={`stats-progress-fill ${
                              lastCtxPct >= 85
                                ? 'is-err'
                                : lastCtxPct >= 70
                                  ? 'is-warn'
                                  : 'is-accent'
                            }`}
                            style={{ width: `${lastCtxPct}%` }}
                          />
                        </div>
                      </div>
                    ) : (
                      <div className="stat-sub">Context window size not reported</div>
                    )}
                  </>
                ) : (
                  <>
                    <div className="stat-value">No turns yet</div>
                    <div className="stat-sub">
                      Send a message in Chat to record turn telemetry.
                    </div>
                  </>
                )}
              </div>

              {/* 2. Current Session */}
              <div className="stat-card stats-kpi-card">
                <div className="stat-card-top">
                  <span className="stat-label">
                    <Cpu size={14} /> Current Session
                  </span>
                  <div className="stats-badge-row">
                    <span className="stats-pill tone-accent">{data.provider}</span>
                    {data.effort && (
                      <span className="stats-pill tone-muted">{data.effort}</span>
                    )}
                  </div>
                </div>

                <div className="stat-value stats-truncate" title={data.model}>
                  {data.model || 'Unknown model'}
                </div>

                {sessionStats && sessionStats.turns > 0 ? (
                  <>
                    <div className="stat-sub">
                      {sessionStats.turns}{' '}
                      {sessionStats.turns === 1 ? 'turn' : 'turns'} ·{' '}
                      {fmtTokens(sessionUncached)} in ·{' '}
                      {fmtTokens(sessionStats.cached_tokens)} cached
                      {sessionCachePct !== null ? ` (${sessionCachePct}%)` : ''}
                    </div>
                    <div className="stat-sub">
                      {fmtTokens(sessionStats.out_tokens)} out
                      {sessionStats.think_tokens > 0 &&
                        ` · ${fmtTokens(sessionStats.think_tokens)} think`}{' '}
                      · Avg TTFT {fmtMs(sessionStats.avg_ttft_ms)} · Avg{' '}
                      {fmtMs(sessionStats.avg_elapsed_ms)}
                    </div>
                  </>
                ) : (
                  <div className="stat-sub">No recorded turns in this session yet.</div>
                )}

                <div className="stats-kpi-foot mono-xs" title={data.session_id}>
                  Session {data.session_id.slice(0, 18)}
                </div>
              </div>

              {/* 3. Workspace Activity */}
              <div className="stat-card stats-kpi-card">
                <div className="stat-card-top">
                  <span className="stat-label">
                    <Layers size={14} /> Workspace Activity
                  </span>
                  {wsSuccessPct !== null && (
                    <span
                      className={`stats-pill ${
                        wsSuccessPct >= 90
                          ? 'tone-ok'
                          : wsSuccessPct >= 70
                            ? 'tone-warn'
                            : 'tone-err'
                      }`}
                    >
                      {wsSuccessPct}% ok
                    </span>
                  )}
                </div>

                {ws ? (
                  <>
                    <div className="stat-value">
                      {ws.sessions_total}{' '}
                      {ws.sessions_total === 1 ? 'session' : 'sessions'}
                    </div>
                    <div className="stat-sub">
                      {ws.main_sessions} main · {ws.subagent_sessions} subagent ·{' '}
                      {ws.user_turns} user turns
                    </div>
                    <div className="stat-sub">
                      {fmtTokens(wsTotalTokens)} total tok
                      {wsCachePct !== null ? ` · ${wsCachePct}% cache hit` : ''}
                    </div>
                    <div className="stats-kpi-foot">
                      Attempts: {ws.attempts_completed}/{ws.attempts_total}
                      {ws.attempts_failed > 0 && ` · ${ws.attempts_failed} failed`}
                      {ws.attempts_interrupted > 0 &&
                        ` · ${ws.attempts_interrupted} interrupted`}
                    </div>
                  </>
                ) : (
                  <div className="stat-sub">Workspace analytics unavailable.</div>
                )}
              </div>

              {/* 4. Memory & Hybrid ONNX */}
              <div className="stat-card stats-kpi-card">
                <div className="stat-card-top">
                  <span className="stat-label">
                    <Brain size={14} /> Memory &amp; Hybrid ONNX
                  </span>
                  <span className={`stats-pill tone-${hybridBadge.tone}`}>
                    {hybridBadge.label}
                  </span>
                </div>

                {mem ? (
                  <>
                    <div className="stat-value">
                      {mem.active_notes} active · {mem.procedures_count} proc
                    </div>
                    <div className="stat-sub">
                      DB {fmtBytes(mem.db_bytes)} ·{' '}
                      {learner
                        ? learner.enabled
                          ? `Learner queue ${learner.queue_depth}/${learner.queue_cap}`
                          : 'Learner off'
                        : 'Learner unavailable'}
                    </div>
                    <div className="stats-meter-block">
                      <div className="stats-meter-labels">
                        <span>Harrier vectors</span>
                        <span className="mono-xs">
                          {mem.vectors_current_model}/{mem.vector_eligible_notes}
                          {vecPct !== null ? ` (${vecPct}%)` : ''}
                        </span>
                      </div>
                      <div className="stats-progress-track">
                        <div
                          className={`stats-progress-fill ${
                            vecPct !== null && vecPct >= 95 ? 'is-ok' : 'is-accent'
                          }`}
                          style={{ width: `${vecPct ?? 0}%` }}
                        />
                      </div>
                    </div>
                  </>
                ) : (
                  <div className="stat-sub">Memory store metrics unavailable.</div>
                )}
              </div>
            </div>

            {/* Recent Turns Table */}
            {reversedTurns.length > 0 && (
              <section className="settings-card stats-section">
                <div className="field-label-row">
                  <h2>Recent Turns</h2>
                  <span className="stats-pill tone-muted">
                    {reversedTurns.length} latest
                  </span>
                </div>
                <div className="stats-table-wrap">
                  <table className="stats-table">
                    <thead>
                      <tr>
                        <th>Time</th>
                        <th>Model / Effort</th>
                        <th className="num">Uncached</th>
                        <th className="num">Cached</th>
                        <th className="num">Out</th>
                        <th className="num">Think</th>
                        <th className="num">Ctx %</th>
                        <th className="num">TTFT</th>
                        <th className="num">Elapsed</th>
                      </tr>
                    </thead>
                    <tbody>
                      {reversedTurns.map((t, idx) => {
                        const uncached = Math.max(0, t.in_tokens - t.cached_tokens)
                        const pct = fmtPct(t.context_tokens, t.window_tokens)
                        return (
                          <tr key={`${t.timestamp}-${idx}`}>
                            <td className="mono-xs muted">{fmtTime(t.timestamp)}</td>
                            <td>
                              <span className="mono-xs">
                                {t.model || data.model || '-'}
                              </span>
                              {t.effort && (
                                <span className="stats-inline-tag">{t.effort}</span>
                              )}
                            </td>
                            <td className="num mono-xs">{fmtTokens(uncached)}</td>
                            <td className="num mono-xs stats-accent">
                              {fmtTokens(t.cached_tokens)}
                            </td>
                            <td className="num mono-xs">{fmtTokens(t.out_tokens)}</td>
                            <td className="num mono-xs muted">
                              {t.think_tokens > 0 ? fmtTokens(t.think_tokens) : '-'}
                            </td>
                            <td className="num mono-xs">
                              {pct !== null ? `${pct}%` : '-'}
                            </td>
                            <td className="num mono-xs">{fmtMs(t.ttft_ms)}</td>
                            <td className="num mono-xs">{fmtMs(t.elapsed_ms)}</td>
                          </tr>
                        )
                      })}
                    </tbody>
                  </table>
                </div>
              </section>
            )}

            {/* Memory & Retrieval Pipeline (2-column grid) */}
            <div className="stats-two-col">
              {/* Left: Knowledge Store Composition */}
              <section className="settings-card stats-section">
                <div className="field-label-row">
                  <h2>Knowledge Store Composition</h2>
                  <Database size={15} className="muted" />
                </div>

                {mem ? (
                  <>
                    <div className="stats-kv-grid">
                      <div className="stats-kv-box">
                        <span className="stats-kv-label">Repo active</span>
                        <strong>{mem.repo_active_notes}</strong>
                      </div>
                      <div className="stats-kv-box">
                        <span className="stats-kv-label">Global active</span>
                        <strong>{mem.global_active_notes}</strong>
                      </div>
                      <div className="stats-kv-box">
                        <span className="stats-kv-label">Other repos</span>
                        <strong>{mem.other_repo_active_notes}</strong>
                      </div>
                      <div className="stats-kv-box">
                        <span className="stats-kv-label">Procedures</span>
                        <strong>
                          {mem.procedures_count}{' '}
                          <span className="muted mono-xs">
                            ({fmtBytes(mem.procedure_bytes)})
                          </span>
                        </strong>
                      </div>
                    </div>

                    <div className="stats-subblock">
                      <div className="stats-subblock-title">Lifecycle</div>
                      <div className="stats-chip-row">
                        <span className="stats-chip tone-ok">
                          Active <b>{mem.active_notes}</b>
                        </span>
                        <span className="stats-chip tone-warn">
                          Critical <b>{mem.critical_notes}</b>
                        </span>
                        <span className="stats-chip tone-muted">
                          Superseded <b>{mem.superseded_notes}</b>
                        </span>
                        <span className="stats-chip tone-muted">
                          Forgotten <b>{mem.forgotten_notes}</b>
                        </span>
                        <span className="stats-chip tone-muted">
                          Expired <b>{mem.expired_notes}</b>
                        </span>
                      </div>
                    </div>

                    {sortedEntries(mem.by_kind).length > 0 && (
                      <div className="stats-subblock">
                        <div className="stats-subblock-title">By Kind</div>
                        <div className="stats-chip-row">
                          {sortedEntries(mem.by_kind).map(([k, v]) => (
                            <span key={k} className="stats-chip">
                              {k} <b>{v}</b>
                            </span>
                          ))}
                        </div>
                      </div>
                    )}

                    {sortedEntries(mem.by_source).length > 0 && (
                      <div className="stats-subblock">
                        <div className="stats-subblock-title">By Source</div>
                        <div className="stats-chip-row">
                          {sortedEntries(mem.by_source).map(([k, v]) => (
                            <span key={k} className="stats-chip">
                              {k} <b>{v}</b>
                            </span>
                          ))}
                        </div>
                      </div>
                    )}

                    {mem.vectors_stale_rows > 0 && (
                      <div className="inline-pill pill-warning">
                        <AlertTriangle size={13} />
                        <span>
                          {mem.vectors_stale_rows} stale vector{' '}
                          {mem.vectors_stale_rows === 1 ? 'row' : 'rows'} from older
                          embedding models.
                        </span>
                      </div>
                    )}
                  </>
                ) : (
                  <div className="muted">Knowledge store statistics unavailable.</div>
                )}
              </section>

              {/* Right: Hybrid Retrieval & Last Recall */}
              <section className="settings-card stats-section">
                <div className="field-label-row">
                  <h2>Hybrid Retrieval &amp; Last Recall</h2>
                  {recall && (
                    <span className="stats-pill tone-accent">
                      {recall.loaded_count} loaded · {fmtMs(recall.elapsed_ms)}
                    </span>
                  )}
                </div>

                {hybrid && (
                  <div className="stats-model-meta">
                    <div>
                      <span className="muted">Embedding:</span>{' '}
                      <code className="mono-xs">
                        {hybrid.embedding_model || 'none'}
                      </code>
                    </div>
                    <div>
                      <span className="muted">Reranker:</span>{' '}
                      <code className="mono-xs">
                        {hybrid.reranker_model || 'none'}
                      </code>
                    </div>
                    {hybrid.error && (
                      <div className="tool-pre-error">{hybrid.error}</div>
                    )}
                  </div>
                )}

                <div className="stats-budget-row">
                  <div>
                    <span className="stats-kv-label">Memory budget</span>
                    <div className="mono-xs">
                      {fmtCharsAndTokens(data.memory_budget_bytes)}
                    </div>
                  </div>
                  <div>
                    <span className="stats-kv-label">Last recall</span>
                    <div className="mono-xs">
                      {fmtCharsAndTokens(data.last_memory_bytes)}
                    </div>
                  </div>
                </div>

                {recall ? (
                  <div className="stats-pipeline">
                    {recall.skip_reason && (
                      <div className="inline-pill pill-warning">
                        <AlertTriangle size={13} />
                        <span>Skipped: {recall.skip_reason}</span>
                      </div>
                    )}

                    <div className="stats-stage">
                      <span className="stats-stage-name">Critical</span>
                      <span className="stats-stage-val mono-xs">
                        {recall.critical_selected}/{recall.critical_considered}{' '}
                        admitted
                        {recall.critical_overflow > 0
                          ? ` (${recall.critical_overflow} overflow)`
                          : ''}
                      </span>
                    </div>

                    <div className="stats-stage">
                      <span className="stats-stage-name">Lexical</span>
                      <span className="stats-stage-val mono-xs">
                        {recall.lexical_attempted
                          ? `${recall.lexical_terms} terms -> ${recall.lexical_hits} hits`
                          : 'skipped'}
                      </span>
                    </div>

                    <div className="stats-stage">
                      <span className="stats-stage-name">Semantic</span>
                      <span className="stats-stage-val mono-xs">
                        {!recall.semantic_enabled
                          ? 'disabled'
                          : recall.semantic_fallback
                            ? `fallback (${recall.semantic_hits} hits)`
                            : recall.semantic_attempted
                              ? `${recall.semantic_hits} hits`
                              : 'skipped'}
                      </span>
                    </div>

                    <div className="stats-stage">
                      <span className="stats-stage-name">Rerank</span>
                      <span className="stats-stage-val mono-xs">
                        {!recall.rerank_enabled
                          ? 'disabled'
                          : recall.rerank_fallback
                            ? `fallback (${recall.rerank_candidates} cand)`
                            : recall.rerank_attempted
                              ? `${recall.rerank_candidates} -> ${recall.rerank_scored} scored -> ${recall.rerank_rejected} rejected`
                              : 'skipped'}
                      </span>
                    </div>

                    <div className="stats-stage">
                      <span className="stats-stage-name">Procedures</span>
                      <span className="stats-stage-val mono-xs">
                        {recall.procedures_loaded}/{recall.procedures_selected} loaded
                        {recall.procedures_overflow > 0
                          ? ` (${recall.procedures_overflow} overflow)`
                          : ''}
                      </span>
                    </div>
                  </div>
                ) : (
                  <div className="muted">
                    No memory retrieval recorded in this session yet.
                  </div>
                )}

                {data.last_memory_trace && (
                  <details className="stats-details">
                    <summary>
                      <ChevronRight size={14} className="stats-details-chevron" />
                      <span>Raw recall trace</span>
                    </summary>
                    <pre className="raw-json-pre">{data.last_memory_trace}</pre>
                  </details>
                )}
              </section>
            </div>

            {/* Tool Leaderboard & Ecosystem (2-column grid) */}
            <div className="stats-two-col">
              {/* Left: Tool Leaderboard */}
              <section className="settings-card stats-section">
                <div className="field-label-row">
                  <h2>Tool Leaderboard</h2>
                  <div className="stats-badge-row">
                    {ws && (
                      <span className="stats-pill tone-muted">
                        {ws.hosted_actions} hosted actions
                      </span>
                    )}
                    <Wrench size={15} className="muted" />
                  </div>
                </div>

                {toolBoard.length === 0 ? (
                  <div className="muted">No tool calls recorded in this workspace yet.</div>
                ) : (
                  <div className="stats-table-wrap">
                    <table className="stats-table">
                      <thead>
                        <tr>
                          <th>Tool</th>
                          <th>Calls</th>
                          <th className="num">Errors</th>
                          <th className="num">Avg Latency</th>
                        </tr>
                      </thead>
                      <tbody>
                        {toolBoard.map((t) => {
                          const barPct =
                            maxToolCalls > 0
                              ? Math.max(4, Math.round((t.calls / maxToolCalls) * 100))
                              : 0
                          const errPct = fmtPct(t.errors, t.calls)
                          return (
                            <tr key={t.name}>
                              <td className="mono-xs">{t.name}</td>
                              <td>
                                <div className="stats-bar-cell">
                                  <span className="mono-xs stats-bar-num">{t.calls}</span>
                                  <div className="stats-inline-bar">
                                    <div
                                      className="stats-inline-bar-fill"
                                      style={{ width: `${barPct}%` }}
                                    />
                                  </div>
                                </div>
                              </td>
                              <td className="num">
                                {t.errors > 0 ? (
                                  <span className="stats-pill tone-err">
                                    {t.errors}
                                    {errPct !== null ? ` (${errPct}%)` : ''}
                                  </span>
                                ) : (
                                  <span className="mono-xs muted">0</span>
                                )}
                              </td>
                              <td className="num mono-xs">
                                {fmtMs(t.avg_latency_ms)}
                              </td>
                            </tr>
                          )
                        })}
                      </tbody>
                    </table>
                  </div>
                )}
              </section>

              {/* Right: Ecosystem & Workers */}
              <section className="settings-card stats-section">
                <div className="field-label-row">
                  <h2>Ecosystem &amp; Workers</h2>
                  <Bot size={15} className="muted" />
                </div>

                {eco ? (
                  <>
                    <div className="stats-meter-block">
                      <div className="stats-meter-labels">
                        <span>Agent capacity</span>
                        <span className="mono-xs">
                          {eco.live} / {eco.max_agents} live ({eco.available} free)
                        </span>
                      </div>
                      <div className="stats-progress-track">
                        <div
                          className={`stats-progress-fill ${
                            ecoPct !== null && ecoPct >= 85 ? 'is-warn' : 'is-accent'
                          }`}
                          style={{ width: `${ecoPct ?? 0}%` }}
                        />
                      </div>
                    </div>

                    <div className="stats-kv-grid stats-kv-two">
                      <div className="stats-kv-box">
                        <span className="stats-kv-label">Managers</span>
                        <strong>{eco.managers}</strong>
                      </div>
                      <div className="stats-kv-box">
                        <span className="stats-kv-label">Workers</span>
                        <strong>{eco.workers}</strong>
                      </div>
                    </div>

                    {sortedEntries(eco.states).length > 0 && (
                      <div className="stats-subblock">
                        <div className="stats-subblock-title">Agent States</div>
                        <div className="stats-chip-row">
                          {sortedEntries(eco.states).map(([st, count]) => (
                            <span
                              key={st}
                              className={`stats-chip tone-${statusTone(st)}`}
                            >
                              {st} <b>{count}</b>
                            </span>
                          ))}
                        </div>
                      </div>
                    )}

                    <div className="stats-subblock">
                      <div className="stats-subblock-title">
                        Worker Phase Timings
                        {eco.task_timings && eco.task_timings.completed_tasks > 0
                          ? ` (avg across ${eco.task_timings.completed_tasks} completed)`
                          : ''}
                      </div>
                      {eco.task_timings && eco.task_timings.completed_tasks > 0 ? (
                        <div className="stats-kv-grid">
                          <div className="stats-kv-box">
                            <span className="stats-kv-label">Startup</span>
                            <strong className="mono-xs">
                              {fmtMs(eco.task_timings.startup_ms)}
                            </strong>
                          </div>
                          <div className="stats-kv-box">
                            <span className="stats-kv-label">Context</span>
                            <strong className="mono-xs">
                              {fmtMs(eco.task_timings.context_ms)}
                            </strong>
                          </div>
                          <div className="stats-kv-box">
                            <span className="stats-kv-label">Execution</span>
                            <strong className="mono-xs">
                              {fmtMs(eco.task_timings.execution_ms)}
                            </strong>
                          </div>
                          <div className="stats-kv-box">
                            <span className="stats-kv-label">Report</span>
                            <strong className="mono-xs">
                              {fmtMs(eco.task_timings.report_ms)}
                            </strong>
                          </div>
                        </div>
                      ) : (
                        <div className="stat-sub">
                          No completed worker tasks recorded yet.
                        </div>
                      )}
                    </div>
                  </>
                ) : (
                  <div className="stat-sub">
                    {data.workers_live} live / {data.workers_total} total agents
                  </div>
                )}
              </section>
            </div>

            {/* Bootstrap Prompt Budget */}
            <section className="settings-card stats-section">
              <div className="field-label-row">
                <h2>Bootstrap Prompt Budget</h2>
                <div className="stats-badge-row">
                  {bs && (
                    <>
                      <span className="stats-pill tone-accent">
                        {bs.exposed_tools}/{bs.available_tools} tools exposed
                      </span>
                      <span className="stats-pill tone-muted">
                        {fmtBytes(bs.total_bytes)}
                      </span>
                    </>
                  )}
                  <Terminal size={15} className="muted" />
                </div>
              </div>

              {bsSegments.length > 0 && bs && (
                <>
                  <div
                    className="stats-segmented-bar"
                    role="img"
                    aria-label="Bootstrap prompt byte breakdown"
                  >
                    {bsSegments.map((seg) => {
                      const pct = (seg.bytes / bs.total_bytes) * 100
                      if (pct <= 0) return null
                      return (
                        <div
                          key={seg.key}
                          className={`stats-seg ${seg.cls}`}
                          style={{ width: `${pct}%` }}
                          title={`${seg.label}: ${fmtBytes(seg.bytes)} (${Math.round(pct)}%)`}
                        />
                      )
                    })}
                  </div>
                  <div className="stats-legend">
                    {bsSegments.map((seg) => {
                      const pct = fmtPct(seg.bytes, bs.total_bytes) ?? 0
                      return (
                        <span key={seg.key} className="stats-legend-item">
                          <span className={`stats-legend-dot ${seg.cls}`} />
                          <span>{seg.label}</span>
                          <span className="mono-xs muted">
                            {fmtBytes(seg.bytes)} ({pct}%)
                          </span>
                        </span>
                      )
                    })}
                  </div>
                </>
              )}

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
                <details className="stats-details">
                  <summary>
                    <ChevronRight size={14} className="stats-details-chevron" />
                    <span>Raw bootstrap summary</span>
                  </summary>
                  <pre className="raw-json-pre">{data.bootstrap_summary.trim()}</pre>
                </details>
              )}
            </section>

            {/* Providers & MCP Connectors (2-column grid) */}
            <div className="stats-two-col">
              {/* Providers */}
              <section className="settings-card stats-section">
                <div className="field-label-row">
                  <h2>Providers</h2>
                  <Server size={15} className="muted" />
                </div>

                {data.providers && data.providers.length > 0 ? (
                  <div className="stats-provider-list">
                    {data.providers.map((p) => (
                      <div key={p.id} className="stats-provider-card">
                        <div className="stats-provider-top">
                          <div>
                            <strong>{p.display_name || p.id}</strong>
                            <span className="stats-inline-tag">{p.id}</span>
                          </div>
                          <span
                            className={`stats-pill ${
                              p.available ? 'tone-ok' : 'tone-err'
                            }`}
                          >
                            {p.available ? 'Available' : 'Error'}
                          </span>
                        </div>
                        <div className="stat-sub">
                          {p.model_count}{' '}
                          {p.model_count === 1 ? 'model' : 'models'} available
                        </div>
                        {p.error && <div className="tool-pre-error">{p.error}</div>}
                      </div>
                    ))}
                  </div>
                ) : (
                  <div className="muted">No provider catalog status reported.</div>
                )}
              </section>

              {/* MCP Connectors */}
              <section className="settings-card stats-section">
                <div className="field-label-row">
                  <h2>MCP Connectors</h2>
                  <Plug size={15} className="muted" />
                </div>

                {data.connectors.length === 0 ? (
                  <div className="muted">
                    No MCP servers configured for this workspace.
                  </div>
                ) : (
                  <div className="stats-connector-list">
                    {data.connectors.map((c) => {
                      const toolsCount = c.tools?.length ?? 0
                      return (
                        <div key={c.name} className="stats-connector-card">
                          <div className="memory-note-top">
                            <span className="memory-note-key">{c.name}</span>
                            <span
                              className={`stats-pill tone-${statusTone(c.status)}`}
                            >
                              {c.status}
                            </span>
                            <span className="stats-pill tone-muted">
                              {toolsCount} {toolsCount === 1 ? 'tool' : 'tools'}
                            </span>
                            {c.resources && (
                              <span className="stats-pill tone-accent">resources</span>
                            )}
                            {c.prompts && (
                              <span className="stats-pill tone-accent">prompts</span>
                            )}
                          </div>

                          {c.services && c.services.length > 0 && (
                            <div className="stats-chip-row">
                              {c.services.map((svc) => (
                                <span key={svc} className="stats-chip mono-xs">
                                  {svc}
                                </span>
                              ))}
                            </div>
                          )}

                          {c.error && (
                            <div className="error-card">
                              <AlertTriangle size={14} />
                              <span>{c.error}</span>
                            </div>
                          )}

                          {c.tools && c.tools.length > 0 && (
                            <details className="stats-details">
                              <summary>
                                <ChevronRight
                                  size={14}
                                  className="stats-details-chevron"
                                />
                                <span>Tools ({c.tools.length})</span>
                              </summary>
                              <div className="stats-chip-row stats-tools-list">
                                {c.tools.map((toolName) => (
                                  <code key={toolName} className="cmd-chip mono-xs">
                                    {toolName}
                                  </code>
                                ))}
                              </div>
                            </details>
                          )}
                        </div>
                      )
                    })}
                  </div>
                )}
              </section>
            </div>

            {/* Project Configuration */}
            <section className="settings-card stats-section">
              <div className="field-label-row">
                <h2>Project Configuration</h2>
                <div className="stats-badge-row">
                  {data.project_warnings && data.project_warnings.length > 0 && (
                    <span className="stats-pill tone-warn">
                      <AlertTriangle size={12} />
                      <span>
                        {data.project_warnings.length}{' '}
                        {data.project_warnings.length === 1
                          ? 'warning'
                          : 'warnings'}
                      </span>
                    </span>
                  )}
                  <FolderGit2 size={15} className="muted" />
                </div>
              </div>
              <div className="stat-sub mono-xs">{data.cwd}</div>
              {data.project_summary ? (
                <div className="diagnostic-banner">{data.project_summary}</div>
              ) : (
                <div className="muted">
                  No project configuration discovered in this folder.
                </div>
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
                <details
                  className="stats-details"
                  open={data.project_warnings.length <= 2}
                >
                  <summary>
                    <ChevronRight size={14} className="stats-details-chevron" />
                    <AlertTriangle size={13} />
                    <span>Warnings ({data.project_warnings.length})</span>
                  </summary>
                  <div className="stats-warnings-list">
                    {data.project_warnings.map((w, i) => (
                      <div key={i} className="inline-pill pill-warning">
                        <AlertTriangle size={13} />
                        <span>{w}</span>
                      </div>
                    ))}
                  </div>
                </details>
              )}
            </section>
          </>
        )}
      </div>
    </div>
  )
}
