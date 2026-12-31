import { useEffect, useMemo, useState } from 'react'
import {
  Bot,
  Brain,
  Check,
  Code2,
  Cpu,
  GraduationCap,
  Plus,
  RotateCcw,
  Save,
  Shield,
  X,
} from 'lucide-react'
import { fetchConfig, saveConfig } from '../api'
import type { ConfigPayload, HarnessConfig, ProviderCatalog } from '../types'

interface SettingsPageProps {
  catalogs: ProviderCatalog[]
  initialSection?: SettingsSection
  onSaved?: () => void
  onError: (msg: string) => void
}

export type SettingsSection =
  | 'model'
  | 'shell'
  | 'memory'
  | 'learning'
  | 'agents'

const SECTIONS: { id: SettingsSection; label: string; icon: typeof Cpu }[] = [
  { id: 'model', label: 'Model & Provider', icon: Cpu },
  { id: 'shell', label: 'Shell & Approvals', icon: Shield },
  { id: 'memory', label: 'Memory & Retrieval', icon: Brain },
  { id: 'learning', label: 'Background Learning', icon: GraduationCap },
  { id: 'agents', label: 'Agents & Delegation', icon: Bot },
]

export function SettingsPage({
  catalogs,
  initialSection = 'model',
  onSaved,
  onError,
}: SettingsPageProps) {
  const [section, setSection] = useState<SettingsSection>(initialSection)
  const [payload, setPayload] = useState<ConfigPayload | null>(null)
  const [draft, setDraft] = useState<HarnessConfig | null>(null)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [savedToast, setSavedToast] = useState(false)
  const [newSafeCmd, setNewSafeCmd] = useState('')
  const [showRaw, setShowRaw] = useState(false)

  useEffect(() => {
    setSection(initialSection)
  }, [initialSection])

  useEffect(() => {
    let active = true
    setLoading(true)
    fetchConfig()
      .then((res) => {
        if (!active) return
        setPayload(res)
        setDraft(res.config)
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

  const providerCatalog = useMemo(() => {
    if (!draft) return undefined
    return catalogs.find((c) => c.id === draft.provider)
  }, [catalogs, draft?.provider])

  const selectedModelInfo = useMemo(() => {
    if (!draft || !providerCatalog) return undefined
    return providerCatalog.models.find((m) => m.id === draft.model)
  }, [providerCatalog, draft?.model])

  const efforts = useMemo(() => {
    if (selectedModelInfo?.supported_efforts?.length) {
      return selectedModelInfo.supported_efforts
    }
    return ['low', 'medium', 'high', 'xhigh', 'max']
  }, [selectedModelInfo])

  const update = <K extends keyof HarnessConfig>(key: K, value: HarnessConfig[K]) => {
    setDraft((prev) => (prev ? { ...prev, [key]: value } : prev))
  }

  const handleSave = async () => {
    if (!draft) return
    setSaving(true)
    try {
      const updated = await saveConfig(draft)
      setPayload(updated)
      setDraft(updated.config)
      setSavedToast(true)
      setTimeout(() => setSavedToast(false), 2200)
      onSaved?.()
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err))
    } finally {
      setSaving(false)
    }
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
                      <option value="codex">OpenAI (codex)</option>
                      <option value="antigravity">Antigravity (agy)</option>
                    </select>
                  </label>

                  <label className="form-field">
                    <span>Model ID</span>
                    {providerCatalog && providerCatalog.models.length > 0 ? (
                      <select
                        value={
                          providerCatalog.models.some((m) => m.id === draft.model)
                            ? draft.model
                            : '__custom__'
                        }
                        onChange={(e) => {
                          if (e.target.value !== '__custom__') {
                            update('model', e.target.value)
                          }
                        }}
                      >
                        {providerCatalog.models.map((m) => (
                          <option key={m.id} value={m.id}>
                            {m.display_name} ({m.id})
                          </option>
                        ))}
                        {!providerCatalog.models.some((m) => m.id === draft.model) && (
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

                  {draft.provider === 'codex' && (
                    <label className="form-field">
                      <span>Reasoning Effort (OpenAI)</span>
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
                        Enable on-demand native hosted search for OpenAI / Antigravity.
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
                            : 'gpt-6-luna',
                        )
                      }
                    />
                    <div>
                      <strong>Dedicated Lightweight Model</strong>
                      <small>Run background learning on a cheaper model ID.</small>
                    </div>
                  </label>
                </div>

                {learningMode === 'custom' && (
                  <label className="form-field">
                    <span>Learning Model ID</span>
                    <input
                      type="text"
                      className="mono-input"
                      value={draft.memory_model}
                      onChange={(e) => update('memory_model', e.target.value)}
                      placeholder="e.g. gpt-6-luna or gemini-helium-low"
                    />
                  </label>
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
