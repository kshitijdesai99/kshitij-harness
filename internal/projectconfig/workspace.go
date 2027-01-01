// Explicit workspace actions. Inspection is inert; preparation and decision
// recording are the only actions that write, confined to the resolved root.
package projectconfig

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"kh/internal/tools"
)

type workspaceArgs struct {
	Action       string `json:"action"`
	Directory    string `json:"directory"`
	Root         string `json:"root"`
	DecisionPath string `json:"decision_path"`
	Title        string `json:"title"`
	Rationale    string `json:"rationale"`
	Affected     string `json:"affected"`
	Verification string `json:"verification"`
	Status       string `json:"status"`
	Detail       string `json:"detail"`
	Offset       int    `json:"offset"`
	Limit        int    `json:"limit"`
}

// Serializes size checks and appends across tool instances in this process.
var workspaceWrites sync.Mutex

func workspaceTool() tools.Tool {
	return tools.Tool{
		Name:           "workspace",
		PreserveOutput: true,
		Description:    "Inspect target binding guidance, source counts and decision_path without writes or execution. Use detail=decisions for bounded decision text; project_capability searches/reads references. Prepare creates .agents at the workspace root. Record appends meaningful dated decisions with rationale, affected areas, verification and status; never secrets or logs. Inspect the existing convention before writing.",
		Params: map[string]any{
			"action":        map[string]any{"type": "string", "enum": []string{"inspect", "prepare", "record"}},
			"directory":     map[string]any{"type": "string", "description": "Existing target directory; nested guidance applies here."},
			"root":          map[string]any{"type": "string", "description": "Optional explicit existing non-Git workspace root containing directory. Git targets always use the nearest Git root. Otherwise the nearest ancestor with .agents, or directory itself, is used."},
			"decision_path": map[string]any{"type": "string", "description": "Optional root-relative Markdown file for an existing decision convention, defaults to .agents/decisions.md. Parent must exist; no traversal or symlinks."},
			"detail":        map[string]any{"type": "string", "enum": []string{"decisions"}, "description": "Optional inspect detail: retrieve bounded decision text instead of guidance. Default inspection includes neither catalog nor historical decision prose."},
			"offset":        map[string]any{"type": "integer", "minimum": 0, "description": "Decision text byte offset (inspect detail=decisions); use next_offset from the preceding page."},
			"limit":         map[string]any{"type": "integer", "minimum": 1, "maximum": 16384, "description": "Decision text page byte limit, default 8192 (inspect detail=decisions)."},
			"title":         map[string]any{"type": "string", "description": "Decision heading (record)."},
			"rationale":     map[string]any{"type": "string", "description": "Why the decision was made (record)."},
			"affected":      map[string]any{"type": "string", "description": "Affected areas/files (record)."},
			"verification":  map[string]any{"type": "string", "description": "Verification evidence and outstanding work; do not claim unrun checks (record)."},
			"status":        map[string]any{"type": "string", "enum": []string{"proposed", "implemented", "superseded"}, "description": "Decision state (record); when superseding, identify the prior decision in rationale."},
		},
		Required: []string{"action", "directory"},
		Run: func(ctx context.Context, input json.RawMessage) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			var args workspaceArgs
			if err := json.Unmarshal(input, &args); err != nil {
				return "", fmt.Errorf("workspace input: %w", err)
			}
			if args.Action != "inspect" && args.Action != "prepare" && args.Action != "record" {
				return "", fmt.Errorf("unknown workspace action %q", args.Action)
			}
			directory, err := workspaceDirectory(args.Directory)
			if err != nil {
				return "", err
			}
			root, err := workspaceRoot(directory, args.Root)
			if err != nil {
				return "", err
			}
			path, err := decisionPath(args.DecisionPath)
			if err != nil {
				return "", err
			}
			if args.Action == "inspect" {
				return inspectWorkspace(ctx, directory, root, path, args)
			}
			workspaceWrites.Lock()
			defer workspaceWrites.Unlock()
			if err := ctx.Err(); err != nil {
				return "", err
			}
			// Pin the root and reject pre-existing symlink components. os.Root also
			// prevents symlink swaps from redirecting writes outside this root.
			if err := safeAssetPath(root, root); err != nil {
				return "", err
			}
			handle, err := os.OpenRoot(root)
			if err != nil {
				return "", err
			}
			defer handle.Close()
			if args.Action == "prepare" {
				if err := handle.Mkdir(".agents", 0700); err != nil && !os.IsExist(err) {
					return "", err
				}
				info, err := handle.Lstat(".agents")
				if err != nil {
					return "", err
				}
				if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
					return "", fmt.Errorf(".agents must be a real directory")
				}
				return workspaceJSON(map[string]string{"root": root, "agents": filepath.Join(root, ".agents")})
			}
			entry, err := decisionEntry(args)
			if err != nil {
				return "", err
			}
			slashed := filepath.ToSlash(path)
			if slashed == ".agents" || strings.HasPrefix(slashed, ".agents/") {
				info, err := handle.Lstat(".agents")
				if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
					return "", fmt.Errorf("prepare the workspace first: .agents must be a real directory")
				}
			}
			full := filepath.Join(root, path)
			if err := safeAssetPath(filepath.Dir(full), root); err != nil {
				return "", err
			}
			if dir := filepath.Dir(path); dir != "." {
				dirInfo, err := handle.Lstat(dir)
				if err != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
					return "", fmt.Errorf("decision parent directory must exist inside root")
				}
			}
			info, err := handle.Lstat(path)
			if err == nil {
				if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
					return "", fmt.Errorf("decision file must be a regular, non-symlink file")
				}
				local := &loader{config: &Config{}}
				data, ok := local.read(full)
				if !ok {
					return "", fmt.Errorf("cannot append decisions: %s", strings.Join(local.config.Warnings, "; "))
				}
				if len(data)+len(entry) > maxFile {
					return "", fmt.Errorf("decision file would exceed 512 KiB; choose a new decision_path matching the local convention")
				}
			} else if !os.IsNotExist(err) {
				return "", err
			}
			file, err := handle.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
			if err != nil {
				return "", err
			}
			_, writeErr := file.WriteString(entry)
			closeErr := file.Close()
			if writeErr != nil {
				return "", writeErr
			}
			if closeErr != nil {
				return "", closeErr
			}
			return workspaceJSON(map[string]string{"root": root, "decision_path": full, "status": args.Status})
		},
	}
}

