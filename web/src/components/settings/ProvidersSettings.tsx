import { useState, type CSSProperties } from 'react'
import {
  Check,
  ChevronDown,
  ChevronRight,
  KeyRound,
  ShieldAlert,
  ShieldCheck,
  X,
} from 'lucide-react'
import { saveProviderKey } from '../../api'
import {
  clearProviderImports,
  isImportChecked,
  isProviderEnabled,
  selectAllProviderImports,
  setProviderEnabled,
  toggleProviderImport,
} from '../../providerImports'
import type {
  EcosystemItem,
  HarnessConfig,
  ImportFacet,
  ProviderModuleView,
} from '../../types'

const FACET_LABELS: Record<ImportFacet, string> = {
  skills: 'Skills',
  plugins: 'Plugins',
  hooks: 'Hooks',
  rules: 'Rules',
  mcp: 'MCP',
}

interface ProvidersSettingsProps {
  draft: HarnessConfig
  providerModules: ProviderModuleView[]
  importsSavedNotice: boolean
  onDismissImportsNotice: () => void
  update: <K extends keyof HarnessConfig>(key: K, value: HarnessConfig[K]) => void
  onProviderUpdated: (updatedView: ProviderModuleView) => void
  onProvidersChanged?: () => void
  onError: (msg: string) => void
}

export function ProvidersSettings({
  draft,
  providerModules,
  importsSavedNotice,
  onDismissImportsNotice,
  update,
  onProviderUpdated,
  onProvidersChanged,
  onError,
}: ProvidersSettingsProps) {
  const [expandedFacets, setExpandedFacets] = useState<Record<string, boolean>>({})
  const [apiKeyInputs, setApiKeyInputs] = useState<Record<string, string>>({})
  const [savingKeyId, setSavingKeyId] = useState<string | null>(null)
  const [savedKeyId, setSavedKeyId] = useState<string | null>(null)

  const handleSaveApiKey = async (providerId: string) => {
    const rawKey = (apiKeyInputs[providerId] ?? '').trim()
    if (!rawKey) return
    setSavingKeyId(providerId)
    try {
      const updatedView = await saveProviderKey(providerId, rawKey)
      onProviderUpdated(updatedView)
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

  return (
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
            onClick={onDismissImportsNotice}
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
  )
}
