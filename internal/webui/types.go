package webui

import (
	"context"
	"encoding/json"
	"time"

	"kh/internal/config"
	"kh/internal/provider"
)

// TimelineItem represents one visual block in the chat transcript.
type TimelineItem struct {
	ID           string          `json:"id"`
	Kind         string          `json:"kind"` // user, assistant, commentary, tool, hosted_action, notice, warning, action, agent_result, error
	Timestamp    time.Time       `json:"timestamp"`
	Text         string          `json:"text,omitempty"`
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
	SessionID         string           `json:"session_id"`
	SessionTitle      string           `json:"session_title,omitempty"`
	Cwd               string           `json:"cwd"`
	Repo              string           `json:"repo"`
	GitBranch         string           `json:"git_branch,omitempty"`
	Provider          string           `json:"provider"`
	Model             string           `json:"model"`
	Effort            string           `json:"effort"`
	Auto              bool             `json:"auto"`
	MemoryHybrid      bool             `json:"memory_hybrid"`
	LastMemoryUsed    bool             `json:"last_memory_used"`
	LastMemoryBytes   int              `json:"last_memory_bytes,omitempty"`
	LastMemorySummary string           `json:"last_memory_summary,omitempty"`
	Running           bool             `json:"running"`
	Activity          string           `json:"activity,omitempty"`
	ProjectCommands   []string         `json:"project_commands,omitempty"`
	Timeline          []TimelineItem   `json:"timeline"`
	PendingApprovals  []ApprovalPrompt `json:"pending_approvals"`
	LastStats         *TurnStats       `json:"last_stats,omitempty"`
	Workers           []WorkerInfo     `json:"workers"`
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
	Name   string   `json:"name"`
	Status string   `json:"status"`
	Tools  []string `json:"tools,omitempty"`
	Error  string   `json:"error,omitempty"`
}

// DiagnosticsPayload powers the dedicated Stats & Diagnostics page.
type DiagnosticsPayload struct {
	SessionID          string          `json:"session_id"`
	Cwd                string          `json:"cwd"`
	Provider           string          `json:"provider"`
	Model              string          `json:"model"`
	Effort             string          `json:"effort"`
	BootstrapAwareness string          `json:"bootstrap_awareness"`
	BootstrapSummary   string          `json:"bootstrap_summary"`
	BootstrapWarning   string          `json:"bootstrap_warning,omitempty"`
	ProjectSummary     string          `json:"project_summary,omitempty"`
	ProjectWarnings    []string        `json:"project_warnings,omitempty"`
	ProjectCommands    []string        `json:"project_commands,omitempty"`
	Connectors         []ConnectorView `json:"connectors"`
	MemoryBudgetBytes  int             `json:"memory_budget_bytes"`
	LastMemoryBytes    int             `json:"last_memory_bytes"`
	LastMemoryTrace    string          `json:"last_memory_trace,omitempty"`
	LastStats          *TurnStats      `json:"last_stats,omitempty"`
	WorkersLive        int             `json:"workers_live"`
	WorkersTotal       int             `json:"workers_total"`
}

// Backend decouples the HTTP/SSE server from cmd/kh wiring so webui stays testable.
type Backend interface {
	Snapshot(ctx context.Context) StateSnapshot
	ListModels(ctx context.Context, refresh bool) []provider.ProviderCatalog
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
