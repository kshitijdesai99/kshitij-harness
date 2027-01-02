import { Activity, Brain, Cpu, Layers } from 'lucide-react'
import { fmtMs, fmtTime, fmtTokens } from '../../format'
import type { DiagnosticsPayload, TurnStatSummary, TurnStats } from '../../types'
import { fmtBytes, fmtPct } from './helpers'

interface OverviewStatsProps {
  data: DiagnosticsPayload
}

export function OverviewStats({ data }: OverviewStatsProps) {
  const recentTurns = data.session_stats?.recent_turns ?? []
  const latestPersisted: TurnStatSummary | undefined =
    recentTurns.length > 0 ? recentTurns[recentTurns.length - 1] : undefined
  const activeLastTurn: TurnStats | TurnStatSummary | undefined =
    data.last_stats ?? latestPersisted
  const isPersistedFallback = !data.last_stats && Boolean(latestPersisted)

  const lastUncached = activeLastTurn
    ? Math.max(0, activeLastTurn.in_tokens - activeLastTurn.cached_tokens)
    : 0
  const lastCachePct = activeLastTurn
    ? fmtPct(activeLastTurn.cached_tokens, activeLastTurn.in_tokens)
    : null
  const lastCtxPct = activeLastTurn
    ? fmtPct(activeLastTurn.context_tokens, activeLastTurn.window_tokens)
    : null

  const sessionStats = data.session_stats
  const sessionUncached = sessionStats
    ? Math.max(0, sessionStats.in_tokens - sessionStats.cached_tokens)
    : 0
  const sessionCachePct = sessionStats
    ? fmtPct(sessionStats.cached_tokens, sessionStats.in_tokens)
    : null

  const ws = data.workspace_stats
  const wsSuccessPct = ws ? fmtPct(ws.attempts_completed, ws.attempts_total) : null
  const wsCachePct = ws ? fmtPct(ws.total_cached_tokens, ws.total_in_tokens) : null
  const wsTotalTokens = ws
    ? ws.total_in_tokens + ws.total_out_tokens + ws.total_think_tokens
    : 0

  const mem = data.memory_stats
  const hybrid = data.hybrid_status
  const learner = data.learner_stats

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

  const reversedTurns = [...recentTurns].reverse()

  return (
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
    </>
  )
}
