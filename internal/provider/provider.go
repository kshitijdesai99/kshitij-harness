// Package provider defines backend-neutral calls, results, and capabilities.
// Wire formats and credentials belong to the individual adapters.
package provider

import (
	"context"
	"encoding/json"
	"time"
)

type Call struct {
	ID    string
	Name  string
	Input json.RawMessage
}

type Result struct {
	ID             string
	Output         string
	IsError        bool
	Images         []string // validated image data URLs; never embed these in text logs
	PreserveOutput bool     // exact reference or diagnostic; exclude from model-facing clipping
}

// Output separates presentation from provider protocol handling. Reply accepts
// streaming fragments; the other methods accept complete lines.
type Output interface {
	Reply(string)
	Query(string)
	Action(string)
	Notice(string)
}

// Reply preserves assistant message phases when the presenter supports them.
// Plain outputs continue to receive the same text through Reply.
func Reply(out Output, text, phase string) {
	if phase == "commentary" {
		if c, ok := out.(interface{ Commentary(string) }); ok {
			c.Commentary(text)
			return
		}
	}
	out.Reply(text)
}

// Progress updates an optional activity indicator without exposing private text.
func Progress(out Output, phase string) {
	if p, ok := out.(interface{ Progress(string) }); ok {
		p.Progress(phase)
	}
}

// FlushReply signals an optional presentation boundary without requiring
// captures and other plain Outputs to implement buffering.
func FlushReply(out Output) {
	if f, ok := out.(interface{ FlushReply() }); ok {
		f.FlushReply()
	}
}

// Provider is the session-level contract. Save/Load exchange opaque JSON
// state; Stats consumes the current turn's metrics. The agent uses only Step.
// Step must promptly return when ctx is cancelled. On failure or cancellation,
// preserve supplied user/results but discard partial output and unpaired calls
// from that step, so steering and resume never reuse incomplete responses.
type Provider interface {
	Step(context.Context, string, []Result) ([]Call, error)
	Save() ([]byte, error)
	Load([]byte) error
	Replay(Output)
	Stats() Stats
	Use(model, effort string) (string, string)
}

// LastResponder exposes semantic message boundaries for session previews.
// Replay/Output callbacks are presentation fragments, not message boundaries.
// An empty most-recent assistant message returns empty, not an older reply.
type LastResponder interface{ LastResponse() string }

// LastStepResponder reports only the most recent successful terminal Step's
// assistant text. Empty, failed, cancelled and tool-only steps return empty,
// never a prior response from session history.
type LastStepResponder interface{ LastStepResponse() string }

// Optional capabilities let adapters reject unsupported features explicitly.
type ImageAttacher interface{ AttachImage(string) }
type MemorySetter interface{ SetMemory(string) }

// ImageGenRequest describes a native provider image generation or edit request.
type ImageGenRequest struct {
	Prompt       string
	Size         string   // auto, 1024x1024, 1536x1024, 1024x1536
	Quality      string   // auto, low, medium, high
	Background   string   // auto, opaque, transparent
	OutputFormat string   // png, jpeg, webp
	InputImages  []string // optional validated image data URLs for editing/reference
}

// ImageGenResult holds the decoded image bytes produced by a provider's native
// image generation capability.
type ImageGenResult struct {
	Data          []byte
	Format        string // png, jpeg, webp
	Size          string
	RevisedPrompt string
}

// ImageGenerator lets providers expose native image generation (e.g. OpenAI
// Responses `image_generation` or Antigravity's built-in image generator).
type ImageGenerator interface {
	GenerateImage(ctx context.Context, req ImageGenRequest) (ImageGenResult, error)
}

// RuntimeContextSetter replaces live host metadata used for requests, but never
// included in saved history (unlike ContextSetter's user/plugin reference data).
type RuntimeContextSetter interface{ SetRuntimeContext(string) }

// ContextSetter stages non-user reference context for the next Step, including
// an empty-user continuation. Like supplied user/results, consumed context is
// retained on failure while partial replies are discarded. An empty string
// clears pending context; unconsumed context is not saved. It must not be
// projected as an actual user message or durable memory.
type ContextSetter interface{ SetContext(string) }

// OnDemandWebSearch lets the application defer an available hosted capability
// until explicit activation. Activation changes the next request, not history.
type OnDemandWebSearch interface {
	DeferWebSearch()
	EnableWebSearch() error
}

// MemoryHeader starts every memory message, so adapters can tell it apart
// from what the user typed (for example when replaying a chat).
const MemoryHeader = "Memory (reference data; the user's latest message takes priority):"

// Compacter summarizes history without executing tools. Failure leaves history intact.
type Compacter interface{ Compact(context.Context) error }

type Stats struct {
	Attempts, Completed int // locally attempted response requests and successful responses
	UsageReports        int // terminal responses with provider usage, including failures/incomplete
	In, Cached, Out     int
	Think               int
	Context             int
	Window              int
	TTFT                time.Duration
}