func workspaceDirectory(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("workspace directory is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	absolute, err = filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("workspace target is not a directory")
	}
	return absolute, nil
}

func workspaceRoot(directory, explicit string) (string, error) {
	gitRoot, agentsRoot := "", ""
	for path := directory; ; path = filepath.Dir(path) {
		if info, err := os.Lstat(filepath.Join(path, ".git")); err == nil && (info.IsDir() || info.Mode().IsRegular()) {
			gitRoot = path
			break
		}
		if agentsRoot == "" {
			if info, err := os.Lstat(filepath.Join(path, ".agents")); err == nil && info.IsDir() {
				agentsRoot = path
			}
		}
		if filepath.Dir(path) == path {
			break
		}
	}
	if explicit != "" {
		root, err := workspaceDirectory(explicit)
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(root, directory)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("workspace root must contain target directory")
		}
		if gitRoot != "" && root != gitRoot {
			return "", fmt.Errorf("Git workspace root is %s", gitRoot)
		}
		return root, nil
	}
	if gitRoot != "" {
		return gitRoot, nil
	}
	if agentsRoot != "" {
		return agentsRoot, nil
	}
	return directory, nil
}

func decisionPath(path string) (string, error) {
	if path == "" {
		return filepath.Join(".agents", "decisions.md"), nil
	}
	if filepath.IsAbs(path) || filepath.Ext(path) != ".md" {
		return "", fmt.Errorf("decision_path must be root-relative Markdown")
	}
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if part == ".." || part == ".git" || sensitive(part) {
			return "", fmt.Errorf("unsafe decision_path")
		}
	}
	return filepath.Clean(path), nil
}

