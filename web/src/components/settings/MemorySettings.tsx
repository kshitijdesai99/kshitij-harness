import type { HarnessConfig } from '../../types'

interface MemorySettingsProps {
  draft: HarnessConfig
  update: <K extends keyof HarnessConfig>(key: K, value: HarnessConfig[K]) => void
}

export function MemorySettings({ draft, update }: MemorySettingsProps) {
  const hybridEnabled =
    draft.memory_hybrid !== null
      ? draft.memory_hybrid
      : Boolean(draft.memory_embedding_url && draft.memory_embedding_model)

  return (
    <section className="settings-card">
      <h2>Memory &amp; Retrieval</h2>
      <p className="card-desc">
        Configure automatic memory recall limits, repo summary budget, and
        optional local hybrid semantic + reranker services.
      </p>

      <label className="toggle-field">
        <div>
          <span className="toggle-title">Hybrid Retrieval (Semantic + Reranker)</span>
          <small>
            Combines keyword search with embeddings and cross-encoder reranking.
          </small>
        </div>
        <input
          type="checkbox"
          checked={hybridEnabled}
          onChange={(e) => update('memory_hybrid', e.target.checked)}
        />
      </label>

      <div className="form-grid-2">
        <label className="form-field">
          <span>Summary Max Tokens</span>
          <input
            type="number"
            min={100}
            max={20000}
            value={draft.summary_max_tokens}
            onChange={(e) =>
              update(
                'summary_max_tokens',
                Math.max(100, Number(e.target.value) || 2500),
              )
            }
          />
          <small>
            Max size for the rolling repo summary (loaded at session start and
            after compaction). Changing this rewrites the summary to fit.
          </small>
        </label>

        <label className="form-field">
          <span>Retrieved Notes (Others)</span>
          <input
            type="number"
            min={1}
            max={100}
            value={draft.memory_max_notes}
            onChange={(e) =>
              update(
                'memory_max_notes',
                Math.max(1, Number(e.target.value) || 5),
              )
            }
          />
          <small>
            Number of top-ranked unseen notes (any kind) to load per turn.
            Already-loaded notes are skipped.
          </small>
        </label>
      </div>

      <div className="form-divider" />
      <h3>Hybrid Endpoints (leave empty for managed local ONNX helper)</h3>
      <p className="card-desc">
        By default, hybrid retrieval runs a unified local ONNX helper (Harrier
        embeddings and GTE reranker). Set custom endpoints below only to override
        the managed defaults.
      </p>

      <label className="form-field">
        <span>Custom Embedding Endpoint URL</span>
        <input
          type="text"
          className="mono-input"
          placeholder="Empty = managed local ONNX helper (Harrier)"
          value={draft.memory_embedding_url}
          onChange={(e) => update('memory_embedding_url', e.target.value)}
        />
      </label>

      <div className="form-grid-2">
        <label className="form-field">
          <span>Custom Embedding Model</span>
          <input
            type="text"
            className="mono-input"
            placeholder="Empty = managed Harrier ONNX default"
            value={draft.memory_embedding_model}
            onChange={(e) => update('memory_embedding_model', e.target.value)}
          />
        </label>
        <label className="form-field">
          <span>Custom Reranker Endpoint URL</span>
          <input
            type="text"
            className="mono-input"
            placeholder="Empty = managed local ONNX helper (GTE)"
            value={draft.memory_reranker_url}
            onChange={(e) => update('memory_reranker_url', e.target.value)}
          />
        </label>
      </div>
    </section>
  )
}
