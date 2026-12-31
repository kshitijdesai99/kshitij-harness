package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"kh/internal/browser"
)

// Browser exposes a single structured tool for driving an isolated Chromium browser session.
func Browser(ctrl *browser.Controller) Tool {
	return Tool{
		Name:        "browser",
		Description: "Drive an isolated visible Chromium browser. Actions: navigate, click, type, press, scroll, wait, snapshot, screenshot, console, tabs, close. Loopback origins (localhost, 127.0.0.1, [::1]) are allowed; unapproved external origins return ORIGIN_APPROVAL_REQUIRED.",
		Params: map[string]any{
			"action": map[string]any{
				"type":        "string",
				"enum":        []string{"navigate", "click", "type", "press", "scroll", "wait", "snapshot", "screenshot", "console", "tabs", "close"},
				"description": "Browser action to perform",
			},
			"url":        map[string]any{"type": "string", "description": "Target http/https URL (for navigate)"},
			"selector":   map[string]any{"type": "string", "description": "CSS selector (for click, type, or wait)"},
			"text":       map[string]any{"type": "string", "description": "Text to type (for type)"},
			"clear":      map[string]any{"type": "boolean", "description": "Clear existing field text before typing (for type)"},
			"key":        map[string]any{"type": "string", "description": "Key name such as Enter, Tab, Escape, ArrowDown (for press)"},
			"delta_y":    map[string]any{"type": "integer", "description": "Vertical scroll delta in pixels (for scroll)"},
			"timeout_ms": map[string]any{"type": "integer", "description": "Timeout in milliseconds (for wait)"},
			"label":      map[string]any{"type": "string", "description": "Short filename label (for screenshot)"},
			"full_page":  map[string]any{"type": "boolean", "description": "Capture the full scrollable page (for screenshot)"},
		},
		Required: []string{"action"},
		Run: func(ctx context.Context, input json.RawMessage) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if ctrl == nil {
				return "", fmt.Errorf("browser controller unavailable")
			}
			var args struct {
				Action    string `json:"action"`
				URL       string `json:"url"`
				Selector  string `json:"selector"`
				Text      string `json:"text"`
				Clear     bool   `json:"clear"`
				Key       string `json:"key"`
				DeltaY    int    `json:"delta_y"`
				TimeoutMs int    `json:"timeout_ms"`
				Label     string `json:"label"`
				FullPage  bool   `json:"full_page"`
			}
			if err := json.Unmarshal(input, &args); err != nil {
				return "", fmt.Errorf("invalid browser input: %w", err)
			}
			action := strings.ToLower(strings.TrimSpace(args.Action))
			switch action {
			case "navigate":
				res, err := ctrl.Navigate(ctx, args.URL)
				if err != nil {
					return "", err
				}
				return marshalBrowserResult(res)
			case "click":
				if err := ctrl.Click(ctx, args.Selector); err != nil {
					return "", err
				}
				return marshalBrowserResult(map[string]any{"ok": true, "action": "click", "selector": args.Selector})
			case "type":
				if err := ctrl.Type(ctx, args.Selector, args.Text, args.Clear); err != nil {
					return "", err
				}
				return marshalBrowserResult(map[string]any{"ok": true, "action": "type", "selector": args.Selector})
			case "press":
				if err := ctrl.Press(ctx, args.Key); err != nil {
					return "", err
				}
				return marshalBrowserResult(map[string]any{"ok": true, "action": "press", "key": args.Key})
			case "scroll":
				res, err := ctrl.Scroll(ctx, args.DeltaY)
				if err != nil {
					return "", err
				}
				return marshalBrowserResult(res)
			case "wait":
				if err := ctrl.Wait(ctx, args.Selector, args.TimeoutMs); err != nil {
					return "", err
				}
				return marshalBrowserResult(map[string]any{"ok": true, "action": "wait"})
			case "snapshot":
				res, err := ctrl.Snapshot(ctx)
				if err != nil {
					return "", err
				}
				return marshalBrowserResult(res)
			case "screenshot":
				res, err := ctrl.Screenshot(ctx, args.Label, args.FullPage)
				if err != nil {
					return "", err
				}
				return marshalBrowserResult(res)
			case "console":
				errs := ctrl.Console(ctx)
				if errs == nil {
					errs = []string{}
				}
				return marshalBrowserResult(map[string]any{"errors": errs})
			case "tabs":
				tabs, err := ctrl.Tabs(ctx)
				if err != nil {
					return "", err
				}
				if tabs == nil {
					tabs = []browser.TabInfo{}
				}
				return marshalBrowserResult(map[string]any{"tabs": tabs})
			case "close":
				if err := ctrl.Close(); err != nil {
					return "", err
				}
				return marshalBrowserResult(map[string]any{"ok": true, "action": "close"})
			default:
				return "", fmt.Errorf("unknown browser action %q", args.Action)
			}
		},
	}
}

func marshalBrowserResult(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
