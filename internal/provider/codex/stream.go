package codex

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

type streamError struct {
	Message string `json:"message"`
	Code    string `json:"code"`
	Type    string `json:"type"`
}

func (e streamError) detail() string {
	var parts []string
	for _, s := range []string{e.Message, e.Code, e.Type} {
		if s = strings.TrimSpace(s); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "; ")
}

// readStream is adapter-specific: the loop and renderer never see SSE events.
func (c *Client) readStream(r io.Reader) (returned []provider.Call, err error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 16<<20)
	var calls []provider.Call
	displayed, completed := false, false
	phase, messageID, hadDelta := "", "", false
	messageEnd := func(status string) error {
		if messageID == "" {
			return nil
		}
		err := c.event(provider.Event{Type: "assistant_end", MessageID: messageID, Phase: phase, Status: status})
		messageID = ""
		return err
	}
	defer func() {
		if messageID != "" {
			err = errors.Join(err, messageEnd("interrupted"))
		}
		if displayed || completed {
			provider.Reply(c.out, "\n", phase)
		}
		provider.FlushReply(c.out)
	}()
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok {
			continue
		}
		if data == "[DONE]" {
			break
		}
		var ev struct {
			Type     string         `json:"type"`
			Delta    string         `json:"delta"`
			Item     map[string]any `json:"item"`
			Message  string         `json:"message"`
			Code     string         `json:"code"`
			Error    streamError    `json:"error"`
			Response struct {
				Error streamError `json:"error"`
				Usage *struct {
					In      int `json:"input_tokens"`
					Out     int `json:"output_tokens"`
					Details struct {
						Cached int `json:"cached_tokens"`
					} `json:"input_tokens_details"`
					OutDetails struct {
						Think int `json:"reasoning_tokens"`
					} `json:"output_tokens_details"`
				} `json:"usage"`
			} `json:"response"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return nil, fmt.Errorf("codex: invalid stream event: %w", err)
		}
		// Terminal events can report usage even if the model did not finish.
		// Each of these events returns below, so an attempt contributes at most once.
		switch ev.Type {
		case "response.completed", "response.incomplete", "response.failed":
			if u := ev.Response.Usage; u != nil {
				c.stats.UsageReports++
				c.stats.In += u.In
				c.stats.Cached += u.Details.Cached
				c.stats.Out += u.Out
				c.stats.Think += u.OutDetails.Think
				c.stats.Context = u.In + u.Out
			}
		}
		switch ev.Type {
		case "response.output_item.added":
			if ev.Item["type"] == "message" {
				if err := messageEnd("interrupted"); err != nil {
					return nil, err
				}
				phase, _ = ev.Item["phase"].(string)
				messageID, _ = ev.Item["id"].(string)
				if messageID == "" {
					messageID = eventID()
				}
				hadDelta = false
			}
			if c.stats.TTFT == 0 {
				c.stats.TTFT = time.Since(c.start)
			}
		case "response.output_text.delta":
			if ev.Delta != "" {
				displayed = true
			}
			if ev.Delta != "" {
				if messageID == "" {
					messageID = eventID()
					hadDelta = false
				}
				if err := c.event(provider.Event{Type: "assistant_delta", MessageID: messageID, Phase: phase, Text: ev.Delta}); err != nil {
					return nil, err
				}
				hadDelta = true
			}
			provider.Reply(c.out, ev.Delta, phase)
		case "response.image_generation_call.in_progress", "response.image_generation_call.generating":
			provider.Progress(c.out, "generating image")
		case "response.output_item.done":
			if ev.Item == nil {
				return nil, fmt.Errorf("codex: missing output item")
			}
			if ev.Item["type"] == "message" && ev.Item["role"] == "assistant" {
				if messageID == "" {
					messageID, _ = ev.Item["id"].(string)
					if messageID == "" {
						messageID = eventID()
					}
				}
				phase, _ = ev.Item["phase"].(string)
				if !hadDelta {
					if content, ok := ev.Item["content"].([]any); ok {
						for _, part := range content {
							if p, ok := part.(map[string]any); ok && p["type"] == "output_text" {
								if text, ok := p["text"].(string); ok {
									if err := c.event(provider.Event{Type: "assistant_delta", MessageID: messageID, Phase: phase, Text: text}); err != nil {
										return nil, err
									}
								}
							}
						}
					}
				}
				if err := messageEnd("completed"); err != nil {
					return nil, err
				}
				hadDelta = false
			}
			delete(ev.Item, "id")
			// Provider/model output can never confer host-injected memory origin.
			delete(ev.Item, memoryOriginKey)
			delete(ev.Item, compactOutputKey)
			c.input = append(c.input, ev.Item)
			if ev.Item["type"] == "web_search_call" {
				action, _ := ev.Item["action"].(map[string]any)
				if s := webAction(action); s != "" {
					displayed = true
					if err := c.event(provider.Event{Type: "hosted_action", Name: "web_search", Text: s}); err != nil {
						return nil, err
					}
					c.out.Action(s)
				}
			}
			if ev.Item["type"] == "function_call" {
				id, _ := ev.Item["call_id"].(string)
				name, _ := ev.Item["name"].(string)
				args, _ := ev.Item["arguments"].(string)
				if id == "" || name == "" || !json.Valid([]byte(args)) {
					return nil, fmt.Errorf("codex: invalid tool call")
				}
				if err := c.event(provider.Event{Type: "tool_call", CallID: id, Name: name, Input: json.RawMessage(args)}); err != nil {
					return nil, err
				}
				calls = append(calls, provider.Call{ID: id, Name: name, Input: json.RawMessage(args)})
			}
		case "response.completed":
			if err := messageEnd("completed"); err != nil {
				return nil, err
			}
			completed = true
			return calls, nil
		case "response.failed", "error":
			detail := ev.Error.detail()
			if ev.Type == "response.failed" {
				if responseDetail := ev.Response.Error.detail(); responseDetail != "" {
					detail = responseDetail
				}
			}
			if detail == "" {
				detail = (streamError{Message: ev.Message, Code: ev.Code}).detail()
			}
			if detail == "" {
				detail = "stream error"
				if ev.Type == "response.failed" {
					detail = "response failed"
				}
			}
			return nil, fmt.Errorf("codex: %s", detail)
		case "response.incomplete":
			return nil, fmt.Errorf("codex: reply was cut off")
		}
	}
	if err := sc.Err(); err != nil {
		if err == bufio.ErrTooLong {
			return nil, fmt.Errorf("codex: stream: %w", err)
		}
		return nil, &streamDisconnect{err: fmt.Errorf("codex: stream: %w", err), displayed: displayed}
	}
	return nil, &streamDisconnect{err: fmt.Errorf("codex: stream ended before response.completed"), displayed: displayed}
}
