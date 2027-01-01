import { useEffect, useMemo, useRef, useState, type CSSProperties } from 'react'
import { AlertCircle, ChevronDown, Cpu, RefreshCw, Search } from 'lucide-react'
import type { ModelInfo, ProviderCatalog, ProviderModuleView } from '../types'

interface ModelPickerProps {
  provider: string
  model: string
  running: boolean
  catalogs: ProviderCatalog[]
  providers?: ProviderModuleView[]
  loading: boolean
  onRefresh: () => Promise<void>
  onSelect: (providerId: string, modelId: string, defaultEffort?: string) => Promise<void>
}

function formatWindow(tokens?: number): string {
  if (!tokens) return ''
  if (tokens >= 1_000_000) return `${(tokens / 1_000_000).toFixed(1)}M`
  return `${Math.round(tokens / 1000)}k`
}

export function ModelPicker({
  provider,
  model,
  running,
  catalogs,
  providers = [],
  loading,
  onRefresh,
  onSelect,
}: ModelPickerProps) {
  const [open, setOpen] = useState(false)
  const [activeTab, setActiveTab] = useState<string>(provider || '')
  const [query, setQuery] = useState('')
  const [customModel, setCustomModel] = useState('')
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (provider) setActiveTab(provider)
  }, [provider])

  useEffect(() => {
    if (!open) return
    const onOutside = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) {
        setOpen(false)
      }
    }
    document.addEventListener('mousedown', onOutside)
    return () => document.removeEventListener('mousedown', onOutside)
  }, [open])

  const effectiveCatalogs = useMemo<ProviderCatalog[]>(() => {
    if (catalogs.length > 0) return catalogs
    return providers
      .filter((p) => p.capabilities?.models)
      .map((p) => ({
        id: p.id,
        display_name: p.display_name,
        available: p.auth_status?.configured ?? true,
        models: [],
      }))
  }, [catalogs, providers])

  const activeProviderMeta = useMemo(() => {
    const fromProviders = providers.find((p) => p.id === provider)
    const fromCatalogs = effectiveCatalogs.find((c) => c.id === provider)
    return {
      label: fromProviders?.display_name || fromCatalogs?.display_name || provider || 'Provider',
      accent: fromProviders?.accent,
    }
  }, [providers, effectiveCatalogs, provider])

  const currentCatalog = useMemo(() => {
    return (
      effectiveCatalogs.find((c) => c.id === activeTab) ??
      effectiveCatalogs[0]
    )
  }, [effectiveCatalogs, activeTab])

  const currentModelInfo = useMemo<ModelInfo | undefined>(() => {
    for (const cat of effectiveCatalogs) {
      if (cat.id === provider) {
        const found = (cat.models ?? []).find((m) => m.id === model)
        if (found) return found
      }
    }
    return undefined
  }, [effectiveCatalogs, provider, model])

  const filteredModels = useMemo(() => {
    const models = currentCatalog?.models ?? []
    const q = query.trim().toLowerCase()
    if (!q) return models
    return models.filter(
      (m) =>
        m.id.toLowerCase().includes(q) ||
        m.display_name.toLowerCase().includes(q),
    )
  }, [currentCatalog, query])

  const switchingProvider = (currentCatalog?.id ?? activeTab) !== provider

  const handlePick = async (targetProvider: string, modelId: string, defaultEffort?: string) => {
    const trimmed = modelId.trim()
    if (!trimmed) return
    setOpen(false)
    setQuery('')
    setCustomModel('')
    await onSelect(targetProvider, trimmed, defaultEffort)
  }

  return (
    <div className="popover-anchor" ref={ref}>
      <button
        type="button"
        className="topbar-pill model-trigger"
        onClick={() => setOpen((v) => !v)}
        title={`Provider: ${activeProviderMeta.label} · Model: ${model}`}
      >
        <Cpu size={14} />
        <span
          className="provider-chip"
          style={
            activeProviderMeta.accent
              ? ({ '--provider-accent': activeProviderMeta.accent } as CSSProperties)
              : undefined
          }
        >
          {activeProviderMeta.label}
        </span>
        <span className="model-trigger-name">
          {currentModelInfo?.display_name || model || 'Select model'}
        </span>
        <ChevronDown size={13} />
      </button>

      {open && (
        <div className="popover-panel model-popover">
          <div className="model-popover-header">
            <div className="provider-tabs" role="tablist">
              {effectiveCatalogs.map((cat) => (
                <button
                  key={cat.id}
                  type="button"
                  role="tab"
                  aria-selected={currentCatalog?.id === cat.id}
                  className={`provider-tab ${currentCatalog?.id === cat.id ? 'is-active' : ''}`}
                  onClick={() => setActiveTab(cat.id)}
                >
                  <span>{cat.display_name}</span>
                  <span className="provider-tab-count">{(cat.models ?? []).length}</span>
                </button>
              ))}
            </div>
            <button
              type="button"
              className="icon-btn-sm"
              onClick={() => void onRefresh()}
              disabled={loading}
              title="Refresh models from enabled providers"
            >
              <RefreshCw size={13} className={loading ? 'spin' : ''} />
            </button>
          </div>

          <div className="model-search-row">
            <Search size={13} className="model-search-icon" />
            <input
              type="text"
              placeholder={`Search ${currentCatalog?.display_name || ''} models…`}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
          </div>

          {switchingProvider && running && (
            <div className="model-notice">
              Stop or wait for the current turn before switching providers.
            </div>
          )}

          {currentCatalog?.error && (currentCatalog.models ?? []).length === 0 && (
            <div className="model-error-box">
              <AlertCircle size={14} />
              <span>{currentCatalog.error}</span>
            </div>
          )}

          <div className="model-list">
            {loading && filteredModels.length === 0 && (
              <div className="popover-empty">Loading live models…</div>
            )}
            {!loading && filteredModels.length === 0 && !currentCatalog?.error && (
              <div className="popover-empty">No matching models</div>
            )}
            {filteredModels.map((m) => {
              const isSelected = provider === currentCatalog.id && model === m.id
              return (
                <button
                  key={m.id}
                  type="button"
                  className={`model-option ${isSelected ? 'is-active' : ''}`}
                  disabled={switchingProvider && running}
                  onClick={() =>
                    void handlePick(currentCatalog.id, m.id, m.default_effort)
                  }
                >
                  <div className="model-option-main">
                    <span className="model-display">{m.display_name}</span>
                    <span className="model-slug">{m.id}</span>
                  </div>
                  <div className="model-option-meta">
                    {m.context_window ? (
                      <span className="model-ctx">{formatWindow(m.context_window)}</span>
                    ) : null}
                    {isSelected && <span className="active-check">●</span>}
                  </div>
                </button>
              )
            })}
          </div>

          <div className="popover-divider" />
          <form
            className="custom-model-form"
            onSubmit={(e) => {
              e.preventDefault()
              if (currentCatalog) {
                void handlePick(currentCatalog.id, customModel)
              }
            }}
          >
            <input
              type="text"
              placeholder={`Custom ${currentCatalog?.display_name || ''} model ID…`}
              value={customModel}
              onChange={(e) => setCustomModel(e.target.value)}
            />
            <button
              type="submit"
              disabled={!currentCatalog || !customModel.trim() || (switchingProvider && running)}
            >
              Set
            </button>
          </form>
        </div>
      )}
    </div>
  )
}
