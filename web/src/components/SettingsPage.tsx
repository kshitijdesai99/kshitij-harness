import { useEffect, useMemo, useState } from 'react'
import {
  Bot,
  Brain,
  Check,
  Code2,
  Cpu,
  GraduationCap,
  Layers,
  RotateCcw,
  Save,
  Shield,
} from 'lucide-react'
import { fetchConfig, fetchProviders, saveConfig } from '../api'
import type {
  ConfigPayload,
  HarnessConfig,
  ProviderCatalog,
  ProviderModuleView,
} from '../types'
import { AgentsSettings } from './settings/AgentsSettings'
import {
  applyLearningModelSelection,
  LearningSettings,
  resolveLearningProvider,
} from './settings/LearningSettings'
import { MemorySettings } from './settings/MemorySettings'
import { ModelSettings } from './settings/ModelSettings'
import { ProvidersSettings } from './settings/ProvidersSettings'
import { ShellSettings } from './settings/ShellSettings'

export { applyLearningModelSelection, resolveLearningProvider }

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
  const [showRaw, setShowRaw] = useState(false)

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

  if (loading || !draft || !payload) {
    return (
      <div className="page-shell">
        <div className="page-loading">Loading harness configuration…</div>
      </div>
    )
  }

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
              <ModelSettings
                draft={draft}
                defaultSystem={payload.defaults.system}
                catalogs={catalogs}
                providerModules={providerModules}
                modelProviders={modelProviders}
                update={update}
                onSelectProvider={(nextProvider, firstModel) =>
                  setDraft((prev) =>
                    prev
                      ? {
                          ...prev,
                          provider: nextProvider,
                          model: firstModel,
                        }
                      : prev,
                  )
                }
              />
            )}

            {section === 'providers' && (
              <ProvidersSettings
                draft={draft}
                providerModules={providerModules}
                importsSavedNotice={importsSavedNotice}
                onDismissImportsNotice={() => setImportsSavedNotice(false)}
                update={update}
                onProviderUpdated={(updatedView) =>
                  setProviderModules((prev) =>
                    prev.map((p) => (p.id === updatedView.id ? updatedView : p)),
                  )
                }
                onProvidersChanged={onProvidersChanged}
                onError={onError}
              />
            )}

            {section === 'shell' && (
              <ShellSettings
                draft={draft}
                defaultSafe={payload.defaults.safe}
                update={update}
              />
            )}

            {section === 'memory' && (
              <MemorySettings draft={draft} update={update} />
            )}

            {section === 'learning' && (
              <LearningSettings
                draft={draft}
                catalogs={catalogs}
                providerModules={providerModules}
                modelProviders={modelProviders}
                modelsLoading={modelsLoading}
                onRefreshModels={onRefreshModels}
                update={update}
                onSelectLearningModel={(providerId, modelId) =>
                  setDraft((prev) =>
                    prev
                      ? applyLearningModelSelection(prev, providerId, modelId)
                      : prev,
                  )
                }
              />
            )}

            {section === 'agents' && (
              <AgentsSettings draft={draft} update={update} />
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
