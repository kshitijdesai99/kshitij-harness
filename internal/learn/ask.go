package learn

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
)

// hookError exposes only a fixed category. Provider errors and model responses
// can contain credentials or private conversation text and must not reach notices.
type hookError struct {
	reason string
	cause  error
}

func (e *hookError) Error() string { return e.reason }
func (e *hookError) Unwrap() error { return e.cause }

func requestError(ctx context.Context, stage string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		stage = "deadline exceeded"
	} else if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		stage = "canceled"
	} else if errors.Is(err, os.ErrPermission) {
		stage = "local permission denied"
	}
	return &hookError{reason: stage, cause: err}
}

// Ask runs a fresh tool-less model call. Retry an empty/malformed response once
// within the caller's existing deadline; transport retries belong to the provider.
func Ask(ctx context.Context, model Model, system, prompt string, v any) error {
	dst := reflect.ValueOf(v)
	if dst.Kind() != reflect.Pointer || dst.IsNil() {
		return &hookError{reason: "invalid response destination"}
	}
	var reason string
	for attempt := 0; attempt < 2; attempt++ {
		if err := ctx.Err(); err != nil {
			return requestError(ctx, "canceled", err)
		}
		if attempt == 1 {
			system += "\n\nYour previous reply could not be used (" + reason + "). Return exactly one JSON object matching the requested fields and types. Use valid JSON escaping, including doubled backslashes for LaTeX. No commentary, Markdown, or additional objects."
		}
		out := &capture{}
		p, err := model(system, out)
		if err != nil {
			return requestError(ctx, "model setup failed", err)
		}
		calls, err := p.Step(ctx, prompt, nil)
		if err != nil {
			return requestError(ctx, "provider request failed", err)
		}
		if len(calls) != 0 {
			return &hookError{reason: "unexpected tool call"}
		}
		reason = decodeReply(out.text.String(), dst)
		if reason == "" {
			return nil
		}
	}
	return &hookError{reason: reason + " after retry"}
}

// Report only fixed categories. Decoder errors and rejected values can include
// private material. A failed attempt must not populate even part of dst.
func decodeReply(text string, dst reflect.Value) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return "empty model response"
	}
	// Permit Markdown fences and surrounding prose, but never pick a note
	// from a top-level array or silently choose between multiple objects.
	if !strings.HasPrefix(text, "{") && json.Valid([]byte(text)) {
		return "expected JSON object"
	}
	start := strings.IndexAny(text, "[{")
	if start < 0 {
		return "missing JSON object"
	}
	if text[start] != '{' {
		return "expected JSON object"
	}
	decoder := json.NewDecoder(strings.NewReader(text[start:]))
	decoded := reflect.New(dst.Elem().Type())
	if err := decoder.Decode(decoded.Interface()); err != nil {
		var mismatch *json.UnmarshalTypeError
		if errors.As(err, &mismatch) {
			return "incorrect JSON field type"
		}
		return "malformed JSON"
	}
	if strings.ContainsAny(text[start+int(decoder.InputOffset()):], "{}[]") {
		return "ambiguous JSON response"
	}
	if notes, ok := decoded.Interface().(*noteResponse); ok && notes.Save == nil {
		return "missing save array"
	}
	dst.Elem().Set(decoded.Elem())
	return ""
}