func decisionEntry(args workspaceArgs) (string, error) {
	if args.Status != "proposed" && args.Status != "implemented" && args.Status != "superseded" {
		return "", fmt.Errorf("record status must be proposed, implemented or superseded")
	}
	for _, field := range []struct{ name, value string }{{"title", args.Title}, {"rationale", args.Rationale}, {"affected", args.Affected}, {"verification", args.Verification}} {
		if strings.TrimSpace(field.value) == "" || len(field.value) > 16*1024 || !utf8.ValidString(field.value) || strings.ContainsRune(field.value, 0) {
			return "", fmt.Errorf("record %s must be nonempty UTF-8 text, at most 16 KiB", field.name)
		}
	}
	if strings.ContainsAny(args.Title, "\r\n") {
		return "", fmt.Errorf("decision title must be a single line")
	}
	return fmt.Sprintf("\n\n## %s — %s\n\n- Status: %s\n- Rationale: %s\n- Affected: %s\n- Verification / outstanding: %s\n", time.Now().Format("2006-01-02"), strings.TrimSpace(args.Title), args.Status, strings.TrimSpace(args.Rationale), strings.TrimSpace(args.Affected), strings.TrimSpace(args.Verification)), nil
}

func inspectWorkspace(ctx context.Context, directory, root, path string, args workspaceArgs) (string, error) {
	snapshot, err := Resolve(ctx, directory)
	c := snapshot.Config
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if args.Detail != "" && args.Detail != "decisions" {
		return "", fmt.Errorf("unknown workspace detail %q", args.Detail)
	}
	full := filepath.Join(root, path)
	if args.Detail == "" {
		return workspaceJSON(struct {
			Directory    string `json:"directory"`
			Root         string `json:"root"`
			Guidance     string `json:"guidance"`
			Capabilities int    `json:"capability_count"`
			Servers      int    `json:"mcp_count"`
			DecisionPath string `json:"decision_path"`
			WarningCount int    `json:"warning_count"`
		}{directory, root, c.Prompt, len(c.assets), len(c.Servers), full, len(c.Warnings)})
	}
	if args.Offset < 0 || args.Limit < 0 || args.Limit > 16384 {
		return "", fmt.Errorf("decision offset must be nonnegative and limit at most 16384 bytes")
	}
	if args.Limit == 0 {
		args.Limit = 8192
	}
	decisions := ""
	var warnings []string
	if _, err := os.Lstat(full); !os.IsNotExist(err) {
		if err := safeAssetPath(full, root); err != nil {
			warnings = append(warnings, err.Error())
		} else {
			local := &loader{config: &Config{}}
			if data, ok := local.read(full); ok {
				decisions = string(data)
			}
			warnings = append(warnings, local.config.Warnings...)
		}
	}
	if args.Offset > len(decisions) || args.Offset < len(decisions) && !utf8.RuneStart(decisions[args.Offset]) {
		return "", fmt.Errorf("decision offset must be within text at a UTF-8 boundary")
	}
	end := args.Offset + args.Limit
	if end > len(decisions) {
		end = len(decisions)
	}
	for end > args.Offset && end < len(decisions) && !utf8.RuneStart(decisions[end]) {
		end--
	}
	if end == args.Offset && end < len(decisions) {
		return "", fmt.Errorf("decision limit is too small for the next UTF-8 character")
	}
	return workspaceJSON(struct {
		DecisionPath string   `json:"decision_path"`
		Decisions    string   `json:"decisions"`
		NextOffset   int      `json:"next_offset"`
		Truncated    bool     `json:"truncated"`
		Warnings     []string `json:"warnings,omitempty"`
	}{full, decisions[args.Offset:end], end, end < len(decisions), warnings})
}

func workspaceJSON(value any) (string, error) {
	data, err := json.Marshal(value)
	return string(data), err
}
