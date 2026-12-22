import { useEffect, useMemo, useRef, useState } from 'react'
import { AlertCircle, ChevronDown, Cpu, RefreshCw, Search } from 'lucide-react'
import type { ModelInfo, ProviderCatalog } from '../types'

interface ModelPickerProps {
  provider: string
  model: string
  running: boolean
  catalogs: ProviderCatalog[]
  loading: boolean
  onRefresh: () => Promise<void>
  onSelect: (providerId: string, modelId: string, defaultEffort?: string) => Promise<void>
}

function providerLabel(id: string): string {
  switch (id) {
    case 'codex':
    case 'openai':
      return 'OpenAI'
    case 'antigravity':
    case 'agy':
      return 'Antigravity'
    default:
      return id || 'OpenAI'
  }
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
  loading,
  onRefresh,
  onSelect,
}: ModelPickerProps) {
  const [open, setOpen] = useState(false)
  const [activeTab, setActiveTab] = useState<string>(provider || 'codex')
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
    return [
      { id: 'codex', display_name: 'OpenAI', available: true, models: [] },
      { id: 'antigravity', display_name: 'Antigravity', available: true, models: [] },
    ]
  }, [catalogs])

  const currentCatalog = useMemo(() => {
    return (
      effectiveCatalogs.find((c) => c.id === activeTab) ??
      effectiveCatalogs[0]
    )
  }, [effectiveCatalogs, activeTab])

  const currentModelInfo = useMemo<ModelInfo | undefined>(() => {
    for (const cat of effectiveCatalogs) {
      if (cat.id === provider) {
        const found = cat.models.find((m) => m.id === model)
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

  const switchingProvider = activeTab !== provider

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
        title={`Provider: ${providerLabel(provider)} · Model: ${model}`}
      >
        <Cpu size={14} />
        <span className={`provider-chip provider-${provider === 'antigravity' ? 'agy' : 'openai'}`}>
          {providerLabel(provider)}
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
                  aria-selected={activeTab === cat.id}
                  className={`provider-tab ${activeTab === cat.id ? 'is-active' : ''}`}
                  onClick={() => setActiveTab(cat.id)}
                >
                  <span>{cat.display_name}</span>
                  <span className="provider-tab-count">{cat.models.length}</span>
                </button>
              ))}
            </div>
            <button
              type="button"
              className="icon-btn-sm"
              onClick={() => void onRefresh()}
              disabled={loading}
              title="Refresh models from OpenAI and Antigravity"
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

          {currentCatalog?.error && currentCatalog.models.length === 0 && (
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
              void handlePick(currentCatalog.id, customModel)
            }}
          >
            <input
              type="text"
              placeholder={`Custom ${currentCatalog?.display_name} model ID…`}
              value={customModel}
              onChange={(e) => setCustomModel(e.target.value)}
            />
            <button
              type="submit"
              disabled={!customModel.trim() || (switchingProvider && running)}
            >
              Set
            </button>
          </form>
        </div>
      )}
    </div>
  )
}
