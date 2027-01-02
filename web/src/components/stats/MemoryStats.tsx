import { AlertTriangle, ChevronRight, Database } from 'lucide-react'
import { fmtMs } from '../../format'
import type { DiagnosticsPayload } from '../../types'
import { fmtBytes, fmtCharsAndTokens, sortedEntries } from './helpers'

interface MemoryStatsProps {
  data: DiagnosticsPayload
}

export function MemoryStats({ data }: MemoryStatsProps) {
  const mem = data.memory_stats
  const hybrid = data.hybrid_status
  const recall = data.recall_stats

  return (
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
  )
}
