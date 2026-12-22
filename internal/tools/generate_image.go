package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kh/internal/image"
	"kh/internal/provider"
)

const GenerateImageToolName = "generate_image"

// GenerateImage invokes the active provider's native image generation or image
// editing capability, writes the image to disk in the workspace, and returns
// the saved path plus the generated image in visual context for immediate
// inspection.
func GenerateImage(cwd string, notify func(string), generate func(context.Context, provider.ImageGenRequest) (provider.ImageGenResult, error)) Tool {
	return Tool{
		Name:        GenerateImageToolName,
		Description: "Generate or edit an image natively via the active provider and save to disk in cwd. Returns the saved path and loads the image into visual context (no extra view_image needed). Prefer over SVG/scripts unless code is requested.",
		Params: map[string]any{
			"prompt": map[string]any{
				"type":        "string",
				"description": "Image description or edit instructions.",
			},
			"path": map[string]any{
				"type":        "string",
				"description": "Output path (relative to cwd or absolute; default ./generated-*.png).",
			},
			"size": map[string]any{
				"type": "string",
				"enum": []string{"auto", "1024x1024", "1536x1024", "1024x1536"},
			},
			"quality": map[string]any{
				"type": "string",
				"enum": []string{"auto", "low", "medium", "high"},
			},
			"background": map[string]any{
				"type": "string",
				"enum": []string{"auto", "opaque", "transparent"},
			},
			"output_format": map[string]any{
				"type": "string",
				"enum": []string{"png", "jpeg", "webp"},
			},
			"input_images": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Optional local reference/source image paths to edit.",
			},
		},
		Required: []string{"prompt"},
		RunResult: func(ctx context.Context, input json.RawMessage) (provider.Result, error) {
			if err := ctx.Err(); err != nil {
				return provider.Result{}, err
			}
			var args struct {
				Prompt       string   `json:"prompt"`
				Path         string   `json:"path"`
				Size         string   `json:"size"`
				Quality      string   `json:"quality"`
				Background   string   `json:"background"`
				OutputFormat string   `json:"output_format"`
				InputImages  []string `json:"input_images"`
			}
			if err := json.Unmarshal(input, &args); err != nil {
				return provider.Result{}, fmt.Errorf("invalid generate_image input: %w", err)
			}
			prompt := strings.TrimSpace(args.Prompt)
			if prompt == "" {
				return provider.Result{}, fmt.Errorf("generate_image requires a nonblank prompt")
			}

			format := strings.ToLower(strings.TrimSpace(args.OutputFormat))
			if format == "jpg" {
				format = "jpeg"
			}
			outPath := strings.TrimSpace(args.Path)
			if outPath != "" {
				if strings.Contains(outPath, "://") || strings.HasPrefix(strings.ToLower(outPath), "data:") {
					return provider.Result{}, fmt.Errorf("generate_image path must be a local file path, not a URL")
				}
				if format == "" {
					switch strings.ToLower(filepath.Ext(outPath)) {
					case ".jpg", ".jpeg":
						format = "jpeg"
					case ".webp":
						format = "webp"
					case ".png":
						format = "png"
					}
				}
			}
			if format == "" {
				format = "png"
			}
			switch format {
			case "png", "jpeg", "webp":
			default:
				return provider.Result{}, fmt.Errorf("unsupported output_format %q (use png, jpeg, or webp)", format)
			}

			baseDir := cwd
			if baseDir == "" {
				baseDir, _ = os.Getwd()
			}
			if outPath == "" {
				ext := format
				if ext == "jpeg" {
					ext = "jpg"
				}
				outPath = filepath.Join(baseDir, fmt.Sprintf("generated-%s.%s", time.Now().Format("20060102-150405"), ext))
			} else if strings.HasPrefix(outPath, "~/") {
				home, err := os.UserHomeDir()
				if err != nil {
					return provider.Result{}, err
				}
				outPath = filepath.Join(home, outPath[2:])
			} else if !filepath.IsAbs(outPath) && baseDir != "" {
				outPath = filepath.Join(baseDir, outPath)
			}
			outPath = filepath.Clean(outPath)

			var refImages []string
			for _, p := range args.InputImages {
				p = strings.TrimSpace(p)
				if p == "" {
					continue
				}
				if strings.HasPrefix(p, "~/") {
					home, err := os.UserHomeDir()
					if err != nil {
						return provider.Result{}, err
					}
					p = filepath.Join(home, p[2:])
				} else if !filepath.IsAbs(p) && baseDir != "" {
					p = filepath.Join(baseDir, p)
				}
				dataURL, err := image.Read(p)
				if err != nil {
					return provider.Result{}, fmt.Errorf("read input_image %q: %w", p, err)
				}
				refImages = append(refImages, dataURL)
			}

			if generate == nil {
				return provider.Result{}, fmt.Errorf("active provider does not support native image generation")
			}

			res, err := generate(ctx, provider.ImageGenRequest{
				Prompt:       prompt,
				Size:         args.Size,
				Quality:      args.Quality,
				Background:   args.Background,
				OutputFormat: format,
				InputImages:  refImages,
			})
			if err != nil {
				return provider.Result{}, err
			}
			if len(res.Data) == 0 {
				return provider.Result{}, fmt.Errorf("provider returned empty image data")
			}

			if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
				return provider.Result{}, fmt.Errorf("create output directory: %w", err)
			}
			tmp, err := os.CreateTemp(filepath.Dir(outPath), ".kh-img-*")
			if err != nil {
				return provider.Result{}, fmt.Errorf("create temp image file: %w", err)
			}
			tmpName := tmp.Name()
			if _, err := tmp.Write(res.Data); err != nil {
				_ = tmp.Close()
				_ = os.Remove(tmpName)
				return provider.Result{}, fmt.Errorf("write image file: %w", err)
			}
			if err := tmp.Close(); err != nil {
				_ = os.Remove(tmpName)
				return provider.Result{}, fmt.Errorf("close image file: %w", err)
			}
			if err := os.Chmod(tmpName, 0o644); err != nil {
				_ = os.Remove(tmpName)
				return provider.Result{}, err
			}
			if err := os.Rename(tmpName, outPath); err != nil {
				_ = os.Remove(tmpName)
				return provider.Result{}, fmt.Errorf("save image file: %w", err)
			}

			if notify != nil {
				notify("generate_image " + outPath)
			}

			displayPath := outPath
			if baseDir != "" {
				if rel, err := filepath.Rel(baseDir, outPath); err == nil && !strings.HasPrefix(rel, "..") && rel != "." {
					displayPath = "./" + filepath.ToSlash(rel)
				}
			}

			actualFormat := res.Format
			if actualFormat == "" {
				actualFormat = format
			}
			var sb strings.Builder
			fmt.Fprintf(&sb, "Generated image saved to %s (%s", outPath, actualFormat)
			if res.Size != "" {
				fmt.Fprintf(&sb, ", %s", res.Size)
			}
			fmt.Fprintf(&sb, ", %d bytes).", len(res.Data))
			fmt.Fprintf(&sb, "\nEmbed in Markdown as: ![description](%s)", displayPath)
			if res.RevisedPrompt != "" {
				fmt.Fprintf(&sb, "\nRevised prompt: %s", res.RevisedPrompt)
			}

			var previewImages []string
			if encoded, encErr := image.Encode(res.Data); encErr == nil {
				previewImages = []string{encoded}
				sb.WriteString("\nThe generated image is attached directly in your visual context for immediate verification.")
			}

			return provider.Result{
				Output: sb.String(),
				Images: previewImages,
			}, nil
		},
	}
}
