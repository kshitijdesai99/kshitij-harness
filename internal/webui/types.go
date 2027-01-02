package webui

import (
	"context"
	"encoding/json"
	"time"

	"kh/internal/backend"
	"kh/internal/config"
	"kh/internal/provider"
)

// TimelineItem represents one visual block in the chat transcript.
type TimelineItem struct {
	ID           string          `json:"id"`
	Kind         string          `json:"kind"` // user, assistant, commentary, tool, hosted_action, notice, warning, action, agent_result, error
	Timestamp    time.Time       `json:"timestamp"`
	Text         string          `json:"text,omitempty"`
	LoadedSkill  string          `json:"loaded_skill,omitempty"`
	ImagePreview string          `json:"image_preview,omitempty"`
	MessageID    string          `json:"message_id,omitempty"`
	Streaming    bool            `json:"streaming,omitempty"`
	Status       string          `json:"status,omitempty"` // streaming, completed, interrupted, running, done, error
	CallID       string          `json:"call_id,omitempty"`
	Name         string          `json:"name,omitempty"`
	Description  string          `json:"description,omitempty"`
	Input        json.RawMessage `json:"input,omitempty"`
	Output       string          `json:"output,omitempty"`
	IsError      bool            `json:"is_error,omitempty"`
	DurationMs   int64           `json:"duration_ms,omitempty"`
	AgentName    string          `json:"agent_name,omitempty"`
	TaskID       string          `json:"task_id,omitempty"`
	Task         string          `json:"task,omitempty"`
	Conclusion   string          `json:"conclusion,omitempty"`
	Truncated    bool            `json:"truncated,omitempty"`
}

// ApprovalPrompt describes an interactive command/tool confirmation waiting on the user.
type ApprovalPrompt struct {
	ID        string    `json:"id"`
	Command   string    `json:"command"`
	Safe      bool      `json:"safe"`
	CreatedAt time.Time `json:"created_at"`
}

// TurnStats exposes structured token, latency, and context metrics for the UI footer.
type TurnStats struct {
	Attempts      int    `json:"attempts"`
	Completed     int    `json:"completed"`
	UsageReports  int    `json:"usage_reports"`
	InTokens      int    `json:"in_tokens"`
	CachedTokens  int    `json:"cached_tokens"`
	OutTokens     int    `json:"out_tokens"`
	ThinkTokens   int    `json:"think_tokens"`
	ContextTokens int    `json:"context_tokens"`
	WindowTokens  int    `json:"window_tokens"`
	TTFTMs        int64  `json:"ttft_ms"`
	ElapsedMs     int64  `json:"elapsed_ms"`
	Summary       string `json:"summary"`
}

// WorkerInfo summarizes a member of the active agent ecosystem.
type WorkerInfo struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Address     string    `json:"address"`
	Role        string    `json:"role"`
	State       string    `json:"state"`
	ParentID    string    `json:"parent_id,omitempty"`
	TaskSummary string    `json:"task_summary,omitempty"`
	Conclusion  string    `json:"conclusion,omitempty"`
	Headless    bool      `json:"headless"`
	HasLog      bool      `json:"has_log"`
	CreatedAt   time.Time `json:"created_at"`
	Heartbeat   time.Time `json:"heartbeat"`
}

// SessionSummary describes a saved session in the current workspace folder.
type SessionSummary struct {
	ID              string           `json:"id"`
	Title           string           `json:"title,omitempty"`
	SavedAt         time.Time        `json:"saved_at"`
	Label           string           `json:"label"`
	Preview         string           `json:"preview"`
	Active          bool             `json:"active"`
	Role            string           `json:"role,omitempty"`
	AgentName       string           `json:"agent_name,omitempty"`
	ParentSessionID string           `json:"parent_session_id,omitempty"`
	Children        []SessionSummary `json:"children,omitempty"`
}

