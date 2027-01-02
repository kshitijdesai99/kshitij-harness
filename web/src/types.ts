export type TimelineKind =
  | 'user'
  | 'assistant'
  | 'commentary'
  | 'tool'
  | 'hosted_action'
  | 'notice'
  | 'warning'
  | 'action'
  | 'agent_result'
  | 'error'

export interface TimelineItem {
  id: string
  kind: TimelineKind
  timestamp?: string
  text?: string
  loaded_skill?: string
  image_preview?: string
  message_id?: string
  streaming?: boolean
  status?: 'streaming' | 'completed' | 'interrupted' | 'running' | 'done' | 'error'
  call_id?: string
  name?: string
  description?: string
  input?: unknown
  output?: string
  is_error?: boolean
  duration_ms?: number
  agent_name?: string
  task_id?: string
  task?: string
  conclusion?: string
  truncated?: boolean
}

export interface ApprovalPrompt {
  id: string
  command: string
  safe: boolean
  created_at: string
}

export interface TurnStats {
  attempts: number
  completed: number
  usage_reports: number
  in_tokens: number
  cached_tokens: number
  out_tokens: number
  think_tokens: number
  context_tokens: number
  window_tokens: number
  ttft_ms: number
  elapsed_ms: number
  summary: string
}

export interface WorkerInfo {
  id: string
  name: string
  address: string
  role: string
  state: string
  parent_id?: string
  task_summary?: string
  conclusion?: string
  headless: boolean
  has_log: boolean
  created_at: string
  heartbeat: string
}

export interface ModelInfo {
  id: string
  display_name: string
  provider: string
  context_window?: number
  default_effort?: string
  supported_efforts?: string[]
}

export type ImportFacet = 'skills' | 'plugins' | 'hooks' | 'rules' | 'mcp'

export type AuthKind = 'oauth' | 'cli' | 'api_key' | 'none'

export interface AuthStatus {
  configured: boolean
  source?: string
  detail?: string
}

export interface ProviderCapabilities {
  models: boolean
  effort: boolean
  web_search: boolean
  title_generation: boolean
  effort_levels?: string[]
  import_facets?: ImportFacet[]
}

export interface EcosystemItem {
  id: string
  name: string
  facet: ImportFacet
  path?: string
  description?: string
  trust_id?: string
  trusted?: boolean
  meta?: Record<string, string>
}

export interface EcosystemInventory {
  skills?: EcosystemItem[]
  plugins?: EcosystemItem[]
  hooks?: EcosystemItem[]
  rules?: EcosystemItem[]
  mcp?: EcosystemItem[]
}

export interface ProviderImports {
  skills?: string[]
  plugins?: string[]
  hooks?: string[]
  rules?: string[]
  mcp?: string[]
}

export interface ProviderConfig {
  enabled?: boolean
  default_model?: string
  base_url?: string
  api_key_env?: string
  imports?: ProviderImports
}

export interface ProviderModuleView {
  id: string
  display_name: string
  accent?: string
  auth_kind: AuthKind
  env_var?: string
  auth_status: AuthStatus
  capabilities: ProviderCapabilities
  config: ProviderConfig
  inventory: EcosystemInventory
}

export interface ProviderCatalog {
  id: string
  display_name: string
  available: boolean
  error?: string
  models: ModelInfo[]
}

export interface SessionSummary {
  id: string
  title?: string
  saved_at: string
  label: string
  preview: string
  active: boolean
  role?: 'main' | 'subagent' | string
  agent_name?: string
  parent_session_id?: string
  children?: SessionSummary[]
}

export interface StateSnapshot {
  build_id?: string
  session_id: string
  session_title?: string
  cwd: string
  repo: string
  git_branch?: string
  provider: string
  provider_capabilities?: ProviderCapabilities
  model: string
  effort: 'low' | 'medium' | 'high' | string
  auto: boolean
  memory_hybrid: boolean
  last_memory_used?: boolean
  last_memory_bytes?: number
  last_memory_summary?: string
  running: boolean
  activity?: string
  project_commands?: string[]
  active_imports?: ProviderImports
  timeline: TimelineItem[]
  pending_approvals: ApprovalPrompt[]
  last_stats?: TurnStats
  workers: WorkerInfo[]
}

export interface AgentsConfig {
  max_live: number
  idle_timeout_sec: number
}

export interface HarnessConfig {
  agents: AgentsConfig
  provider: string
  model: string
  effort: string
  web_search: boolean
  system: string
  model_idle_timeout_sec: number
  timeout_sec: number
  output_cap: number
  safe: string[]
  auto: boolean
  memory_provider?: string
  memory_model: string
  summary_max_tokens: number
  memory_max_notes: number
  top_instructions: number
  top_gotchas: number
  top_knowledge: number
  memory_max_tokens: number
  critical_memory_max_tokens: number
  memory_hybrid: boolean | null
  memory_embedding_url: string
  memory_embedding_model: string
  memory_reranker_url: string
  providers?: Record<string, ProviderConfig>
}

export interface ConfigPayload {
  config: HarnessConfig
  defaults: HarnessConfig
  path: string
}

export interface ConnectorView {
  name: string
  status: string
  tools?: string[]
  resources?: boolean
  prompts?: boolean
  services?: string[]
  error?: string
}

