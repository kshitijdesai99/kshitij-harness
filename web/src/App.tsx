import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  Activity,
  AlertTriangle,
  ArrowDown,
  Bot,
  Brain,
  Check,
  Copy,
  FolderGit2,
  Info,
  Loader2,
  MessageSquare,
  Moon,
  PanelLeft,
  ShieldCheck,
  ShieldOff,
  SlidersHorizontal,
  Sparkles,
  Sun,
  X,
} from 'lucide-react'
import {
  cancelTurn,
  compactSession,
  deleteSession,
  fetchModels,
  fetchProviders,
  fetchState,
  forkSession,
  listSessions,
  newSession,
  resolveApproval,
  resumeSession,
  sendMessage,
  subscribeEvents,
  updateSettings,
} from './api'
import { ActivityGroup } from './components/ActivityGroup'
import { ActiveImportsBar } from './components/ActiveImportsBar'
import { ApprovalDock } from './components/ApprovalDock'
import { Composer } from './components/Composer'
import { MarkdownContent } from './components/MarkdownContent'
import { MemoryPage } from './components/MemoryPage'
import { ModelPicker } from './components/ModelPicker'
import { SessionsSidebar } from './components/SessionsSidebar'
import { SettingsPage, type SettingsSection } from './components/SettingsPage'
import { StatsPage } from './components/StatsPage'
import { WorkersDrawer } from './components/WorkersDrawer'
import type {
  ProviderCatalog,
  ProviderModuleView,
  SessionSummary,
  SSEEvent,
  StateSnapshot,
  TimelineItem,
  TurnStats,
} from './types'

function fmtTokens(n: number): string {
  if (n < 1000) return String(n)
  return `${(n / 1000).toFixed(1)}k`
}

function fmtSecs(ms: number): string {
  if (!ms) return '—'
  return `${(ms / 1000).toFixed(1)}s`
}

function folderName(cwd: string): string {
  if (!cwd) return 'workspace'
  const parts = cwd.split(/[\\/]/).filter(Boolean)
  return parts[parts.length - 1] || cwd
}

function formatActivity(activity?: string): string {
  if (!activity) return 'working'
  if (activity === 'tool') return 'running tool'
  return activity
}

function isActivityItem(item: TimelineItem): boolean {
  return (
    item.kind === 'tool' ||
    item.kind === 'hosted_action' ||
    item.kind === 'action'
  )
}

type GroupedTimelineEntry =
  | { type: 'single'; item: TimelineItem }
  | { type: 'activity'; key: string; items: TimelineItem[] }

function groupTimeline(timeline: TimelineItem[]): GroupedTimelineEntry[] {
  const entries: GroupedTimelineEntry[] = []
  for (const item of timeline) {
    if (isActivityItem(item)) {
      const prev = entries[entries.length - 1]
      if (prev && prev.type === 'activity') {
        prev.items.push(item)
      } else {
        entries.push({
          type: 'activity',
          key: `activity-${item.id}`,
          items: [item],
        })
      }
    } else {
      entries.push({ type: 'single', item })
    }
  }
  return entries
}