// StateSnapshot hydrates the web client on initial load or reconnect.
type StateSnapshot struct {
	BuildID              string                  `json:"build_id,omitempty"`
	SessionID            string                  `json:"session_id"`
	SessionTitle         string                  `json:"session_title,omitempty"`
	Cwd                  string                  `json:"cwd"`
	Repo                 string                  `json:"repo"`
	GitBranch            string                  `json:"git_branch,omitempty"`
	Provider             string                  `json:"provider"`
	ProviderCapabilities backend.Capabilities    `json:"provider_capabilities"`
	Model                string                  `json:"model"`
	Effort               string                  `json:"effort"`
	Auto                 bool                    `json:"auto"`
	MemoryHybrid         bool                    `json:"memory_hybrid"`
	LastMemoryUsed       bool                    `json:"last_memory_used"`
	LastMemoryBytes      int                     `json:"last_memory_bytes,omitempty"`
	LastMemorySummary    string                  `json:"last_memory_summary,omitempty"`
	Running              bool                    `json:"running"`
	Activity             string                  `json:"activity,omitempty"`
	ProjectCommands      []string                `json:"project_commands,omitempty"`
	ActiveImports        *config.ProviderImports `json:"active_imports,omitempty"`
	Timeline             []TimelineItem          `json:"timeline"`
	PendingApprovals     []ApprovalPrompt        `json:"pending_approvals"`
	LastStats            *TurnStats              `json:"last_stats,omitempty"`
	Workers              []WorkerInfo            `json:"workers"`
}

// Event is pushed to connected browsers over Server-Sent Events.
type Event struct {
	Type string `json:"type"`
	Data any    `json:"data,omitempty"`
}

// SendMessageRequest submits a prompt, mid-turn steering message, or slash command.
type SendMessageRequest struct {
	Text         string `json:"text"`
	ImageDataURL string `json:"image_data_url,omitempty"`
}

// ApprovalDecisionRequest answers a pending command approval prompt.
type ApprovalDecisionRequest struct {
	Approved bool   `json:"approved"`
	Note     string `json:"note,omitempty"`
}

// SettingsUpdateRequest updates live and persisted harness settings.
type SettingsUpdateRequest struct {
	Provider *string `json:"provider,omitempty"`
	Model    *string `json:"model,omitempty"`
	Effort   *string `json:"effort,omitempty"`
	Auto     *bool   `json:"auto,omitempty"`
}

// ConfigPayload returns the active harness config along with built-in defaults and file path.
type ConfigPayload struct {
	Config   config.Config `json:"config"`
	Defaults config.Config `json:"defaults"`
	Path     string        `json:"path"`
}

