import { useEffect, useMemo, useState, type CSSProperties } from 'react'
import {
  Bot,
  Brain,
  Check,
  ChevronDown,
  ChevronRight,
  Code2,
  Cpu,
  GraduationCap,
  KeyRound,
  Layers,
  Plus,
  RotateCcw,
  Save,
  Shield,
  ShieldAlert,
  ShieldCheck,
  X,
} from 'lucide-react'
import { fetchConfig, fetchProviders, saveConfig, saveProviderKey } from '../api'
import { ModelPicker } from './ModelPicker'
import {
  clearProviderImports,
  isImportChecked,
  isProviderEnabled,
  selectAllProviderImports,
  setProviderEnabled,
  toggleProviderImport,
} from '../providerImports'
import type {
  ConfigPayload,
  EcosystemItem,
  HarnessConfig,
  ImportFacet,
  ProviderCatalog,
  ProviderModuleView,
} from '../types'

interface SettingsPageProps {
  catalogs: ProviderCatalog[]
  providers?: ProviderModuleView[]
  modelsLoading?: boolean
  onRefreshModels?: () => Promise<void>
  initialSection?: SettingsSection
  onSaved?: () => void
  onProvidersChanged?: () => void
  onError: (msg: string) => void
}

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

export type SettingsSection =
  | 'model'
  | 'providers'
  | 'shell'
  | 'memory'
  | 'learning'
  | 'agents'

const SECTIONS: { id: SettingsSection; label: string; icon: typeof Cpu }[] = [
  { id: 'model', label: 'Model & Provider', icon: Cpu },
  { id: 'providers', label: 'Providers & Imports', icon: Layers },
  { id: 'shell', label: 'Shell & Approvals', icon: Shield },
  { id: 'memory', label: 'Memory & Retrieval', icon: Brain },
  { id: 'learning', label: 'Background Learning', icon: GraduationCap },
  { id: 'agents', label: 'Agents & Delegation', icon: Bot },
]

const FACET_LABELS: Record<ImportFacet, string> = {
  skills: 'Skills',
  plugins: 'Plugins',
  hooks: 'Hooks',
  rules: 'Rules',
  mcp: 'MCP',
}

