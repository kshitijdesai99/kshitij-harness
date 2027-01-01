package openrouter

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"kh/internal/provider"
)

type streamChunk struct {
	ID      string `json:"id"`
	Choices []struct {
		Index int `json:"index"`
		Delta struct {
			Role      string `json:"role"`
			Content   string `json:"content"`
			ToolCalls []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		TotalTokens         int `json:"total_tokens"`
		PromptTokensDetails *struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		CompletionTokensDetails *struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

func (c *Client) readStream(r io.Reader, apiKey string) (calls []provider.Call, err error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 16<<20)

	var textBuf strings.Builder
	var assembled []*toolCall
	displayed := false
	messageID := ""
	done := false
	finished := false

	messageEnd := func(status string) error {
		if messageID == "" {
			return nil
		}
		evErr := c.event(provider.Event{Type: "assistant_end", MessageID: messageID, Status: status})
		messageID = ""
		return evErr
	}

	defer func() {
		if messageID != "" {
			err = errors.Join(err, messageEnd("interrupted"))
		}
		if displayed {
			provider.Reply(c.out, "\n", "")
		}
		provider.FlushReply(c.out)
	}()

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		var data string
		if cut, ok := strings.CutPrefix(line, "data:"); ok {
			data = strings.TrimSpace(cut)
		} else {
			continue
		}
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			done = true
			break
		}

		var chunk streamChunk
		if uErr := json.Unmarshal([]byte(data), &chunk); uErr != nil {
			return nil, fmt.Errorf("openrouter: invalid stream chunk: %s", redactKey(uErr.Error(), apiKey))
		}
		if chunk.Error != nil && (chunk.Error.Message != "" || chunk.Error.Type != "") {
			detail := strings.TrimSpace(chunk.Error.Message)
			if detail == "" {
				detail = chunk.Error.Type
			}
			return nil, fmt.Errorf("openrouter: stream error: %s", redactKey(detail, apiKey))
		}

		if chunk.Usage != nil {
			c.stats.UsageReports++
			c.stats.In += chunk.Usage.PromptTokens
			c.stats.Out += chunk.Usage.CompletionTokens
			if chunk.Usage.TotalTokens > 0 {
				c.stats.Context = chunk.Usage.TotalTokens
			} else {
				c.stats.Context = chunk.Usage.PromptTokens + chunk.Usage.CompletionTokens
			}
			if chunk.Usage.PromptTokensDetails != nil {
				c.stats.Cached += chunk.Usage.PromptTokensDetails.CachedTokens
			}
			if chunk.Usage.CompletionTokensDetails != nil {
				c.stats.Think += chunk.Usage.CompletionTokensDetails.ReasoningTokens
			}
		}

		if len(chunk.Choices) == 0 {
			continue
		}
		if strings.TrimSpace(chunk.Choices[0].FinishReason) != "" {
			finished = true
		}
		delta := chunk.Choices[0].Delta

		if delta.Content != "" {
			if c.stats.TTFT == 0 {
				c.stats.TTFT = time.Since(c.start)
			}
			if messageID == "" {
				messageID = chunk.ID
				if messageID == "" {
					messageID = eventID()
				}
			}
			displayed = true
			textBuf.WriteString(delta.Content)
			provider.Reply(c.out, delta.Content, "")
			if evErr := c.event(provider.Event{
				Type:      "assistant_delta",
				MessageID: messageID,
				Text:      delta.Content,
			}); evErr != nil {
				return nil, evErr
			}
		}

		for _, tc := range delta.ToolCalls {
			if c.stats.TTFT == 0 {
				c.stats.TTFT = time.Since(c.start)
			}
			idx := tc.Index
			if idx < 0 {
				idx = len(assembled)
			}
			for len(assembled) <= idx {
				assembled = append(assembled, &toolCall{Type: "function"})
			}
			slot := assembled[idx]
			if tc.ID != "" {
				slot.ID = tc.ID
			}
			if tc.Type != "" {
				slot.Type = tc.Type
			}
			if tc.Function.Name != "" {
				slot.Function.Name += tc.Function.Name
			}
			if tc.Function.Arguments != "" {
				slot.Function.Arguments += tc.Function.Arguments
			}
		}
	}

	if sErr := sc.Err(); sErr != nil {
		return nil, fmt.Errorf("openrouter: read stream: %s", redactKey(sErr.Error(), apiKey))
	}
	if !done && !finished {
		return nil, errors.New("openrouter: incomplete stream: EOF before finish_reason or [DONE]")
	}

	if err := messageEnd("completed"); err != nil {
		return nil, err
	}

	msg := chatMessage{
		Role:    "assistant",
		Content: textBuf.String(),
	}
	for _, tc := range assembled {
		if tc == nil || (tc.ID == "" && tc.Function.Name == "") {
			continue
		}
		if tc.ID == "" {
			tc.ID = eventID()
		}
		if tc.Type == "" {
			tc.Type = "function"
		}
		args := strings.TrimSpace(tc.Function.Arguments)
		if args == "" {
			args = "{}"
		} else if !json.Valid([]byte(args)) {
			return nil, fmt.Errorf("openrouter: malformed tool call arguments for %q", tc.Function.Name)
		}
		tc.Function.Arguments = args
		msg.ToolCalls = append(msg.ToolCalls, *tc)

		rawInput := json.RawMessage(args)
		calls = append(calls, provider.Call{
			ID:    tc.ID,
			Name:  tc.Function.Name,
			Input: rawInput,
		})
		if evErr := c.event(provider.Event{
			Type:   "tool_call",
			CallID: tc.ID,
			Name:   tc.Function.Name,
			Input:  rawInput,
		}); evErr != nil {
			return nil, evErr
		}
	}

	c.messages = append(c.messages, msg)
	return calls, nil
}
