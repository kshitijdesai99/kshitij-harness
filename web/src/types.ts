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
  session_id: string
  session_title?: string
  cwd: string
  repo: string
  git_branch?: string
  provider: string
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
  memory_model: string
  summary_max_tokens: number
  top_instructions: number
  top_gotchas: number
  top_knowledge: number
  memory_max_tokens: number
  critical_memory_max_tokens: number
  memory_hybrid: boolean | null
  memory_embedding_url: string
  memory_embedding_model: string
  memory_reranker_url: string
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
