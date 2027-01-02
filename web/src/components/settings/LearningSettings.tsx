import { ModelPicker } from '../ModelPicker'
import type {
  HarnessConfig,
  ProviderCatalog,
  ProviderModuleView,
} from '../../types'

/** Resolve the effective provider for background learning, falling back to the active chat provider. */
export function resolveLearningProvider(
  config: Pick<HarnessConfig, 'memory_provider' | 'provider'>,
): string {
  return config.memory_provider || config.provider
}

/** Apply a background learning model selection, updating provider and model in one state transition. */
export function applyLearningModelSelection(
  config: HarnessConfig,
  providerId: string,
  modelId: string,
): HarnessConfig {
  return {
    ...config,
    memory_provider: providerId,
    memory_model: modelId,
  }
}

interface LearningSettingsProps {
  draft: HarnessConfig
  catalogs: ProviderCatalog[]
  providerModules: ProviderModuleView[]
  modelProviders: Array<{ id: string; display_name: string }>
  modelsLoading: boolean
  onRefreshModels?: () => Promise<void>
  update: <K extends keyof HarnessConfig>(key: K, value: HarnessConfig[K]) => void
  onSelectLearningModel: (providerId: string, modelId: string) => void
}

export function LearningSettings({
  draft,
  catalogs,
  providerModules,
  modelProviders,
  modelsLoading,
  onRefreshModels,
  update,
  onSelectLearningModel,
}: LearningSettingsProps) {
  const learningMode =
    draft.memory_model === 'off'
      ? 'off'
      : draft.memory_model === ''
        ? 'inherit'
        : 'custom'

  return (
    <section className="settings-card">
      <h2>Background Learning</h2>
      <p className="card-desc">
        Opt-in background hooks extract durable instructions, gotchas, and repo
        summaries after user turns without blocking chat.
      </p>

      <div className="radio-cards">
        <label className={`radio-card ${learningMode === 'off' ? 'is-selected' : ''}`}>
          <input
            type="radio"
            name="learning-mode"
            checked={learningMode === 'off'}
            onChange={() => update('memory_model', 'off')}
          />
          <div>
            <strong>Off</strong>
            <small>No automatic extraction; only explicit memory writes.</small>
          </div>
        </label>

        <label className={`radio-card ${learningMode === 'inherit' ? 'is-selected' : ''}`}>
          <input
            type="radio"
            name="learning-mode"
            checked={learningMode === 'inherit'}
            onChange={() => update('memory_model', '')}
          />
          <div>
            <strong>Active Chat Model</strong>
            <small>Use the currently configured chat model at low effort.</small>
          </div>
        </label>

        <label className={`radio-card ${learningMode === 'custom' ? 'is-selected' : ''}`}>
          <input
            type="radio"
            name="learning-mode"
            checked={learningMode === 'custom'}
            onChange={() =>
              update(
                'memory_model',
                draft.memory_model && draft.memory_model !== 'off'
                  ? draft.memory_model
                  : 'gpt-6.2-sol',
              )
            }
          />
          <div>
            <strong>Dedicated Lightweight Model</strong>
            <small>Run background learning on a cheaper model ID.</small>
          </div>
        </label>
      </div>

      {learningMode !== 'off' && (
        <label className="form-field">
          <span>Learning Provider</span>
          <select
            value={draft.memory_provider ?? ''}
            onChange={(e) => update('memory_provider', e.target.value)}
          >
            <option value="">Follow active chat provider</option>
            {draft.memory_provider &&
              !modelProviders.some((p) => p.id === draft.memory_provider) && (
                <option value={draft.memory_provider}>
                  {draft.memory_provider} (custom)
                </option>
              )}
            {modelProviders.map((p) => (
              <option key={p.id} value={p.id}>
                {p.display_name} ({p.id})
              </option>
            ))}
          </select>
          <small>
            Optional provider override for background memory extraction.
          </small>
        </label>
      )}

      {learningMode === 'custom' && (
        <div className="form-grid-2">
          <div className="form-field">
            <span>Learning Model</span>
            <div className="settings-model-picker">
              <ModelPicker
                provider={resolveLearningProvider(draft)}
                model={draft.memory_model}
                running={false}
                catalogs={catalogs}
                providers={providerModules}
                loading={modelsLoading}
                onRefresh={onRefreshModels ?? (async () => {})}
                onSelect={async (providerId, modelId) => {
                  onSelectLearningModel(providerId, modelId)
                }}
              />
            </div>
            <small>
              Search live provider catalogs or set a custom model slug.
            </small>
          </div>

          <label className="form-field">
            <span>Learning Model ID</span>
            <input
              type="text"
              className="mono-input"
              value={draft.memory_model}
              onChange={(e) => update('memory_model', e.target.value)}
              placeholder="e.g. gpt-6.2-sol or gemini-helium-low"
            />
            <small>Direct model ID override saved to config.</small>
          </label>
        </div>
      )}
    </section>
  )
}
