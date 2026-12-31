package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"kh/internal/delegation"
)

// DelegateRequest spawns an asynchronous one-shot worker without blocking the caller.
type DelegateRequest struct {
	Name    string              `json:"name"`
	Task    string              `json:"task"`
	Reuse   bool                `json:"reuse,omitempty"`
	Handoff *delegation.Handoff `json:"handoff,omitempty"`
}

// Delegate exposes a first-class fire-and-forget worker delegation tool.
func Delegate(run func(context.Context, DelegateRequest) (string, error)) Tool {
	return Tool{
		Name:        "delegate",
		Description: "Launch a scoped async background worker that stops when done and notifies you automatically. Returns immediately; do not call agents wait. For browser tasks, pass handoff: {version: 1, workflow: \"browser\", task: \"...\", allowed_origins: [...]} and inspect the returned latest_screenshot with view_image.",
		Params: map[string]any{
			"name":    map[string]any{"type": "string", "description": "worker name (not main)"},
			"task":    map[string]any{"type": "string", "description": "scoped objective, workspace output paths, and checks"},
			"reuse":   map[string]any{"type": "boolean", "description": "reuse idle worker if compatible"},
			"handoff": map[string]any{"type": "object", "description": "optional structured handoff"},
		},
		Required: []string{"name", "task"},
		Run: func(ctx context.Context, input json.RawMessage) (string, error) {
			var req DelegateRequest
			if err := json.Unmarshal(input, &req); err != nil {
				return "", fmt.Errorf("invalid delegate input: %w", err)
			}
			req.Name = strings.TrimSpace(req.Name)
			req.Task = strings.TrimSpace(req.Task)
			if req.Name == "" || req.Task == "" {
				return "", fmt.Errorf("delegate requires non-empty name and task")
			}
			return run(ctx, req)
		},
	}
}
