import {
  AlertTriangle,
  ChevronRight,
  FolderGit2,
  Plug,
  Server,
  Terminal,
} from 'lucide-react'
import type { DiagnosticsPayload } from '../../types'
import { fmtBytes, fmtPct, statusTone } from './helpers'

interface RuntimeStatsProps {
  data: DiagnosticsPayload
}

export function RuntimeStats({ data }: RuntimeStatsProps) {
  const bs = data.bootstrap_stats
  const bsSegments =
    bs && bs.total_bytes > 0
      ? [
          { key: 'core', label: 'Core', bytes: bs.core_bytes, cls: 'seg-core' },
          {
            key: 'runtime',
            label: 'Runtime',
            bytes: bs.runtime_bytes,
            cls: 'seg-runtime',
          },
          {
            key: 'project',
            label: 'Project',
            bytes: bs.project_bytes,
            cls: 'seg-project',
          },
          {
            key: 'tools',
            label: 'Tool metadata',
            bytes: bs.tool_metadata_bytes,
            cls: 'seg-tools',
          },
        ]
      : []

  return (
    <>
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
  )
}
