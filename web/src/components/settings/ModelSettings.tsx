import { useMemo } from 'react'
import type {
  HarnessConfig,
  ProviderCatalog,
  ProviderModuleView,
} from '../../types'

interface ModelSettingsProps {
  draft: HarnessConfig
  defaultSystem: string
  catalogs: ProviderCatalog[]
  providerModules: ProviderModuleView[]
  modelProviders: Array<{ id: string; display_name: string }>
  update: <K extends keyof HarnessConfig>(key: K, value: HarnessConfig[K]) => void
  onSelectProvider: (nextProvider: string, firstModel: string) => void
}

export function ModelSettings({
  draft,
  defaultSystem,
  catalogs,
  providerModules,
  modelProviders,
  update,
  onSelectProvider,
}: ModelSettingsProps) {
  const selectedProviderMeta = useMemo(
    () => providerModules.find((p) => p.id === draft.provider),
    [providerModules, draft.provider],
  )

  const providerCatalog = useMemo(
    () => catalogs.find((c) => c.id === draft.provider),
    [catalogs, draft.provider],
  )

  const selectedModelInfo = useMemo(() => {
    if (!providerCatalog) return undefined
    return (providerCatalog.models ?? []).find((m) => m.id === draft.model)
  }, [providerCatalog, draft.model])

  const supportsEffort = Boolean(selectedProviderMeta?.capabilities?.effort)

  const efforts = useMemo(() => {
    if (selectedModelInfo?.supported_efforts?.length) {
      return selectedModelInfo.supported_efforts
    }
    const levels = selectedProviderMeta?.capabilities?.effort_levels
    if (levels && levels.length > 0) {
      return levels
    }
    return ['low', 'medium', 'high']
  }, [selectedModelInfo, selectedProviderMeta])

  return (
    <section className="settings-card">
      <h2>Model &amp; Provider</h2>
      <p className="card-desc">
        Choose the default provider, model, hosted web search, connection idle
        timeout, and system instructions.
      </p>

      <div className="form-grid-2">
        <label className="form-field">
          <span>Provider</span>
          <select
            value={draft.provider}
            onChange={(e) => {
              const nextProvider = e.target.value
              const cat = catalogs.find((c) => c.id === nextProvider)
              const firstModel = cat?.models?.[0]?.id || draft.model
              onSelectProvider(nextProvider, firstModel)
            }}
          >
            {modelProviders.map((p) => (
              <option key={p.id} value={p.id}>
                {p.display_name} ({p.id})
              </option>
            ))}
            {!modelProviders.some((p) => p.id === draft.provider) && draft.provider && (
              <option value={draft.provider}>{draft.provider}</option>
            )}
          </select>
        </label>

        <label className="form-field">
          <span>Model ID</span>
          {providerCatalog && (providerCatalog.models ?? []).length > 0 ? (
            <select
              value={
                (providerCatalog.models ?? []).some((m) => m.id === draft.model)
                  ? draft.model
                  : '__custom__'
              }
              onChange={(e) => {
                if (e.target.value !== '__custom__') {
                  update('model', e.target.value)
                }
              }}
            >
              {(providerCatalog.models ?? []).map((m) => (
                <option key={m.id} value={m.id}>
                  {m.display_name} ({m.id})
                </option>
              ))}
              {!(providerCatalog.models ?? []).some((m) => m.id === draft.model) && (
                <option value="__custom__">Custom: {draft.model}</option>
              )}
            </select>
          ) : (
            <input
              type="text"
              value={draft.model}
              onChange={(e) => update('model', e.target.value)}
            />
          )}
        </label>
      </div>

      <div className="form-grid-2">
        <label className="form-field">
          <span>Custom / Override Model Slug</span>
          <input
            type="text"
            className="mono-input"
            value={draft.model}
            onChange={(e) => update('model', e.target.value)}
          />
        </label>

        {supportsEffort && (
          <label className="form-field">
            <span>
              Reasoning Effort ({selectedProviderMeta?.display_name || draft.provider})
            </span>
            <select
              value={draft.effort}
              onChange={(e) => update('effort', e.target.value)}
            >
              {efforts.map((lvl) => (
                <option key={lvl} value={lvl}>
                  {lvl}
                </option>
              ))}
            </select>
          </label>
        )}
      </div>

      <div className="form-grid-2">
        <label className="form-field">
          <span>Model Idle Timeout (seconds)</span>
          <input
            type="number"
            min={10}
            max={3600}
            value={draft.model_idle_timeout_sec}
            onChange={(e) =>
              update('model_idle_timeout_sec', Number(e.target.value) || 120)
            }
          />
          <small>Silence timeout while waiting for stream headers/chunks.</small>
        </label>

        <label className="toggle-field">
          <div>
            <span className="toggle-title">Hosted Web Search</span>
            <small>
              Enable on-demand native hosted search when supported by the active
              provider.
            </small>
          </div>
          <input
            type="checkbox"
            checked={draft.web_search}
            onChange={(e) => update('web_search', e.target.checked)}
          />
        </label>
      </div>

      <div className="form-field">
        <div className="field-label-row">
          <span>System Instructions</span>
          <button
            type="button"
            className="text-link-btn"
            onClick={() => update('system', defaultSystem)}
          >
            Restore default prompt
          </button>
        </div>
        <textarea
          rows={8}
          className="mono-textarea"
          value={draft.system}
          onChange={(e) => update('system', e.target.value)}
        />
        <small>
          Kept concise and stable so prompt caching stays warm across sessions (
          {draft.system.length} chars).
        </small>
      </div>
    </section>
  )
}