export function SettingsPage({
  catalogs,
  providers: initialProviders = [],
  modelsLoading = false,
  onRefreshModels,
  initialSection = 'model',
  onSaved,
  onProvidersChanged,
  onError,
}: SettingsPageProps) {
  const [section, setSection] = useState<SettingsSection>(initialSection)
  const [payload, setPayload] = useState<ConfigPayload | null>(null)
  const [draft, setDraft] = useState<HarnessConfig | null>(null)
  const [providerModules, setProviderModules] = useState<ProviderModuleView[]>(initialProviders)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [savedToast, setSavedToast] = useState(false)
  const [importsSavedNotice, setImportsSavedNotice] = useState(false)
  const [newSafeCmd, setNewSafeCmd] = useState('')
  const [showRaw, setShowRaw] = useState(false)
  const [expandedFacets, setExpandedFacets] = useState<Record<string, boolean>>({})
  const [apiKeyInputs, setApiKeyInputs] = useState<Record<string, string>>({})
  const [savingKeyId, setSavingKeyId] = useState<string | null>(null)
  const [savedKeyId, setSavedKeyId] = useState<string | null>(null)

  useEffect(() => {
    setSection(initialSection)
  }, [initialSection])

  useEffect(() => {
    if (initialProviders.length > 0 && providerModules.length === 0) {
      setProviderModules(initialProviders)
    }
  }, [initialProviders, providerModules.length])

  useEffect(() => {
    let active = true
    setLoading(true)
    Promise.all([
      fetchConfig(),
      fetchProviders().catch(() => initialProviders),
    ])
      .then(([cfgRes, provList]) => {
        if (!active) return
        setPayload(cfgRes)
        setDraft(cfgRes.config)
        setProviderModules(provList)
      })
      .catch((err) => onError(err instanceof Error ? err.message : String(err)))
      .finally(() => {
        if (active) setLoading(false)
      })
    return () => {
      active = false
    }
  }, [onError])

  const dirty = useMemo(() => {
    if (!payload || !draft) return false
    return JSON.stringify(payload.config) !== JSON.stringify(draft)
  }, [payload, draft])

  const modelProviders = useMemo(() => {
    const fromModules = providerModules
      .filter((p) => p.capabilities?.models)
      .map((p) => ({
        id: p.id,
        display_name: p.display_name,
        capabilities: p.capabilities,
      }))
    if (fromModules.length > 0) return fromModules
    return catalogs.map((c) => ({
      id: c.id,
      display_name: c.display_name,
      capabilities: undefined,
    }))
  }, [providerModules, catalogs])

  const selectedProviderMeta = useMemo(() => {
    if (!draft) return undefined
    return providerModules.find((p) => p.id === draft.provider)
  }, [providerModules, draft?.provider])

  const providerCatalog = useMemo(() => {
    if (!draft) return undefined
    return catalogs.find((c) => c.id === draft.provider)
  }, [catalogs, draft?.provider])

  const selectedModelInfo = useMemo(() => {
    if (!draft || !providerCatalog) return undefined
    return (providerCatalog.models ?? []).find((m) => m.id === draft.model)
  }, [providerCatalog, draft?.model])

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

  const update = <K extends keyof HarnessConfig>(key: K, value: HarnessConfig[K]) => {
    setDraft((prev) => (prev ? { ...prev, [key]: value } : prev))
  }

  const handleSave = async () => {
    if (!draft || !payload) return
    const providersChanged =
      JSON.stringify(payload.config.providers ?? {}) !== JSON.stringify(draft.providers ?? {})
    setSaving(true)
    try {
      const updated = await saveConfig(draft)
      setPayload(updated)
      setDraft(updated.config)
      setSavedToast(true)
      setTimeout(() => setSavedToast(false), 2600)
      if (providersChanged) {
        setImportsSavedNotice(true)
      }
      try {
        const refreshed = await fetchProviders()
        setProviderModules(refreshed)
      } catch {
        // keep existing providers if refresh fails
      }
      onSaved?.()
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err))
    } finally {
      setSaving(false)
    }
  }

  const handleSaveApiKey = async (providerId: string) => {
    const rawKey = (apiKeyInputs[providerId] ?? '').trim()
    if (!rawKey) return
    setSavingKeyId(providerId)
    try {
      const updatedView = await saveProviderKey(providerId, rawKey)
      setProviderModules((prev) =>
        prev.map((p) => (p.id === providerId ? updatedView : p)),
      )
      setApiKeyInputs((prev) => ({ ...prev, [providerId]: '' }))
      setSavedKeyId(providerId)
      setTimeout(() => {
        setSavedKeyId((cur) => (cur === providerId ? null : cur))
      }, 2400)
      onProvidersChanged?.()
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err))
    } finally {
      setSavingKeyId(null)
    }
  }

  const toggleFacetExpanded = (providerId: string, facet: ImportFacet) => {
    const key = `${providerId}:${facet}`
    setExpandedFacets((prev) => ({ ...prev, [key]: !prev[key] }))
  }

  const addSafeCommand = () => {
    const cmd = newSafeCmd.trim()
    if (!cmd || !draft) return
    const existing = draft.safe ?? []
    if (!existing.includes(cmd)) {
      update('safe', [...existing, cmd])
    }
    setNewSafeCmd('')
  }

  const removeSafeCommand = (cmd: string) => {
    if (!draft) return
    update(
      'safe',
      (draft.safe ?? []).filter((c) => c !== cmd),
    )
  }

  if (loading || !draft || !payload) {
    return (
      <div className="page-shell">
        <div className="page-loading">Loading harness configuration…</div>
      </div>
    )
  }

  const learningMode =
    draft.memory_model === 'off'
      ? 'off'
      : draft.memory_model === ''
        ? 'inherit'
        : 'custom'

  const hybridEnabled =
    draft.memory_hybrid !== null
      ? draft.memory_hybrid
      : Boolean(draft.memory_embedding_url && draft.memory_embedding_model)

  return (
    <div className="page-shell">
      <div className="settings-layout">
        <nav className="settings-nav" aria-label="Configuration sections">
          <div className="settings-nav-header">
            <h1>Harness Config</h1>
            <span className="mono-xs muted" title={payload.path}>
              ~/.kh/config.json
            </span>
          </div>

          <div className="settings-nav-list">
            {SECTIONS.map((s) => {
              const Icon = s.icon
              return (
                <button
                  key={s.id}
                  type="button"
                  className={`settings-nav-btn ${section === s.id ? 'is-active' : ''}`}
                  onClick={() => setSection(s.id)}
                >
                  <Icon size={15} />
                  <span>{s.label}</span>
                </button>
              )
            })}
          </div>

          <div className="settings-nav-footer">
            <button
              type="button"
              className="secondary-btn"
              onClick={() => setShowRaw((v) => !v)}
            >
              <Code2 size={14} />
              <span>{showRaw ? 'Hide JSON' : 'Inspect JSON'}</span>
            </button>
            <button
              type="button"
              className="secondary-btn"
              onClick={() => setDraft({ ...payload.defaults })}
              title="Reset draft fields to kh built-in defaults"
            >
              <RotateCcw size={14} />
              <span>Reset Defaults</span>
            </button>
          </div>
        </nav>

        <div className="settings-content">
          <div className="settings-save-bar">
            <div className="settings-save-status">
              {savedToast ? (
                <span className="status-ok-text">
                  <Check size={14} /> Saved and applied live
                </span>
              ) : dirty ? (
                <span className="status-warn-text">Unsaved changes</span>
              ) : (
                <span className="muted">All settings synced with {payload.path}</span>
              )}
            </div>
            <div className="settings-save-actions">
              {dirty && (
                <button
                  type="button"
                  className="secondary-btn"
                  onClick={() => setDraft(payload.config)}
                  disabled={saving}
                >
                  Discard
                </button>
              )}
              <button
                type="button"
                className="primary-btn"
                onClick={() => void handleSave()}
                disabled={saving || !dirty}
              >
                <Save size={14} />
                <span>{saving ? 'Saving…' : 'Save Changes'}</span>
              </button>
            </div>
          </div>

          <div className="settings-scroll">
            {section === 'model' && (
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
                        setDraft((prev) =>
                          prev
                            ? {
                                ...prev,
                                provider: nextProvider,
                                model: firstModel,
                              }
                            : prev,
                        )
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
                      onClick={() => update('system', payload.defaults.system)}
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
            )}

            {section === 'providers' && (
              <section className="settings-card">
                <h2>Providers &amp; Imports</h2>
                <p className="card-desc">
                  Enable or disable registered providers, configure write-only API keys, and
                  opt in to user-home skills, plugins, hooks, rules, and MCP servers. Every
                  user-home import starts unchecked by default.
                </p>

                {importsSavedNotice && (
                  <div className="provider-notice-banner" role="status">
                    <Check size={14} />
                    <span>
                      Provider import changes saved. <strong>Applies to new sessions.</strong>
                    </span>
                    <button
                      type="button"
                      className="icon-btn-sm"
                      onClick={() => setImportsSavedNotice(false)}
                      title="Dismiss notice"
                    >
                      <X size={12} />
                    </button>
                  </div>
                )}

                <div className="provider-cards-list">
                  {providerModules.map((mod) => {
                    const enabled = isProviderEnabled(draft.providers, mod.id)
                    const facets = mod.capabilities?.import_facets ?? []
                    const keyDraft = apiKeyInputs[mod.id] ?? ''
                    const accentStyle = mod.accent
                      ? ({ '--provider-accent': mod.accent } as CSSProperties)
                      : undefined

                    return (
                      <div
                        key={mod.id}
                        className={`provider-module-card ${enabled ? '' : 'is-disabled'}`}
                        style={accentStyle}
                      >
                        <div className="provider-module-header">
                          <div className="provider-module-identity">
                            <span className="provider-accent-dot" />
                            <div>
                              <div className="provider-module-title-row">
                                <h3>{mod.display_name}</h3>
                                <span className="provider-id-tag">{mod.id}</span>
                                <span
                                  className={`provider-auth-badge ${
                                    mod.auth_status?.configured ? 'is-ok' : 'is-missing'
                                  }`}
                                >
                                  {mod.auth_status?.configured ? 'Configured' : 'Not configured'}
                                </span>
                              </div>
                              <p className="provider-auth-detail">
                                {mod.auth_status?.detail || 'No auth details reported'}
                                {mod.auth_status?.source ? (
                                  <span className="mono-xs"> · {mod.auth_status.source}</span>
                                ) : null}
                              </p>
                            </div>
                          </div>

                          <label className="provider-enable-toggle">
                            <span>{enabled ? 'Enabled' : 'Disabled'}</span>
                            <input
                              type="checkbox"
                              checked={enabled}
                              onChange={(e) =>
                                update(
                                  'providers',
                                  setProviderEnabled(draft.providers, mod.id, e.target.checked),
                                )
                              }
                            />
                          </label>
                        </div>

                        {mod.auth_kind === 'api_key' && (
                          <div className="provider-key-box">
                            <div className="provider-key-header">
                              <KeyRound size={13} />
                              <span>API Key (write-only)</span>
                              {mod.env_var && (
                                <code className="provider-env-chip">{mod.env_var}</code>
                              )}
                              {savedKeyId === mod.id && (
                                <span className="status-ok-text">
                                  <Check size={12} /> Key saved
                                </span>
                              )}
                            </div>
                            <form
                              className="inline-add-row"
                              onSubmit={(e) => {
                                e.preventDefault()
                                void handleSaveApiKey(mod.id)
                              }}
                            >
                              <input
                                type="password"
                                autoComplete="off"
                                placeholder={`Enter ${mod.env_var || 'API key'}…`}
                                value={keyDraft}
                                onChange={(e) =>
                                  setApiKeyInputs((prev) => ({
                                    ...prev,
                                    [mod.id]: e.target.value,
                                  }))
                                }
                              />
                              <button
                                type="submit"
                                className="secondary-btn"
                                disabled={!keyDraft.trim() || savingKeyId === mod.id}
                              >
                                {savingKeyId === mod.id ? 'Saving…' : 'Save Key'}
                              </button>
                            </form>
                            <small className="muted">
                              Stored locally and never returned in API responses.
                            </small>
                          </div>
                        )}

                        {facets.length > 0 && (
                          <div className="provider-facets">
                            {facets.map((facet) => {
                              const items: EcosystemItem[] = mod.inventory?.[facet] ?? []
                              const selectedCount = items.filter((item) =>
                                isImportChecked(draft.providers, mod.id, facet, item.id),
                              ).length
                              const facetKey = `${mod.id}:${facet}`
                              const isExpanded = Boolean(expandedFacets[facetKey])

                              return (
                                <div key={facet} className="provider-facet-block">
                                  <button
                                    type="button"
                                    className="provider-facet-trigger"
                                    aria-expanded={isExpanded}
                                    onClick={() => toggleFacetExpanded(mod.id, facet)}
                                  >
                                    <span className="provider-facet-left">
                                      {isExpanded ? (
                                        <ChevronDown size={14} />
                                      ) : (
                                        <ChevronRight size={14} />
                                      )}
                                      <span className="provider-facet-name">
                                        {FACET_LABELS[facet]}
                                      </span>
                                    </span>
                                    <span className="provider-facet-count">
                                      {selectedCount} / {items.length} selected
                                    </span>
                                  </button>

                                  {isExpanded && (
                                    <div className="provider-facet-body">
                                      {items.length > 0 ? (
                                        <>
                                          <div className="provider-facet-actions">
                                            <button
                                              type="button"
                                              className="text-link-btn"
                                              onClick={() =>
                                                update(
                                                  'providers',
                                                  selectAllProviderImports(
                                                    draft.providers,
                                                    mod.id,
                                                    facet,
                                                    items,
                                                  ),
                                                )
                                              }
                                            >
                                              Select All
                                            </button>
                                            <span className="muted">·</span>
                                            <button
                                              type="button"
                                              className="text-link-btn"
                                              onClick={() =>
                                                update(
                                                  'providers',
                                                  clearProviderImports(
                                                    draft.providers,
                                                    mod.id,
                                                    facet,
                                                  ),
                                                )
                                              }
                                            >
                                              Clear
                                            </button>
                                          </div>

                                          <div className="provider-import-list">
                                            {items.map((item) => {
                                              const checked = isImportChecked(
                                                draft.providers,
                                                mod.id,
                                                facet,
                                                item.id,
                                              )
                                              const showTrust =
                                                facet === 'hooks' || Boolean(item.trust_id)
                                              const trustTarget = item.trust_id || item.id

                                              return (
                                                <label
                                                  key={item.id}
                                                  className="provider-import-row"
                                                >
                                                  <input
                                                    type="checkbox"
                                                    checked={checked}
                                                    onChange={() =>
                                                      update(
                                                        'providers',
                                                        toggleProviderImport(
                                                          draft.providers,
                                                          mod.id,
                                                          facet,
                                                          item.id,
                                                        ),
                                                      )
                                                    }
                                                  />
                                                  <div className="provider-import-meta">
                                                    <div className="provider-import-title">
                                                      <span>{item.name || item.id}</span>
                                                      {item.name && item.name !== item.id && (
                                                        <code className="provider-item-id">
                                                          {item.id}
                                                        </code>
                                                      )}
                                                      {showTrust && (
                                                        <span
                                                          className={`hook-trust-badge ${
                                                            item.trusted
                                                              ? 'is-trusted'
                                                              : 'is-untrusted'
                                                          }`}
                                                        >
                                                          {item.trusted ? (
                                                            <>
                                                              <ShieldCheck size={11} />
                                                              <span>Trusted</span>
                                                            </>
                                                          ) : (
                                                            <>
                                                              <ShieldAlert size={11} />
                                                              <span>Untrusted</span>
                                                            </>
                                                          )}
                                                        </span>
                                                      )}
                                                    </div>
                                                    {item.description && (
                                                      <small className="provider-import-desc">
                                                        {item.description}
                                                      </small>
                                                    )}
                                                    {item.path && (
                                                      <small className="mono-xs muted">
                                                        {item.path}
                                                      </small>
                                                    )}
                                                    {showTrust && !item.trusted && (
                                                      <div className="hook-trust-hint">
                                                        Trust via CLI:{' '}
                                                        <code>
                                                          kh plugins trust {trustTarget}
                                                        </code>
                                                      </div>
                                                    )}
                                                  </div>
                                                </label>
                                              )
                                            })}
                                          </div>
                                        </>
                                      ) : (
                                        <div className="provider-facet-empty">
                                          No {FACET_LABELS[facet].toLowerCase()} discovered.
                                        </div>
                                      )}
                                    </div>
                                  )}
                                </div>
                              )
                            })}
                          </div>
                        )}
                      </div>
                    )
                  })}
                </div>
              </section>
            )}

            {section === 'shell' && (
              <section className="settings-card">
                <h2>Shell &amp; Approvals</h2>
                <p className="card-desc">
                  Control command approval policy, execution timeouts, output truncation
                  limits, and the read-only safe command allowlist.
                </p>

                <label className="toggle-field">
                  <div>
                    <span className="toggle-title">Auto-approve Commands</span>
                    <small>
                      Automatically approve shell commands and MCP tools without prompting.
                    </small>
                  </div>
                  <input
                    type="checkbox"
                    checked={draft.auto}
                    onChange={(e) => update('auto', e.target.checked)}
                  />
                </label>

                <div className="form-grid-2">
                  <label className="form-field">
                    <span>Default Bash Timeout (seconds)</span>
                    <input
                      type="number"
                      min={1}
                      max={3600}
                      value={draft.timeout_sec}
                      onChange={(e) =>
                        update('timeout_sec', Math.max(1, Number(e.target.value) || 1))
                      }
                    />
                    <small>Per-command wall-clock limit before process-group kill.</small>
                  </label>

                  <label className="form-field">
                    <span>Command Output Cap (bytes)</span>
                    <input
                      type="number"
                      min={512}
                      max={1000000}
                      step={1000}
                      value={draft.output_cap}
                      onChange={(e) =>
                        update('output_cap', Math.max(512, Number(e.target.value) || 512))
                      }
                    />
                    <small>Maximum stdout/stderr bytes returned to the model per call.</small>
                  </label>
                </div>

                <div className="form-field">
                  <div className="field-label-row">
                    <span>Safe Commands (run without asking when Auto is off)</span>
                    <button
                      type="button"
                      className="text-link-btn"
                      onClick={() => update('safe', [...payload.defaults.safe])}
                    >
                      Restore defaults
                    </button>
                  </div>
                  <div className="chip-editor">
                    {(draft.safe ?? []).map((cmd) => (
                      <span key={cmd} className="cmd-chip">
                        <code>{cmd}</code>
                        <button
                          type="button"
                          onClick={() => removeSafeCommand(cmd)}
                          title={`Remove ${cmd}`}
                        >
                          <X size={11} />
                        </button>
                      </span>
                    ))}
                  </div>
                  <div className="inline-add-row">
                    <input
                      type="text"
                      placeholder='Add command or "cmd sub" (e.g. "go test")…'
                      value={newSafeCmd}
                      onChange={(e) => setNewSafeCmd(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') {
                          e.preventDefault()
                          addSafeCommand()
                        }
                      }}
                    />
                    <button
                      type="button"
                      className="secondary-btn"
                      onClick={addSafeCommand}
                      disabled={!newSafeCmd.trim()}
                    >
                      <Plus size={14} /> Add
                    </button>
                  </div>
                </div>
              </section>
            )}

            {section === 'memory' && (
              <section className="settings-card">
                <h2>Memory &amp; Retrieval</h2>
                <p className="card-desc">
                  Tune automatic memory recall budgets, candidate limits, and optional
                  local hybrid semantic + reranker services.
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
                    <span>Total Memory Budget (tokens)</span>
                    <input
                      type="number"
                      min={0}
                      max={32000}
                      value={draft.memory_max_tokens}
                      onChange={(e) =>
                        update('memory_max_tokens', Number(e.target.value) || 0)
                      }
                    />
                    <small>
                      Estimated as tokens × 4 chars ({draft.memory_max_tokens * 4} bytes).
                    </small>
                  </label>

                  <label className="form-field">
                    <span>Critical Memory Sub-budget (tokens)</span>
                    <input
                      type="number"
                      min={-1}
                      max={32000}
                      value={draft.critical_memory_max_tokens}
                      onChange={(e) =>
                        update('critical_memory_max_tokens', Number(e.target.value))
                      }
                    />
                    <small>0 = automatic half of total; -1 = disable critical section.</small>
                  </label>
                </div>

                <div className="form-grid-3">
                  <label className="form-field">
                    <span>Top Instructions</span>
                    <input
                      type="number"
                      min={0}
                      max={100}
                      value={draft.top_instructions}
                      onChange={(e) =>
                        update('top_instructions', Math.max(0, Number(e.target.value) || 0))
                      }
                    />
                  </label>
                  <label className="form-field">
                    <span>Top Gotchas</span>
                    <input
                      type="number"
                      min={0}
                      max={100}
                      value={draft.top_gotchas}
                      onChange={(e) =>
                        update('top_gotchas', Math.max(0, Number(e.target.value) || 0))
                      }
                    />
                  </label>
                  <label className="form-field">
                    <span>Top Knowledge (facts/decisions)</span>
                    <input
                      type="number"
                      min={0}
                      max={100}
                      value={draft.top_knowledge}
                      onChange={(e) =>
                        update('top_knowledge', Math.max(0, Number(e.target.value) || 0))
                      }
                    />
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
            )}

            {section === 'learning' && (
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
                            setDraft((prev) =>
                              prev
                                ? applyLearningModelSelection(prev, providerId, modelId)
                                : prev,
                            )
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

                <label className="form-field">
                  <span>Repo Summary Max Tokens</span>
                  <input
                    type="number"
                    min={100}
                    max={20000}
                    value={draft.summary_max_tokens}
                    onChange={(e) =>
                      update('summary_max_tokens', Math.max(100, Number(e.target.value) || 2500))
                    }
                  />
                  <small>
                    Budget for the rolling per-repo memory summary ({draft.summary_max_tokens * 4}{' '}
                    chars).
                  </small>
                </label>
              </section>
            )}

            {section === 'agents' && (
              <section className="settings-card">
                <h2>Agents &amp; Delegation</h2>
                <p className="card-desc">
                  Configure ecosystem-wide worker admission capacity and idle lifecycle for
                  headless spawned workers.
                </p>

                <div className="form-grid-2">
                  <label className="form-field">
                    <span>Max Live Agents (including root)</span>
                    <input
                      type="number"
                      min={1}
                      max={200}
                      value={draft.agents.max_live}
                      onChange={(e) =>
                        update('agents', {
                          ...draft.agents,
                          max_live: Math.max(1, Number(e.target.value) || 1),
                        })
                      }
                    />
                    <small>Shared across the root manager and all spawned descendants.</small>
                  </label>

                  <label className="form-field">
                    <span>Reusable Worker Idle Timeout (seconds)</span>
                    <input
                      type="number"
                      min={0}
                      max={3600}
                      value={draft.agents.idle_timeout_sec}
                      onChange={(e) =>
                        update('agents', {
                          ...draft.agents,
                          idle_timeout_sec: Math.max(0, Number(e.target.value) || 0),
                        })
                      }
                    />
                    <small>0 disables idle retirement for warm reusable workers.</small>
                  </label>
                </div>
              </section>
            )}

            {showRaw && (
              <section className="settings-card">
                <h3>Raw JSON Preview ({payload.path})</h3>
                <pre className="raw-json-pre">{JSON.stringify(draft, null, 2)}</pre>
              </section>
            )}
          </div>
        </div>
      </div>
    </div>
  )
}
