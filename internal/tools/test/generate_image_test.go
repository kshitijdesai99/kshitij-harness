package test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kh/internal/provider"
	"kh/internal/tools"
)

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, G: 120, B: 40, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestGenerateImageSavesWorkspaceFileAndReturnsVisualContext(t *testing.T) {
	dir := t.TempDir()
	pngBytes := tinyPNG(t)
	var gotReq provider.ImageGenRequest
	var notices []string

	tool := tools.GenerateImage(dir, func(s string) { notices = append(notices, s) }, func(_ context.Context, req provider.ImageGenRequest) (provider.ImageGenResult, error) {
		gotReq = req
		return provider.ImageGenResult{
			Data:          pngBytes,
			Format:        "png",
			Size:          "1024x1024",
			RevisedPrompt: "A warm illustration of a smiling orange cat",
		}, nil
	})

	if tool.Name != tools.GenerateImageToolName {
		t.Fatalf("tool name = %q", tool.Name)
	}
	res, err := tool.RunResult(context.Background(), json.RawMessage(`{"prompt":"cute orange cat","path":"cat.png","size":"1024x1024","quality":"high"}`))
	if err != nil {
		t.Fatalf("RunResult: %v", err)
	}
	if gotReq.Prompt != "cute orange cat" || gotReq.Size != "1024x1024" || gotReq.Quality != "high" || gotReq.OutputFormat != "png" {
		t.Fatalf("unexpected request: %+v", gotReq)
	}
	savedPath := filepath.Join(dir, "cat.png")
	diskBytes, err := os.ReadFile(savedPath)
	if err != nil {
		t.Fatalf("expected file at %s: %v", savedPath, err)
	}
	if !bytes.Equal(diskBytes, pngBytes) {
		t.Fatalf("saved bytes mismatch")
	}
	if len(res.Images) != 1 || !strings.HasPrefix(res.Images[0], "data:image/png;base64,") {
		t.Fatalf("expected visual preview in Result.Images, got %d", len(res.Images))
	}
	if !strings.Contains(res.Output, "./cat.png") || !strings.Contains(res.Output, "Revised prompt:") {
		t.Fatalf("unexpected output: %s", res.Output)
	}
	if len(notices) != 1 || notices[0] != "generate_image "+savedPath {
		t.Fatalf("unexpected notices: %v", notices)
	}
}

func TestGenerateImageSupportsInputImagesAndRejectsURLs(t *testing.T) {
	dir := t.TempDir()
	refPath := filepath.Join(dir, "ref.png")
	if err := os.WriteFile(refPath, tinyPNG(t), 0o644); err != nil {
		t.Fatal(err)
	}
	var gotInputs []string
	tool := tools.GenerateImage(dir, nil, func(_ context.Context, req provider.ImageGenRequest) (provider.ImageGenResult, error) {
		gotInputs = req.InputImages
		return provider.ImageGenResult{Data: tinyPNG(t), Format: "png"}, nil
	})

	if _, err := tool.RunResult(context.Background(), json.RawMessage(`{"prompt":"cat","path":"https://example.com/cat.png"}`)); err == nil {
		t.Fatalf("expected URL path rejection")
	}
	if _, err := tool.RunResult(context.Background(), json.RawMessage(`{"prompt":"add a hat","path":"out.png","input_images":["ref.png"]}`)); err != nil {
		t.Fatalf("RunResult with input_images: %v", err)
	}
	if len(gotInputs) != 1 || !strings.HasPrefix(gotInputs[0], "data:image/png;base64,") {
		t.Fatalf("expected encoded input image, got %v", gotInputs)
	}
	if got := tools.DescribeCall("generate_image", json.RawMessage(`{"path":"cat.png"}`)); len(got) != 1 || got[0] != "generate_image cat.png" {
		t.Fatalf("DescribeCall = %v", got)
	}
}