export interface TurnStatSummary {
  timestamp: string
  provider?: string
  model?: string
  effort?: string
  in_tokens: number
  cached_tokens: number
  out_tokens: number
  think_tokens: number
  context_tokens: number
  window_tokens: number
  ttft_ms: number
  elapsed_ms: number
  attempts: number
  completed: number
}

export interface SessionStatsView {
  turns: number
  in_tokens: number
  cached_tokens: number
  out_tokens: number
  think_tokens: number
  avg_ttft_ms: number
  avg_elapsed_ms: number
  recent_turns?: TurnStatSummary[]
}

export interface ToolMetricView {
  name: string
  calls: number
  errors: number
  avg_latency_ms: number
}

export interface WorkspaceStatsView {
  sessions_total: number
  main_sessions: number
  subagent_sessions: number
  user_turns: number
  attempts_total: number
  attempts_completed: number
  attempts_failed: number
  attempts_interrupted: number
  recorded_turns: number
  total_in_tokens: number
  total_cached_tokens: number
  total_out_tokens: number
  total_think_tokens: number
  avg_ttft_ms: number
  avg_elapsed_ms: number
  hosted_actions: number
  tool_leaderboard?: ToolMetricView[]
}

export interface MemoryStatsView {
  db_bytes: number
  total_notes: number
  active_notes: number
  superseded_notes: number
  forgotten_notes: number
  expired_notes: number
  repo_active_notes: number
  global_active_notes: number
  other_repo_active_notes: number
  critical_notes: number
  by_kind?: Record<string, number>
  by_source?: Record<string, number>
  procedures_count: number
  procedure_bytes: number
  vector_model?: string
  vectors_current_model: number
  vectors_stale_rows: number
  vector_eligible_notes: number
}

export interface HybridStatusView {
  ready: boolean
  revision_match: boolean
  venv_exists: boolean
  cache_ready: boolean
  embedding_model: string
  reranker_model: string
  endpoint: string
  error?: string
}

export interface RecallStatsView {
  elapsed_ms: number
  loaded_count: number
  skip_reason?: string
  critical_considered: number
  critical_selected: number
  critical_present: number
  critical_overflow: number
  lexical_attempted: boolean
  lexical_complete: boolean
  lexical_terms: number
  lexical_hits: number
  semantic_enabled: boolean
  semantic_attempted: boolean
  semantic_complete: boolean
  semantic_fallback: boolean
  semantic_hits: number
  rerank_enabled: boolean
  rerank_attempted: boolean
  rerank_complete: boolean
  rerank_fallback: boolean
  rerank_candidates: number
  rerank_scored: number
  rerank_rejected: number
  procedures_selected: number
  procedures_loaded: number
  procedures_overflow: number
}

export interface BootstrapBreakdown {
  core_bytes: number
  runtime_bytes: number
  project_bytes: number
  tool_metadata_bytes: number
  total_bytes: number
  exposed_tools: number
  available_tools: number
}

export interface TaskTimingsView {
  startup_ms: number
  context_ms: number
  execution_ms: number
  report_ms: number
  completed_tasks: number
}

export interface EcosystemStatsView {
  max_agents: number
  live: number
  available: number
  managers: number
  workers: number
  states?: Record<string, number>
  task_timings?: TaskTimingsView
}

export interface LearnerStatusView {
  enabled: boolean
  model?: string
  queue_depth: number
  queue_cap: number
}

export interface ProviderStatusView {
  id: string
  display_name: string
  available: boolean
  model_count: number
  error?: string
}

export interface DiagnosticsPayload {
  session_id: string
  cwd: string
  provider: string
  model: string
  effort: string
  bootstrap_awareness: string
  bootstrap_summary: string
  bootstrap_warning?: string
  project_summary?: string
  project_warnings?: string[]
  project_commands?: string[]
  connectors: ConnectorView[]
  memory_budget_bytes: number
  last_memory_bytes: number
  last_memory_trace?: string
  last_stats?: TurnStats
  workers_live: number
  workers_total: number
  session_stats?: SessionStatsView
  workspace_stats?: WorkspaceStatsView
  memory_stats?: MemoryStatsView
  hybrid_status?: HybridStatusView
  recall_stats?: RecallStatsView
  bootstrap_stats?: BootstrapBreakdown
  ecosystem_stats?: EcosystemStatsView
  learner_stats?: LearnerStatusView
  providers?: ProviderStatusView[]
}

export interface MemoryNoteView {
  id: number
  repo: string
  kind: string
  key: string
  text: string
  owner?: string
  source: string
  importance?: string
  context_summary?: string
  created_at: string
}

export interface MemoryOverviewPayload {
  repo_scope: string
  db_path: string
  hybrid_configured: boolean
  hybrid_active: boolean
  learning_enabled: boolean
  learning_model: string
  memory_max_notes?: number
  summary_max_tokens?: number
  memory_budget_bytes: number
  last_recalled_bytes: number
  last_diagnostic?: string
  notes: MemoryNoteView[]
  global_count: number
  repo_count: number
}

export interface SSEEvent {
  type:
    | 'state'
    | 'status'
    | 'item_upsert'
    | 'assistant_delta'
    | 'approval_request'
    | 'approval_resolved'
    | 'stats'
    | 'workers'
    | 'sessions'
    | 'session_title'
    | 'memory_recall'
  data: any
}
