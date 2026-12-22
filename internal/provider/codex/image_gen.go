package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"kh/internal/provider"
)

// GenerateImage invokes OpenAI Codex's native hosted `image_generation` tool
// in a dedicated stateless Responses API request so generated base64 blobs
// never bloat conversation history. Supports both text-to-image generation and
// image editing when InputImages are provided.
func (c *Client) GenerateImage(ctx context.Context, req provider.ImageGenRequest) (provider.ImageGenResult, error) {
	if err := ctx.Err(); err != nil {
		return provider.ImageGenResult{}, err
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return provider.ImageGenResult{}, fmt.Errorf("codex: image generation requires a prompt")
	}

	toolSpec := map[string]any{"type": "image_generation"}
	if s := strings.TrimSpace(req.Size); s != "" && s != "auto" {
		toolSpec["size"] = s
	}
	if q := strings.TrimSpace(req.Quality); q != "" && q != "auto" {
		toolSpec["quality"] = q
	}
	if bg := strings.TrimSpace(req.Background); bg != "" && bg != "auto" {
		toolSpec["background"] = bg
	}
	if format := strings.ToLower(strings.TrimSpace(req.OutputFormat)); format != "" {
		toolSpec["output_format"] = format
	}

	content := []map[string]any{{"type": "input_text", "text": prompt}}
	for _, imgURL := range req.InputImages {
		if strings.TrimSpace(imgURL) != "" {
			content = append(content, map[string]any{"type": "input_image", "image_url": imgURL})
		}
	}

	payload, err := json.Marshal(map[string]any{
		"model":        c.model,
		"instructions": "Generate the requested image using the image_generation tool.",
		"input": []map[string]any{{
			"type":    "message",
			"role":    "user",
			"content": content,
		}},
		"tools":       []map[string]any{toolSpec},
		"tool_choice": map[string]any{"type": "image_generation"},
		"store":       false,
		"stream":      true,
	})
	if err != nil {
		return provider.ImageGenResult{}, err
	}

	access, account, err := Token(ctx)
	if err != nil {
		return provider.ImageGenResult{}, err
	}

	provider.Progress(c.out, "generating image")
	res, expired, err := c.doImageGenRequest(ctx, payload, access, account)
	if err != nil && expired {
		access, account, err = token(ctx, access)
		if err != nil {
			return provider.ImageGenResult{}, err
		}
		res, _, err = c.doImageGenRequest(ctx, payload, access, account)
	}
	return res, err
}

func (c *Client) doImageGenRequest(ctx context.Context, payload []byte, access, account string) (provider.ImageGenResult, bool, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, codexURL, bytes.NewReader(payload))
	if err != nil {
		return provider.ImageGenResult{}, false, err
	}
	setHeaders(httpReq, access, account)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("session_id", c.session)

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return provider.ImageGenResult{}, false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		text := strings.TrimSpace(string(body))
		expired := resp.StatusCode == http.StatusUnauthorized && tokenExpired(body)
		return provider.ImageGenResult{}, expired, fmt.Errorf("codex image_generation: status %d: %s", resp.StatusCode, text)
	}

	sc := bufio.NewScanner(resp.Body)
	// Base64-encoded high-res PNGs can easily reach several MB.
	sc.Buffer(nil, 32<<20)
	var out provider.ImageGenResult
	var gotImage bool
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
			Item     map[string]any `json:"item"`
			Message  string         `json:"message"`
			Code     string         `json:"code"`
			Error    streamError    `json:"error"`
			Response struct {
				Error streamError `json:"error"`
			} `json:"response"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return provider.ImageGenResult{}, false, fmt.Errorf("codex image_generation: invalid stream event: %w", err)
		}
		switch ev.Type {
		case "response.image_generation_call.generating", "response.image_generation_call.in_progress":
			provider.Progress(c.out, "generating image")
		case "response.output_item.done":
			if ev.Item != nil && ev.Item["type"] == "image_generation_call" {
				b64, _ := ev.Item["result"].(string)
				if b64 == "" {
					if status, _ := ev.Item["status"].(string); status != "" && status != "completed" {
						return provider.ImageGenResult{}, false, fmt.Errorf("codex image_generation: item ended with status %q", status)
					}
					continue
				}
				decoded, err := base64.StdEncoding.DecodeString(b64)
				if err != nil {
					return provider.ImageGenResult{}, false, fmt.Errorf("codex image_generation: decode base64: %w", err)
				}
				format, _ := ev.Item["output_format"].(string)
				if format == "" {
					format = "png"
				}
				size, _ := ev.Item["size"].(string)
				revised, _ := ev.Item["revised_prompt"].(string)
				out = provider.ImageGenResult{
					Data:          decoded,
					Format:        strings.ToLower(format),
					Size:          size,
					RevisedPrompt: revised,
				}
				gotImage = true
			}
		case "response.failed", "error":
			detail := ev.Error.detail()
			if ev.Type == "response.failed" {
				if rd := ev.Response.Error.detail(); rd != "" {
					detail = rd
				}
			}
			if detail == "" {
				detail = (streamError{Message: ev.Message, Code: ev.Code}).detail()
			}
			if detail == "" {
				detail = "image generation failed"
			}
			return provider.ImageGenResult{}, false, fmt.Errorf("codex image_generation: %s", detail)
		case "response.completed":
			if gotImage {
				return out, false, nil
			}
		}
	}
	if err := sc.Err(); err != nil {
		return provider.ImageGenResult{}, false, fmt.Errorf("codex image_generation: stream: %w", err)
	}
	if !gotImage {
		return provider.ImageGenResult{}, false, fmt.Errorf("codex image_generation: response completed without image output")
	}
	return out, false, nil
}

var _ provider.ImageGenerator = (*Client)(nil)
