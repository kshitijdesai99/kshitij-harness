package antigravity

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

func formatStepType(stepType string) (label string, visible bool) {
	switch strings.ToLower(strings.TrimSpace(stepType)) {
	case "", "user_input", "agent_response", "system_message", "ephemeral_message", "checkpoint", "conversation_history", "status":
		return "", false
	case "thought", "thinking", "planner_response":
		return "thinking", false
	case "generate_image", "image_generation", "image_generator":
		return "generating image", true
	case "tool":
		return "running tool", true
	default:
		return strings.ReplaceAll(strings.TrimSpace(stepType), "_", " "), true
	}
}

func formatStepUpdate(u *agyStepUpdate) (label string, visible bool) {
	if u == nil {
		return "", false
	}
	base, visible := formatStepType(u.StepType)
	if !visible {
		return base, false
	}
	toolName := strings.TrimSpace(u.ToolName)
	detail := firstStepDetail(u.Summary, u.Title, u.Description, u.Command, u.Path)
	switch {
	case toolName != "" && detail != "":
		return toolName + ": " + detail, true
	case toolName != "":
		return toolName, true
	case detail != "":
		if base != "" {
			return base + ": " + detail, true
		}
		return detail, true
	default:
		return base, true
	}
}

func firstStepDetail(candidates ...string) string {
	for _, c := range candidates {
		s := strings.Join(strings.Fields(c), " ")
		if s != "" {
			return truncateRunes(s, 96)
		}
	}
	return ""
}

func firstNonEmpty(candidates ...string) string {
	for _, c := range candidates {
		if s := strings.TrimSpace(c); s != "" {
			return s
		}
	}
	return ""
}

func isToolStep(u *agyStepUpdate) bool {
	if u == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(u.StepType), "tool") &&
		(u.ToolInfo != nil || strings.TrimSpace(u.ToolName) != "")
}

func toolStepParameters(u *agyStepUpdate) json.RawMessage {
	if u == nil {
		return nil
	}
	if u.ToolInfo != nil {
		trimmed := strings.TrimSpace(string(u.ToolInfo.Parameters))
		if trimmed != "" && trimmed != "null" {
			return json.RawMessage(trimmed)
		}
	}
	fallback := map[string]string{}
	if s := strings.TrimSpace(u.Command); s != "" {
		fallback["command"] = s
	}
	if s := strings.TrimSpace(u.Path); s != "" {
		fallback["path"] = s
	}
	if s := strings.TrimSpace(u.Summary); s != "" {
		fallback["summary"] = s
	}
	if s := strings.TrimSpace(u.Title); s != "" {
		fallback["title"] = s
	}
	if s := strings.TrimSpace(u.Description); s != "" {
		fallback["description"] = s
	}
	if len(fallback) == 0 {
		return nil
	}
	b, err := json.Marshal(fallback)
	if err != nil {
		return nil
	}
	return b
}

func formatToolStepProgress(toolName string, u *agyStepUpdate, params json.RawMessage) string {
	if len(params) > 0 {
		var p struct {
			CommandLine string `json:"CommandLine"`
			Command     string `json:"command"`
			Path        string `json:"Path"`
			LowerPath   string `json:"path"`
			Query       string `json:"Query"`
			LowerQuery  string `json:"query"`
		}
		if json.Unmarshal(params, &p) == nil {
			if cmd := firstStepDetail(p.CommandLine, p.Command); cmd != "" {
				return truncateRunes("$ "+cmd, 96)
			}
			if filePath := firstNonEmpty(p.Path, p.LowerPath); filePath != "" {
				short := filePath
				if filepath.IsAbs(filePath) {
					if base := filepath.Base(filePath); base != "" && base != "." && base != string(filepath.Separator) {
						short = base
					}
				}
				return toolName + ": " + truncateRunes(short, 96)
			}
			if query := firstStepDetail(p.Query, p.LowerQuery); query != "" {
				return toolName + ": " + query
			}
		}
	}
	if detail := firstStepDetail(u.Summary, u.Title, u.Description, u.Command, u.Path); detail != "" {
		return toolName + ": " + detail
	}
	return toolName
}

func isToolOutputError(output string) bool {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return false
	}
	const exitPrefix = "Command exited with code "
	if idx := strings.Index(trimmed, exitPrefix); idx >= 0 {
		rest := trimmed[idx+len(exitPrefix):]
		end := 0
		for end < len(rest) && ((rest[end] >= '0' && rest[end] <= '9') || (end == 0 && rest[end] == '-')) {
			end++
		}
		if end > 0 && rest[:end] != "0" {
			return true
		}
	}
	if strings.HasPrefix(trimmed, "Error:") || strings.HasPrefix(trimmed, "Encountered error") {
		return true
	}
	if strings.Contains(trimmed, "\nError:") || strings.Contains(trimmed, "\nEncountered error") {
		return true
	}
	return false
}

type agyUsage struct {
	InputTokens     int `json:"input_tokens"`
	OutputTokens    int `json:"output_tokens"`
	ThinkingTokens  int `json:"thinking_tokens"`
	CacheReadTokens int `json:"cache_read_tokens"`
	TotalTokens     int `json:"total_tokens"`
}

type agyToolInfo struct {
	Name       string          `json:"name"`
	Parameters json.RawMessage `json:"parameters"`
	Output     string          `json:"output"`
}

type agyStepUpdate struct {
	ConversationID  string       `json:"conversation_id"`
	StepIndex       int          `json:"step_index"`
	State           string       `json:"state"`
	StepType        string       `json:"step_type"`
	TextDelta       string       `json:"text_delta"`
	ToolName        string       `json:"tool_name"`
	Title           string       `json:"title"`
	Summary         string       `json:"summary"`
	Description     string       `json:"description"`
	Command         string       `json:"command"`
	Path            string       `json:"path"`
	DurationSeconds float64      `json:"duration_seconds"`
	ToolInfo        *agyToolInfo `json:"tool_info"`
	Usage           *agyUsage    `json:"usage"`
}

type agyStreamEvent struct {
	Event          string         `json:"event"`
	ConversationID string         `json:"conversation_id"`
	StepUpdate     *agyStepUpdate `json:"step_update"`
	Result         *struct {
		ConversationID string    `json:"conversation_id"`
		Status         string    `json:"status"`
		Response       string    `json:"response"`
		Error          string    `json:"error"`
		Usage          *agyUsage `json:"usage"`
	} `json:"result"`
}