function applySSEEvent(prev: StateSnapshot | null, ev: SSEEvent): StateSnapshot | null {
  if (ev.type === 'state') {
    return ev.data as StateSnapshot
  }
  if (!prev) return prev

  switch (ev.type) {
    case 'status':
      return {
        ...prev,
        running: Boolean(ev.data?.running),
        activity: ev.data?.activity ?? '',
      }
    case 'item_upsert': {
      const item = ev.data as TimelineItem
      const list = prev.timeline ?? []
      const idx = list.findIndex((x) => x.id === item.id)
      const nextTimeline =
        idx >= 0
          ? list.map((x, i) => (i === idx ? item : x))
          : [...list, item]
      return { ...prev, timeline: nextTimeline }
    }
    case 'assistant_delta': {
      const { id, delta } = ev.data as { id: string; delta: string }
      const list = prev.timeline ?? []
      const idx = list.findIndex((x) => x.id === id)
      if (idx < 0) return prev
      const nextTimeline = [...list]
      nextTimeline[idx] = {
        ...nextTimeline[idx],
        text: (nextTimeline[idx].text || '') + delta,
        streaming: true,
      }
      return { ...prev, timeline: nextTimeline }
    }
    case 'approval_request': {
      const current = prev.pending_approvals ?? []
      const exists = current.some((a) => a.id === ev.data.id)
      if (exists) return prev
      return {
        ...prev,
        pending_approvals: [...current, ev.data],
      }
    }
    case 'approval_resolved':
      return {
        ...prev,
        pending_approvals: (prev.pending_approvals ?? []).filter((a) => a.id !== ev.data.id),
      }
    case 'stats':
      return {
        ...prev,
        last_stats: ev.data as TurnStats,
      }
    case 'workers':
      return {
        ...prev,
        workers: ev.data ?? [],
      }
    case 'session_title':
      if (ev.data?.id === prev.session_id && ev.data?.title) {
        return {
          ...prev,
          session_title: ev.data.title,
        }
      }
      return prev
    case 'memory_recall':
      return {
        ...prev,
        last_memory_used: Boolean(ev.data?.used),
        last_memory_bytes: Number(ev.data?.bytes || 0),
        last_memory_summary: String(ev.data?.summary || ''),
      }
    default:
      return prev
  }
}

type AppPage = 'chat' | 'memory' | 'stats' | 'settings'

