import { Bot, Wrench } from 'lucide-react'
import { fmtMs } from '../../format'
import type { DiagnosticsPayload } from '../../types'
import { fmtPct, sortedEntries, statusTone } from './helpers'

interface WorkspaceStatsProps {
  data: DiagnosticsPayload
}

export function WorkspaceStats({ data }: WorkspaceStatsProps) {
  const ws = data.workspace_stats
  const eco = data.ecosystem_stats
  const toolBoard = ws?.tool_leaderboard ?? []
  const maxToolCalls = toolBoard.reduce((acc, t) => Math.max(acc, t.calls), 0)
  const ecoPct = eco ? fmtPct(eco.live, eco.max_agents) : null

  return (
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
  )
}