// MemoryNoteView serializes one durable memory note for the Memory & Learning page.
type MemoryNoteView struct {
	ID             int64     `json:"id"`
	Repo           string    `json:"repo"`
	Kind           string    `json:"kind"`
	Key            string    `json:"key"`
	Text           string    `json:"text"`
	Owner          string    `json:"owner,omitempty"`
	Source         string    `json:"source"`
	Importance     string    `json:"importance,omitempty"`
	ContextSummary string    `json:"context_summary,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// MemoryOverviewPayload powers the dedicated Memory & Learning page.
type MemoryOverviewPayload struct {
	RepoScope         string           `json:"repo_scope"`
	DBPath            string           `json:"db_path"`
	HybridConfigured  bool             `json:"hybrid_configured"`
	HybridActive      bool             `json:"hybrid_active"`
	LearningEnabled   bool             `json:"learning_enabled"`
	LearningModel     string           `json:"learning_model"`
	MemoryMaxNotes    int              `json:"memory_max_notes"`
	SummaryMaxTokens  int              `json:"summary_max_tokens"`
	MemoryBudgetBytes int              `json:"memory_budget_bytes"`
	LastRecalledBytes int              `json:"last_recalled_bytes"`
	LastDiagnostic    string           `json:"last_diagnostic,omitempty"`
	Notes             []MemoryNoteView `json:"notes"`
	GlobalCount       int              `json:"global_count"`
	RepoCount         int              `json:"repo_count"`
}

// AddMemoryRequest creates or updates a durable memory note from the UI.
type AddMemoryRequest struct {
	Scope      string `json:"scope"` // "repo" or "global"
	Kind       string `json:"kind"`
	Key        string `json:"key"`
	Text       string `json:"text"`
	Importance string `json:"importance,omitempty"`
}

// ForgetMemoryRequest marks a memory note forgotten.
type ForgetMemoryRequest struct {
	Repo string `json:"repo"`
	Key  string `json:"key"`
}

// ConnectorView summarizes one MCP server's startup connection status.
type ConnectorView struct {
	Name      string   `json:"name"`
	Status    string   `json:"status"`
	Tools     []string `json:"tools,omitempty"`
	Resources bool     `json:"resources,omitempty"`
	Prompts   bool     `json:"prompts,omitempty"`
	Services  []string `json:"services,omitempty"`
	Error     string   `json:"error,omitempty"`
}

// TurnStatSummary represents one persisted turn's token and latency metrics.
type TurnStatSummary struct {
	Timestamp     time.Time `json:"timestamp"`
	Provider      string    `json:"provider,omitempty"`
	Model         string    `json:"model,omitempty"`
	Effort        string    `json:"effort,omitempty"`
	InTokens      int       `json:"in_tokens"`
	CachedTokens  int       `json:"cached_tokens"`
	OutTokens     int       `json:"out_tokens"`
	ThinkTokens   int       `json:"think_tokens"`
	ContextTokens int       `json:"context_tokens"`
	WindowTokens  int       `json:"window_tokens"`
	TTFTMs        int64     `json:"ttft_ms"`
	ElapsedMs     int64     `json:"elapsed_ms"`
	Attempts      int       `json:"attempts"`
	Completed     int       `json:"completed"`
}

// SessionStatsView aggregates persisted telemetry for the active session.
type SessionStatsView struct {
	Turns        int               `json:"turns"`
	InTokens     int               `json:"in_tokens"`
	CachedTokens int               `json:"cached_tokens"`
	OutTokens    int               `json:"out_tokens"`
	ThinkTokens  int               `json:"think_tokens"`
	AvgTTFTMs    int64             `json:"avg_ttft_ms"`
	AvgElapsedMs int64             `json:"avg_elapsed_ms"`
	RecentTurns  []TurnStatSummary `json:"recent_turns,omitempty"`
}

// ToolMetricView summarizes one tool's workspace-wide call count, errors, and latency.
type ToolMetricView struct {
	Name         string `json:"name"`
	Calls        int    `json:"calls"`
	Errors       int    `json:"errors"`
	AvgLatencyMs int64  `json:"avg_latency_ms"`
}

// WorkspaceStatsView aggregates session and tool analytics across the current workspace.
type WorkspaceStatsView struct {
	SessionsTotal       int              `json:"sessions_total"`
	MainSessions        int              `json:"main_sessions"`
	SubagentSessions    int              `json:"subagent_sessions"`
	UserTurns           int              `json:"user_turns"`
	AttemptsTotal       int              `json:"attempts_total"`
	AttemptsCompleted   int              `json:"attempts_completed"`
	AttemptsFailed      int              `json:"attempts_failed"`
	AttemptsInterrupted int              `json:"attempts_interrupted"`
	RecordedTurns       int              `json:"recorded_turns"`
	TotalInTokens       int              `json:"total_in_tokens"`
	TotalCachedTokens   int              `json:"total_cached_tokens"`
	TotalOutTokens      int              `json:"total_out_tokens"`
	TotalThinkTokens    int              `json:"total_think_tokens"`
	AvgTTFTMs           int64            `json:"avg_ttft_ms"`
	AvgElapsedMs        int64            `json:"avg_elapsed_ms"`
	HostedActions       int              `json:"hosted_actions"`
	ToolLeaderboard     []ToolMetricView `json:"tool_leaderboard,omitempty"`
}

// MemoryStatsView exposes durable memory store and vector cache health.
type MemoryStatsView struct {
	DBBytes              int64          `json:"db_bytes"`
	TotalNotes           int            `json:"total_notes"`
	ActiveNotes          int            `json:"active_notes"`
	SupersededNotes      int            `json:"superseded_notes"`
	ForgottenNotes       int            `json:"forgotten_notes"`
	ExpiredNotes         int            `json:"expired_notes"`
	RepoActiveNotes      int            `json:"repo_active_notes"`
	GlobalActiveNotes    int            `json:"global_active_notes"`
	OtherRepoActiveNotes int            `json:"other_repo_active_notes"`
	CriticalNotes        int            `json:"critical_notes"`
	ByKind               map[string]int `json:"by_kind,omitempty"`
	BySource             map[string]int `json:"by_source,omitempty"`
	ProceduresCount      int            `json:"procedures_count"`
	ProcedureBytes       int64          `json:"procedure_bytes"`
	VectorModel          string         `json:"vector_model,omitempty"`
	VectorsCurrentModel  int            `json:"vectors_current_model"`
	VectorsStaleRows     int            `json:"vectors_stale_rows"`
	VectorEligibleNotes  int            `json:"vector_eligible_notes"`
}

// HybridStatusView reports non-mutating health of the local hybrid ONNX helper.
type HybridStatusView struct {
	Ready          bool   `json:"ready"`
	RevisionMatch  bool   `json:"revision_match"`
	VenvExists     bool   `json:"venv_exists"`
	CacheReady     bool   `json:"cache_ready"`
	EmbeddingModel string `json:"embedding_model"`
	RerankerModel  string `json:"reranker_model"`
	Endpoint       string `json:"endpoint"`
	Error          string `json:"error,omitempty"`
}

// RecallStatsView exposes structured fields from the last memory recall trace.
type RecallStatsView struct {
	ElapsedMs          int64  `json:"elapsed_ms"`
	LoadedCount        int    `json:"loaded_count"`
	SkipReason         string `json:"skip_reason,omitempty"`
	CriticalConsidered int    `json:"critical_considered"`
	CriticalSelected   int    `json:"critical_selected"`
	CriticalPresent    int    `json:"critical_present"`
	CriticalOverflow   int    `json:"critical_overflow"`
	LexicalAttempted   bool   `json:"lexical_attempted"`
	LexicalComplete    bool   `json:"lexical_complete"`
	LexicalTerms       int    `json:"lexical_terms"`
	LexicalHits        int    `json:"lexical_hits"`
	SemanticEnabled    bool   `json:"semantic_enabled"`
	SemanticAttempted  bool   `json:"semantic_attempted"`
	SemanticComplete   bool   `json:"semantic_complete"`
	SemanticFallback   bool   `json:"semantic_fallback"`
	SemanticHits       int    `json:"semantic_hits"`
	RerankEnabled      bool   `json:"rerank_enabled"`
	RerankAttempted    bool   `json:"rerank_attempted"`
	RerankComplete     bool   `json:"rerank_complete"`
	RerankFallback     bool   `json:"rerank_fallback"`
	RerankCandidates   int    `json:"rerank_candidates"`
	RerankScored       int    `json:"rerank_scored"`
	RerankRejected     int    `json:"rerank_rejected"`
	ProceduresSelected int    `json:"procedures_selected"`
	ProceduresLoaded   int    `json:"procedures_loaded"`
	ProceduresOverflow int    `json:"procedures_overflow"`
}

// BootstrapBreakdown exposes structured startup context byte sizes and tool counts.
type BootstrapBreakdown struct {
	CoreBytes         int `json:"core_bytes"`
	RuntimeBytes      int `json:"runtime_bytes"`
	ProjectBytes      int `json:"project_bytes"`
	ToolMetadataBytes int `json:"tool_metadata_bytes"`
	TotalBytes        int `json:"total_bytes"`
	ExposedTools      int `json:"exposed_tools"`
	AvailableTools    int `json:"available_tools"`
}

// TaskTimingsView reports average worker task phase durations.
type TaskTimingsView struct {
	StartupMs      int64 `json:"startup_ms"`
	ContextMs      int64 `json:"context_ms"`
	ExecutionMs    int64 `json:"execution_ms"`
	ReportMs       int64 `json:"report_ms"`
	CompletedTasks int   `json:"completed_tasks"`
}

// EcosystemStatsView reports live agent capacity and worker task timings.
type EcosystemStatsView struct {
	MaxAgents   int              `json:"max_agents"`
	Live        int              `json:"live"`
	Available   int              `json:"available"`
	Managers    int              `json:"managers"`
	Workers     int              `json:"workers"`
	States      map[string]int   `json:"states,omitempty"`
	TaskTimings *TaskTimingsView `json:"task_timings,omitempty"`
}

// LearnerStatusView reports background memory learner state and queue depth.
type LearnerStatusView struct {
	Enabled    bool   `json:"enabled"`
	Model      string `json:"model,omitempty"`
	QueueDepth int    `json:"queue_depth"`
	QueueCap   int    `json:"queue_cap"`
}

// ProviderStatusView summarizes one provider catalog's availability.
type ProviderStatusView struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	Available   bool   `json:"available"`
	ModelCount  int    `json:"model_count"`
	Error       string `json:"error,omitempty"`
}

// DiagnosticsPayload powers the dedicated Stats & Diagnostics page.
type DiagnosticsPayload struct {
	SessionID          string               `json:"session_id"`
	Cwd                string               `json:"cwd"`
	Provider           string               `json:"provider"`
	Model              string               `json:"model"`
	Effort             string               `json:"effort"`
	BootstrapAwareness string               `json:"bootstrap_awareness"`
	BootstrapSummary   string               `json:"bootstrap_summary"`
	BootstrapWarning   string               `json:"bootstrap_warning,omitempty"`
	ProjectSummary     string               `json:"project_summary,omitempty"`
	ProjectWarnings    []string             `json:"project_warnings,omitempty"`
	ProjectCommands    []string             `json:"project_commands,omitempty"`
	Connectors         []ConnectorView      `json:"connectors"`
	MemoryBudgetBytes  int                  `json:"memory_budget_bytes"`
	LastMemoryBytes    int                  `json:"last_memory_bytes"`
	LastMemoryTrace    string               `json:"last_memory_trace,omitempty"`
	LastStats          *TurnStats           `json:"last_stats,omitempty"`
	WorkersLive        int                  `json:"workers_live"`
	WorkersTotal       int                  `json:"workers_total"`
	SessionStats       *SessionStatsView    `json:"session_stats,omitempty"`
	WorkspaceStats     *WorkspaceStatsView  `json:"workspace_stats,omitempty"`
	MemoryStats        *MemoryStatsView     `json:"memory_stats,omitempty"`
	HybridStatus       *HybridStatusView    `json:"hybrid_status,omitempty"`
	RecallStats        *RecallStatsView     `json:"recall_stats,omitempty"`
	BootstrapStats     *BootstrapBreakdown  `json:"bootstrap_stats,omitempty"`
	EcosystemStats     *EcosystemStatsView  `json:"ecosystem_stats,omitempty"`
	LearnerStats       *LearnerStatusView   `json:"learner_stats,omitempty"`
	Providers          []ProviderStatusView `json:"providers,omitempty"`
}

// ProviderModuleView exposes one registered provider's metadata, auth state,
// capabilities, persisted config, and discovered ecosystem inventory.
type ProviderModuleView struct {
	ID           string                     `json:"id"`
	DisplayName  string                     `json:"display_name"`
	Accent       string                     `json:"accent,omitempty"`
	AuthKind     backend.AuthKind           `json:"auth_kind"`
	EnvVar       string                     `json:"env_var,omitempty"`
	AuthStatus   backend.AuthStatus         `json:"auth_status"`
	Capabilities backend.Capabilities       `json:"capabilities"`
	Config       config.ProviderConfig      `json:"config"`
	Inventory    backend.EcosystemInventory `json:"inventory"`
}

// ProviderKeyRequest carries an API key submitted for a key-authenticated provider.
type ProviderKeyRequest struct {
	APIKey string `json:"api_key"`
}

// Backend decouples the HTTP/SSE server from cmd/kh wiring so webui stays testable.
type Backend interface {
	Snapshot(ctx context.Context) StateSnapshot
	ListModels(ctx context.Context, refresh bool) []provider.ProviderCatalog
	ListProviders(ctx context.Context) ([]ProviderModuleView, error)
	SaveProviderKey(ctx context.Context, id, key string) (ProviderModuleView, error)
	GetConfig(ctx context.Context) (ConfigPayload, error)
	SaveConfig(ctx context.Context, cfg config.Config) (ConfigPayload, error)
	GetDiagnostics(ctx context.Context) DiagnosticsPayload
	GetMemory(ctx context.Context, scope, kind, query string) (MemoryOverviewPayload, error)
	AddMemory(ctx context.Context, req AddMemoryRequest) (MemoryNoteView, error)
	ForgetMemory(ctx context.Context, req ForgetMemoryRequest) error
	SetMemoryImportance(ctx context.Context, id int64, importance string) (MemoryNoteView, error)
	SendMessage(ctx context.Context, req SendMessageRequest) error
	CancelTurn(ctx context.Context) error
	ResolveApproval(ctx context.Context, id string, req ApprovalDecisionRequest) error
	UpdateSettings(ctx context.Context, req SettingsUpdateRequest) (StateSnapshot, error)
	Compact(ctx context.Context) error
	ListSessions(ctx context.Context) ([]SessionSummary, error)
	NewSession(ctx context.Context) (StateSnapshot, error)
	ResumeSession(ctx context.Context, id string) (StateSnapshot, error)
	ForkSession(ctx context.Context) (StateSnapshot, error)
	DeleteSession(ctx context.Context, id string) (StateSnapshot, error)
	ListWorkers(ctx context.Context) ([]WorkerInfo, error)
	WorkerLog(ctx context.Context, id string) (string, error)
	StopWorker(ctx context.Context, address string, scope string) (string, error)
	ResolveLocalFile(ctx context.Context, requestedPath string) (string, error)
}
