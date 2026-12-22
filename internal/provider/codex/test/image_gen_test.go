package test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"kh/internal/config"
	"kh/internal/provider"
	"kh/internal/provider/codex"
)

func TestCodexGenerateImageStreamsNativeImageGenerationTool(t *testing.T) {
	mockCodex(t, "")
	var capturedBody map[string]any
	fakeImg := []byte("\x89PNG\r\n\x1a\nfake-png-bytes")
	encoded := base64.StdEncoding.EncodeToString(fakeImg)

	http.DefaultClient.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(req.Body)
		_ = json.Unmarshal(raw, &capturedBody)
		sse := strings.Join([]string{
			`data: {"type":"response.image_generation_call.generating"}`,
			`data: {"type":"response.output_item.done","item":{"type":"image_generation_call","status":"completed","size":"1024x1024","output_format":"png","revised_prompt":"A cute tabby cat","result":"` + encoded + `"}}`,
			`data: {"type":"response.completed"}`,
			`data: [DONE]`,
			"",
		}, "\n")
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       io.NopCloser(bytes.NewBufferString(sse)),
		}, nil
	})

	client := codex.New(config.Config{Model: "gpt-test", Effort: "low"}, nil, nil)
	res, err := client.GenerateImage(context.Background(), provider.ImageGenRequest{
		Prompt:       "cute tabby cat",
		Size:         "1024x1024",
		Quality:      "high",
		OutputFormat: "png",
		InputImages:  []string{"data:image/png;base64,AAAA"},
	})
	if err != nil {
		t.Fatalf("GenerateImage: %v", err)
	}
	if !bytes.Equal(res.Data, fakeImg) {
		t.Fatalf("decoded bytes mismatch: got %q", res.Data)
	}
	if res.Format != "png" || res.Size != "1024x1024" || res.RevisedPrompt != "A cute tabby cat" {
		t.Fatalf("unexpected result metadata: %+v", res)
	}
	tc, _ := capturedBody["tool_choice"].(map[string]any)
	if tc["type"] != "image_generation" {
		t.Fatalf("expected forced image_generation tool_choice, got %#v", capturedBody["tool_choice"])
	}
	toolsArr, _ := capturedBody["tools"].([]any)
	if len(toolsArr) != 1 {
		t.Fatalf("expected 1 image_generation tool, got %#v", toolsArr)
	}
	spec, _ := toolsArr[0].(map[string]any)
	if spec["type"] != "image_generation" || spec["size"] != "1024x1024" || spec["quality"] != "high" {
		t.Fatalf("unexpected tool spec: %#v", spec)
	}
}