function pageFromHash(): AppPage {
  const h = window.location.hash.replace(/^#\/?/, '')
  if (h === 'memory') return 'memory'
  if (h === 'stats') return 'stats'
  if (h === 'settings' || h === 'config') return 'settings'
  return 'chat'
}

export function App() {
  const [page, setPage] = useState<AppPage>(() => pageFromHash())
  const [settingsSection, setSettingsSection] = useState<SettingsSection>('model')
  const [state, setState] = useState<StateSnapshot | null>(null)
  const [sessions, setSessions] = useState<SessionSummary[]>([])
  const [sidebarOpen, setSidebarOpen] = useState<boolean>(() => window.innerWidth >= 900)
  const [connected, setConnected] = useState(false)
  const [statsLiveVersion, setStatsLiveVersion] = useState(0)
  const [toast, setToast] = useState<string | null>(null)
  const [workersOpen, setWorkersOpen] = useState(false)
  const [catalogs, setCatalogs] = useState<ProviderCatalog[]>([])
  const [providers, setProviders] = useState<ProviderModuleView[]>([])
  const [loadingModels, setLoadingModels] = useState(false)
  const [lightboxImage, setLightboxImage] = useState<string | null>(null)
  const [showJumpBottom, setShowJumpBottom] = useState(false)
  const [theme, setTheme] = useState<'dark' | 'light'>(() => {
    const saved = localStorage.getItem('kh-ui-theme')
    return saved === 'light' ? 'light' : 'dark'
  })

  const scrollRef = useRef<HTMLDivElement>(null)
  const pinnedToBottomRef = useRef(true)
  const buildIdRef = useRef<string | null>(null)

  const showError = useCallback((msg: string) => {
    setToast(msg)
  }, [])

  const navigate = useCallback((next: AppPage, section?: SettingsSection) => {
    if (section) setSettingsSection(section)
    setPage(next)
    const targetHash = next === 'chat' ? '#/' : `#/${next}`
    if (window.location.hash !== targetHash) {
      window.location.hash = targetHash
    }
  }, [])

  useEffect(() => {
    const onHash = () => setPage(pageFromHash())
    window.addEventListener('hashchange', onHash)
    return () => window.removeEventListener('hashchange', onHash)
  }, [])

  useEffect(() => {
    if (!toast) return
    const t = window.setTimeout(() => setToast(null), 5000)
    return () => window.clearTimeout(t)
  }, [toast])

  useEffect(() => {
    document.documentElement.setAttribute('data-theme', theme)
    localStorage.setItem('kh-ui-theme', theme)
  }, [theme])

  const loadModels = useCallback(async (refresh = false) => {
    setLoadingModels(true)
    try {
      const list = await fetchModels(refresh)
      setCatalogs(list)
    } catch {
      // keep existing catalog if refresh fails
    } finally {
      setLoadingModels(false)
    }
  }, [])

  const loadProviders = useCallback(async () => {
    try {
      const list = await fetchProviders()
      setProviders(list)
    } catch {
      // keep existing providers if fetch fails
    }
  }, [])

  const loadSessions = useCallback(async () => {
    try {
      const list = await listSessions()
      setSessions(list)
    } catch {
      // ignore transient error
    }
  }, [])

  useEffect(() => {
    fetchState()
      .then((snap) => {
        if (snap.build_id && !buildIdRef.current) {
          buildIdRef.current = snap.build_id
        }
        setState(snap)
      })
      .catch((err) => showError(err instanceof Error ? err.message : String(err)))
    void loadModels(false)
    void loadProviders()
    void loadSessions()
    return subscribeEvents(
      (ev) => {
        if (ev.type === 'sessions') {
          setSessions(ev.data ?? [])
          return
        }
        if (ev.type === 'state') {
          const nextBuildId = (ev.data as StateSnapshot | undefined)?.build_id
          if (nextBuildId) {
            if (buildIdRef.current && buildIdRef.current !== nextBuildId) {
              window.location.reload()
              return
            }
            if (!buildIdRef.current) {
              buildIdRef.current = nextBuildId
            }
          }
        }
        if (
          ev.type === 'stats' ||
          ev.type === 'workers' ||
          ev.type === 'memory_recall' ||
          ev.type === 'state'
        ) {
          setStatsLiveVersion((v) => v + 1)
        }
        setState((prev) => applySSEEvent(prev, ev))
      },
      (ok) => setConnected(ok),
    )
  }, [showError, loadModels, loadProviders, loadSessions])

  const scrollToBottom = useCallback((smooth = false) => {
    const el = scrollRef.current
    if (!el) return
    el.scrollTo({ top: el.scrollHeight, behavior: smooth ? 'smooth' : 'auto' })
    pinnedToBottomRef.current = true
    setShowJumpBottom(false)
  }, [])

  useEffect(() => {
    if (pinnedToBottomRef.current) {
      scrollToBottom(false)
    }
  }, [state?.timeline, state?.pending_approvals.length, scrollToBottom])

  const handleScroll = () => {
    const el = scrollRef.current
    if (!el) return
    const distance = el.scrollHeight - el.scrollTop - el.clientHeight
    const nearBottom = distance < 80
    pinnedToBottomRef.current = nearBottom
    setShowJumpBottom(!nearBottom)
  }

  const handleModelSelect = async (
    providerId: string,
    modelId: string,
    defaultEffort?: string,
  ) => {
    const trimmed = modelId.trim()
    if (!trimmed) return
    try {
      const patch: { provider?: string; model: string; effort?: string } = {
        provider: providerId,
        model: trimmed,
      }
      if (defaultEffort) {
        patch.effort = defaultEffort
      }
      const snap = await updateSettings(patch)
      setState(snap)
    } catch (err) {
      showError(err instanceof Error ? err.message : String(err))
    }
  }

  const supportedEfforts = useMemo(() => {
    if (!state?.provider_capabilities?.effort) return []
    for (const cat of catalogs) {
      if (cat.id === state?.provider) {
        const found = (cat.models ?? []).find((m) => m.id === state?.model)
        if (found?.supported_efforts?.length) {
          return found.supported_efforts
        }
      }
    }
    const levels = state.provider_capabilities.effort_levels
    return levels && levels.length > 0 ? levels : ['low', 'medium', 'high']
  }, [catalogs, state?.provider, state?.model, state?.provider_capabilities])

  const handleEffortChange = async (effort: string) => {
    try {
      const snap = await updateSettings({ effort })
      setState(snap)
    } catch (err) {
      showError(err instanceof Error ? err.message : String(err))
    }
  }

  const handleAutoToggle = async () => {
    if (!state) return
    try {
      const snap = await updateSettings({ auto: !state.auto })
      setState(snap)
    } catch (err) {
      showError(err instanceof Error ? err.message : String(err))
    }
  }

  const liveWorkersCount = useMemo(() => {
    if (!state?.workers) return 0
    return state.workers.filter(
      (w) =>
        w.parent_id &&
        ['reserved', 'starting', 'running', 'idle', 'stopping'].includes(w.state),
    ).length
  }, [state?.workers])

  const totalWorkersCount = useMemo(() => {
    if (!state?.workers) return 0
    return state.workers.filter((w) => w.parent_id).length
  }, [state?.workers])

  const hasConversation = useMemo(() => {
    if (!state?.timeline) return false
    return state.timeline.some(
      (i) => i.kind === 'user' || i.kind === 'assistant' || i.kind === 'tool',
    )
  }, [state?.timeline])

  const contextPct = useMemo(() => {
    const stats = state?.last_stats
    if (!stats || !stats.window_tokens || !stats.context_tokens) return null
    return Math.min(100, Math.round((stats.context_tokens / stats.window_tokens) * 100))
  }, [state?.last_stats])

  const groupedTimeline = useMemo(
    () => groupTimeline(state?.timeline ?? []),
    [state?.timeline],
  )

  return (
    <div className="app-root">
      <header className="topbar">
        <div className="topbar-left">
          {page === 'chat' && (
            <button
              type="button"
              className={`icon-btn ${sidebarOpen ? 'is-active-btn' : ''}`}
              onClick={() => setSidebarOpen((v) => !v)}
              title={sidebarOpen ? 'Hide sessions sidebar' : 'Show sessions sidebar'}
            >
              <PanelLeft size={15} />
            </button>
          )}

          <div className="brand">
            <span className="brand-mark">kh</span>
            <span
              className={`conn-dot ${connected ? 'is-online' : 'is-offline'}`}
              title={connected ? 'Connected to kh' : 'Reconnecting…'}
            />
          </div>

          <nav className="page-nav" aria-label="Workspace pages">
            <button
              type="button"
              className={`page-nav-btn ${page === 'chat' ? 'is-active' : ''}`}
              onClick={() => navigate('chat')}
            >
              <MessageSquare size={13} />
              <span>Chat</span>
            </button>
            <button
              type="button"
              className={`page-nav-btn memory-nav-btn ${page === 'memory' ? 'is-active' : ''} ${state?.last_memory_used ? 'memory-glow' : ''}`}
              onClick={() => navigate('memory')}
              title={
                state?.last_memory_used
                  ? `Memory active (${state.last_memory_bytes} bytes recalled) — ${state.last_memory_summary || 'Click to inspect'}`
                  : 'Memory & Learning (no memory recalled on last turn)'
              }
            >
              <Brain size={14} className="memory-brain-icon" />
              <span>Memory</span>
              {state?.last_memory_used && <span className="memory-glow-dot" />}
            </button>
            <button
              type="button"
              className={`page-nav-btn ${page === 'stats' ? 'is-active' : ''}`}
              onClick={() => navigate('stats')}
            >
              <Activity size={13} />
              <span>Stats</span>
            </button>
            <button
              type="button"
              className={`page-nav-btn ${page === 'settings' ? 'is-active' : ''}`}
              onClick={() => navigate('settings')}
            >
              <SlidersHorizontal size={13} />
              <span>Config</span>
            </button>
          </nav>

          <div className="workspace-chip" title={state?.cwd || ''}>
            <FolderGit2 size={14} />
            <span className="workspace-name">{folderName(state?.cwd || '')}</span>
            {state?.git_branch && (
              <span className="branch-tag">{state.git_branch}</span>
            )}
          </div>
        </div>
        <ActiveImportsBar imports={state?.active_imports} />

        <div className="topbar-right">
          {/* Provider & Model Selector */}
          <ModelPicker
            provider={state?.provider || ''}
            model={state?.model || ''}
            running={Boolean(state?.running)}
            catalogs={catalogs}
            providers={providers}
            loading={loadingModels}
            onRefresh={() => loadModels(true)}
            onSelect={handleModelSelect}
          />

          {/* Reasoning Effort (gated on provider capabilities) */}
          {state?.provider_capabilities?.effort && supportedEfforts.length > 0 && (
              <select
                className="effort-select"
                aria-label="Reasoning effort"
                value={
                  supportedEfforts.includes(state?.effort || '')
                    ? state?.effort
                    : supportedEfforts[0]
                }
                onChange={(e) => void handleEffortChange(e.target.value)}
                title="Reasoning effort"
              >
                {supportedEfforts.map((level) => (
                  <option key={level} value={level}>
                    Effort: {level}
                  </option>
                ))}
              </select>
            )}

          {/* Auto-approve toggle */}
          <button
            type="button"
            className={`auto-pill ${state?.auto ? 'is-on' : 'is-off'}`}
            onClick={() => void handleAutoToggle()}
            title={
              state?.auto
                ? 'Automatic command approval is ON — click to require confirmation'
                : 'Commands require confirmation — click to enable Auto-approve'
            }
          >
            {state?.auto ? <ShieldCheck size={14} /> : <ShieldOff size={14} />}
            <span>{state?.auto ? 'Auto' : 'Ask'}</span>
          </button>

          {/* Headless Workers Drawer Toggle */}
          <button
            type="button"
            className={`topbar-pill workers-pill ${liveWorkersCount > 0 ? 'has-live' : ''} ${workersOpen ? 'is-open' : ''}`}
            onClick={() => setWorkersOpen((v) => !v)}
            title="Inspect headless workers"
          >
            <Bot size={14} />
            <span>
              {liveWorkersCount > 0
                ? `${liveWorkersCount} active`
                : totalWorkersCount > 0
                  ? `${totalWorkersCount} workers`
                  : 'Workers'}
            </span>
          </button>

          {/* Theme toggle */}
          <button
            type="button"
            className="icon-btn"
            onClick={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}
            title={`Switch to ${theme === 'dark' ? 'light' : 'dark'} theme`}
          >
            {theme === 'dark' ? <Sun size={15} /> : <Moon size={15} />}
          </button>
        </div>
      </header>

      <div className="workspace-body">
        {toast && (
          <div className="toast-banner" role="alert">
            <AlertTriangle size={15} />
            <span>{toast}</span>
            <button
              type="button"
              className="icon-btn-sm"
              onClick={() => setToast(null)}
            >
              <X size={14} />
            </button>
          </div>
        )}

        {page === 'settings' ? (
          <SettingsPage
            catalogs={catalogs}
            providers={providers}
            modelsLoading={loadingModels}
            onRefreshModels={() => loadModels(true)}
            initialSection={settingsSection}
            onSaved={() => {
              fetchState().then(setState).catch(() => {})
              void loadProviders()
              void loadModels(true)
            }}
            onProvidersChanged={() => {
              void loadProviders()
              void loadModels(true)
            }}
            onError={showError}
          />
        ) : page === 'memory' ? (
          <MemoryPage
            onOpenSettings={(sec) => navigate('settings', sec)}
            onError={showError}
          />
        ) : page === 'stats' ? (
          <StatsPage
            onError={showError}
            liveVersion={statsLiveVersion}
            connected={connected}
          />
        ) : (
          <>
            <SessionsSidebar
              open={sidebarOpen}
              sessions={sessions}
              running={Boolean(state?.running)}
              hasConversation={hasConversation}
              onNew={async () => {
                try {
                  setState(await newSession())
                  await loadSessions()
                } catch (err) {
                  showError(err instanceof Error ? err.message : String(err))
                }
              }}
              onResume={async (id) => {
                try {
                  setState(await resumeSession(id))
                  await loadSessions()
                } catch (err) {
                  showError(err instanceof Error ? err.message : String(err))
                }
              }}
              onDelete={async (id) => {
                try {
                  setState(await deleteSession(id))
                  await loadSessions()
                } catch (err) {
                  showError(err instanceof Error ? err.message : String(err))
                }
              }}
              onFork={async () => {
                try {
                  setState(await forkSession())
                  await loadSessions()
                } catch (err) {
                  showError(err instanceof Error ? err.message : String(err))
                }
              }}
              onCompact={async () => {
                try {
                  await compactSession()
                } catch (err) {
                  showError(err instanceof Error ? err.message : String(err))
                }
              }}
            />

            <main className="chat-main">
          <div className="timeline-scroll" ref={scrollRef} onScroll={handleScroll}>
            <div className="timeline-container">
              {!hasConversation && (
                <section className="welcome-card">
                  <div className="welcome-badge">
                    <Sparkles size={14} />
                    <span>kh workbench</span>
                  </div>
                  <h1>What are we building?</h1>
                  <p className="welcome-sub">
                    Full streaming Markdown, live mid-turn steering, interactive tool
                    approvals, image paste, and tmux-free headless agent delegation —
                    running directly from your Go harness.
                  </p>
                </section>
              )}

              {groupedTimeline.map((entry) =>
                entry.type === 'activity' ? (
                  <ActivityGroup key={entry.key} items={entry.items} />
                ) : (
                  <TimelineRow
                    key={entry.item.id}
                    item={entry.item}
                    onImageClick={(src) => setLightboxImage(src)}
                  />
                ),
              )}

              {state?.running &&
                (state.timeline ?? [])[(state.timeline ?? []).length - 1]?.kind !== 'assistant' && (
                  <div className="thinking-row">
                    <Loader2 size={14} className="spin" />
                    <span>{formatActivity(state.activity)}…</span>
                  </div>
                )}
            </div>
          </div>

          {showJumpBottom && (
            <button
              type="button"
              className="jump-bottom-btn"
              onClick={() => scrollToBottom(true)}
            >
              <ArrowDown size={14} />
              <span>Latest</span>
            </button>
          )}

          <div className="composer-dock">
            <div className="composer-dock-inner">
              <ApprovalDock
                approvals={state?.pending_approvals ?? []}
                onDecide={async (id, approved, note) => {
                  try {
                    await resolveApproval(id, approved, note)
                  } catch (err) {
                    showError(err instanceof Error ? err.message : String(err))
                  }
                }}
              />

              {/* Status & Metrics Bar */}
              {(state?.running || state?.last_stats) && (
                <div className="status-strip">
                  {state.running ? (
                    <div className="status-live">
                      <Loader2 size={12} className="spin" />
                      <span>{formatActivity(state.activity)}</span>
                      <span className="status-sep">·</span>
                      <span className="muted">Type below to steer live</span>
                    </div>
                  ) : (
                    state.last_stats && (
                      <div className="metrics-row">
                        <span>
                          {fmtTokens(
                            Math.max(
                              0,
                              state.last_stats.in_tokens - state.last_stats.cached_tokens,
                            ),
                          )}{' '}
                          in
                          {state.last_stats.cached_tokens > 0 &&
                            ` (+${fmtTokens(state.last_stats.cached_tokens)} cached)`}
                        </span>
                        <span className="status-sep">·</span>
                        <span>
                          {fmtTokens(state.last_stats.out_tokens)} out
                          {state.last_stats.think_tokens > 0 &&
                            ` (${fmtTokens(state.last_stats.think_tokens)} think)`}
                        </span>
                        <span className="status-sep">·</span>
                        <span>
                          TTFT {fmtSecs(state.last_stats.ttft_ms)} /{' '}
                          {fmtSecs(state.last_stats.elapsed_ms)}
                        </span>
                      </div>
                    )
                  )}

                  {contextPct !== null && state?.last_stats && (
                    <div
                      className="context-meter"
                      title={`Context: ${fmtTokens(state.last_stats.context_tokens)} / ${fmtTokens(state.last_stats.window_tokens)} (${contextPct}%)`}
                    >
                      <span className="context-label">
                        {fmtTokens(state.last_stats.context_tokens)} /{' '}
                        {fmtTokens(state.last_stats.window_tokens)} ({contextPct}%)
                      </span>
                      <div className="context-bar">
                        <div
                          className={`context-fill ${contextPct >= 80 ? 'is-high' : ''}`}
                          style={{ width: `${contextPct}%` }}
                        />
                      </div>
                    </div>
                  )}
                </div>
              )}

              <Composer
                running={Boolean(state?.running)}
                projectCommands={state?.project_commands}
                onSend={async (text, imageDataUrl) => {
                  pinnedToBottomRef.current = true
                  await sendMessage(text, imageDataUrl)
                }}
                onCancel={async () => {
                  try {
                    await cancelTurn()
                  } catch (err) {
                    showError(err instanceof Error ? err.message : String(err))
                  }
                }}
                onError={showError}
              />
            </div>
          </div>
        </main>

            <WorkersDrawer
              open={workersOpen}
              workers={state?.workers ?? []}
              onClose={() => setWorkersOpen(false)}
              onError={showError}
            />
          </>
        )}
      </div>

      {lightboxImage && (
        <div
          className="lightbox-backdrop"
          onClick={() => setLightboxImage(null)}
          role="dialog"
          aria-modal="true"
        >
          <img src={lightboxImage} alt="Full size attachment" className="lightbox-img" />
        </div>
      )}
    </div>
  )
}

function TimelineRow({
  item,
  onImageClick,
}: {
  item: TimelineItem
  onImageClick: (src: string) => void
}) {
  switch (item.kind) {
    case 'user':
      return (
        <div className="msg-user-row">
          <div className="msg-user-bubble">
            {item.loaded_skill && (
              <span className="msg-loaded-skill">
                <Sparkles size={13} aria-hidden="true" />
                Skill loaded · /{item.loaded_skill}
              </span>
            )}
            {item.image_preview && (
              <button
                type="button"
                className="msg-image-btn"
                onClick={() => onImageClick(item.image_preview!)}
              >
                <img
                  src={item.image_preview}
                  alt="Attached"
                  className="msg-image-preview"
                />
              </button>
            )}
            <div className="msg-user-text">{item.text}</div>
          </div>
        </div>
      )

    case 'commentary':
      return (
        <div className="msg-commentary">
          <MarkdownContent
            content={item.text || ''}
            streaming={item.streaming}
            onImageClick={onImageClick}
          />
        </div>
      )

    case 'assistant':
      return (
        <div className="msg-assistant">
          <MarkdownContent
            content={item.text || ''}
            streaming={item.streaming}
            onImageClick={onImageClick}
          />
          {!item.streaming && item.text && (
            <CopyMarkdownButton text={item.text} />
          )}
        </div>
      )

    case 'notice': {
      const txt = item.text || ''
      if (
        txt.startsWith('Memory search:') ||
        txt.startsWith('(context)') ||
        txt.startsWith('(project config)')
      ) {
        return null
      }
      return (
        <div className="inline-pill pill-notice">
          <Info size={13} />
          <span>{txt}</span>
        </div>
      )
    }

    case 'warning':
      return (
        <div className="inline-pill pill-warning">
          <AlertTriangle size={13} />
          <span>{item.text}</span>
        </div>
      )

    case 'error':
      return (
        <div className="error-card">
          <AlertTriangle size={15} />
          <span>{item.text}</span>
        </div>
      )

    case 'agent_result':
      return (
        <div className="agent-result-card">
          <div className="agent-result-header">
            <Bot size={15} />
            <span className="agent-result-name">
              Worker result — {item.agent_name}
              {item.task_id ? ` (${item.task_id})` : ''}
            </span>
            {item.truncated && <span className="agent-truncated">truncated</span>}
          </div>
          {item.task && (
            <details className="agent-task-details">
              <summary>Assigned task</summary>
              <pre>{item.task}</pre>
            </details>
          )}
          <div className="agent-result-body">
            <MarkdownContent
              content={item.conclusion || '_No final conclusion reported._'}
              onImageClick={onImageClick}
            />
          </div>
        </div>
      )

    default:
      return null
  }
}

function CopyMarkdownButton({ text }: { text: string }) {
  const [copied, setCopied] = useState(false)
  const timerRef = useRef<number | null>(null)

  useEffect(() => {
    return () => {
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current)
      }
    }
  }, [])

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current)
      }
      timerRef.current = window.setTimeout(() => {
        setCopied(false)
        timerRef.current = null
      }, 1800)
    } catch {
      // ignore clipboard errors
    }
  }

  return (
    <div className="msg-actions">
      <button
        type="button"
        className={`copy-md-btn ${copied ? 'is-copied' : ''}`}
        onClick={() => void handleCopy()}
        title={copied ? 'Copied' : 'Copy markdown'}
        aria-label={copied ? 'Copied' : 'Copy markdown'}
      >
        {copied ? <Check size={13} /> : <Copy size={13} />}
        {copied && <span>Copied</span>}
      </button>
    </div>
  )
}
