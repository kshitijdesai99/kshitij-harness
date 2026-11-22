package test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"kh/internal/agent"
	"kh/internal/config"
	"kh/internal/provider"
	"kh/internal/tools"
)

func TestModelOutputBudgetLeavesArchiveAndExactReadsIntact(t *testing.T) {
	long := "BEGIN:" + strings.Repeat("🧪", 2200) + ":END"
	failure := "full diagnostic: " + long
	fixture := func(name, text string, exact bool, err error) tools.Tool {
		return tools.Tool{Name: name, PreserveOutput: exact, Run: func(context.Context, json.RawMessage) (string, error) {
			return text, err
		}}
	}
	registry, err := tools.NewRegistry([]tools.Tool{
		fixture("wide", long, false, nil), fixture("short", "exact\nline\n", false, nil),
		fixture("reference", long, true, nil), fixture("failure", "", false, errors.New(failure)),
		tools.Bash(config.Defaults, nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	invoke := func(id, name, args string) provider.Call {
		return provider.Call{ID: id, Name: tools.InvokeToolName, Input: json.RawMessage(`{"name":"` + name + `","arguments":` + args + `}`)}
	}
	calls := []provider.Call{invoke("a", "wide", `{}`), invoke("b", "short", `{}`), invoke("c", "wide", `{}`),
		invoke("d", "reference", `{}`), invoke("e", "failure", `{}`), invoke("f", "bash", `{"command":"printf '%09000d' 0; exit 3"}`),
		invoke("g", "bash", `{"command":"printf '%09000d' 0","exact_output":true}`)}
	var archived []provider.Result
	f := &fake{step: func(_ context.Context, n int, got []provider.Result) ([]provider.Call, error) {
		if n == 1 {
			return calls, nil
		}
		if len(got) != len(calls) {
			t.Fatalf("model received %d/%d results", len(got), len(calls))
		}
		for i, r := range got {
			if r.ID != calls[i].ID {
				t.Errorf("result %d moved: %s", i, r.ID)
			}
		}
		for _, i := range []int{0, 2} {
			s := got[i].Output
			if !utf8.ValidString(s) || !strings.HasPrefix(s, "BEGIN:") || !strings.HasSuffix(s, ":END") || !strings.Contains(s, "output clipped") {
				t.Errorf("missing exact excerpts or marker: %q", s)
			}
		}
		if len(got[0].Output)+len(got[1].Output)+len(got[2].Output) > 8192 || got[1].Output != "exact\nline\n" {
			t.Fatal("budget exceeded or a short exact read changed")
		}
		if got[3].Output != long || !got[4].IsError || got[4].Output != failure || got[5].Output != archived[5].Output || !strings.HasSuffix(got[5].Output, "exit status 3") || len(got[5].Output) < 9000 {
			t.Fatal("reference or failure diagnostic clipped")
		}
		if len(got[6].Output) != 9000 || got[6].Output != archived[6].Output {
			t.Fatal("explicit exact shell capture was clipped")
		}
		return nil, nil
	}}
	r := agent.Runner{Model: f, Tools: registry.Tools(), AfterTools: func(_ []provider.Call, results []provider.Result) error {
		archived = results
		return nil
	}}
	if err := r.Run(context.Background(), "test"); err != nil {
		t.Fatal(err)
	}
	if archived[0].Output != long || archived[2].Output != long {
		t.Fatal("archived result was clipped")
	}
}
