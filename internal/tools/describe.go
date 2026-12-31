package tools

import (
	"encoding/json"
	"fmt"
	"strings"
)

// CommandLabel is shared by live shell approval and saved-call replay.
func CommandLabel(command string) string { return "$ " + command }

// DescribeCall formats a saved tool call by its declared name, never by guessing
// from argument fields. Unknown tools retain their identity without displaying
// arbitrary arguments (which may contain secrets or large edit payloads).
func DescribeCall(name string, input json.RawMessage) []string {
	var args struct {
		Command, CommandLine, Path, Action, Address, Name, Query, URL, Selector, Label string
		StartLine, EndLine                                                             int
		Edits                                                                          []struct{ Path string }
	}
	if json.Unmarshal(input, &args) != nil {
		return []string{toolLabel(name)}
	}
	switch name {
	case InvokeToolName:
		// Never display nested argument values: they may hold credentials or
		// large payloads. Only a syntactically safe underlying identity is shown.
		if registryName(args.Name) {
			return []string{toolLabel(args.Name)}
		}
	case "bash":
		if args.Command != "" {
			return []string{CommandLabel(args.Command)}
		}
	case "run_command":
		if args.CommandLine != "" {
			return []string{CommandLabel(args.CommandLine)}
		}
		if args.Command != "" {
			return []string{CommandLabel(args.Command)}
		}
	case "read_file", "write_file", "edit_file":
		if args.Path != "" {
			p := args.Path
			if args.StartLine > 0 {
				if args.EndLine >= args.StartLine {
					p = fmt.Sprintf("%s:%d-%d", p, args.StartLine, args.EndLine)
				} else {
					p = fmt.Sprintf("%s:%d", p, args.StartLine)
				}
			}
			return []string{name + " " + p}
		}
	case "search_web":
		if args.Query != "" {
			return []string{"search_web " + args.Query}
		}
	case "edit":
		var paths []string
		seen := make(map[string]bool)
		for _, edit := range args.Edits {
			if edit.Path != "" && !seen[edit.Path] {
				paths = append(paths, "edit "+edit.Path)
				seen[edit.Path] = true
			}
		}
		if len(paths) > 0 {
			return paths
		}
		if args.Path != "" {
			return []string{"edit " + args.Path}
		}
	case "view_image":
		if args.Path != "" {
			return []string{"view_image " + args.Path}
		}
	case "generate_image":
		if args.Path != "" {
			return []string{"generate_image " + args.Path}
		}
		return []string{"generate_image"}
	case "visual":
		return []string{strings.TrimSpace("visual " + args.Action + " " + args.Name)}
	case "memory":
		return []string{strings.TrimSpace("memory " + args.Action)}
	case "browser":
		parts := []string{"browser"}
		if args.Action != "" {
			parts = append(parts, args.Action)
		}
		switch {
		case args.URL != "":
			parts = append(parts, args.URL)
		case args.Selector != "":
			parts = append(parts, args.Selector)
		case args.Label != "":
			parts = append(parts, args.Label)
		}
		return []string{strings.Join(parts, " ")}
	case "delegate":
		if args.Name != "" {
			return []string{"delegate " + args.Name}
		}
	case "agents":
		label := strings.TrimSpace("agents " + args.Action)
		if args.Action == "spawn" && args.Name != "" {
			label += " " + args.Name
		}
		if (args.Action == "send" || args.Action == "peek") && args.Address != "" {
			label += " " + args.Address
		}
		return []string{label}
	}
	return []string{toolLabel(name)}
}

func toolLabel(name string) string {
	if name == "" {
		return "tool [unknown]"
	}
	return "tool " + name
}
