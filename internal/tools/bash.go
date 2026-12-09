package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"kh/internal/config"
	"kh/internal/provider"
)

// Approver owns command display, prompting, and steering during approval.
type Approver interface {
	Approve(context.Context, string, bool) (bool, error)
}

// Bash runs one command per call.
func Bash(c config.Config, approval Approver) Tool {
	return BashWithPolicy(c, approval, nil)
}

// BashWithPolicy reads the shared command approval setting for each request.
// A nil policy uses the configuration's initial Auto setting.
func BashWithPolicy(c config.Config, approval Approver, policy *ApprovalPolicy) Tool {
	timeout := time.Duration(c.TimeoutSec) * time.Second
	t := Tool{
		Name:        "bash",
		Description: "Run any shell command on the user's machine, with network and filesystem access subject to OS permissions. Starts in the current dir. Commands require approval unless auto is enabled or the command is classified as safe. Batch related searches and narrow numbered ranges in one call. Set timeout_sec (up to 600) for long test suites or builds instead of background sleep polling. Output is capped; if clipped, reread a narrower range before editing.",
		Params: map[string]any{
			"command":      map[string]any{"type": "string"},
			"exact_output": map[string]any{"type": "boolean", "description": "preserve shell capture when exact text is needed; output_cap still applies. Prefer narrow reads."},
			"timeout_sec":  map[string]any{"type": "integer", "description": "optional per-command timeout in seconds (1-600); overrides default timeout_sec for long builds/tests."},
		},
		Required: []string{"command"},
		RunResult: func(ctx context.Context, input json.RawMessage) (provider.Result, error) {
			var in struct {
				Command     string
				ExactOutput bool `json:"exact_output"`
				TimeoutSec  int  `json:"timeout_sec"`
			}
			if json.Unmarshal(input, &in) != nil || strings.TrimSpace(in.Command) == "" {
				return provider.Result{}, fmt.Errorf("need a command")
			}
			if err := ctx.Err(); err != nil {
				return provider.Result{}, err
			}
			if c.TimeoutSec <= 0 || int64(c.TimeoutSec) > int64((1<<63-1)/time.Second) {
				return provider.Result{}, fmt.Errorf("timeout_sec must be positive and fit a time.Duration")
			}
			cmdTimeout := timeout
			if in.TimeoutSec > 0 {
				sec := min(in.TimeoutSec, 600)
				cmdTimeout = time.Duration(sec) * time.Second
			} else if in.TimeoutSec < 0 {
				return provider.Result{}, fmt.Errorf("timeout_sec must be positive")
			}
			if c.OutputCap <= 0 {
				return provider.Result{}, fmt.Errorf("output_cap must be positive")
			}
			auto := c.Auto
			if policy != nil {
				auto = policy.Auto()
			}
			allowed := auto || isSafe(in.Command, c.Safe)
			if approval != nil {
				var err error
				allowed, err = approval.Approve(ctx, in.Command, allowed)
				if ctx.Err() != nil {
					return provider.Result{}, ctx.Err()
				}
				if err != nil {
					return provider.Result{}, err
				}
			}
			if !allowed {
				return provider.Result{}, fmt.Errorf("user said no")
			}
			if err := ctx.Err(); err != nil {
				return provider.Result{}, err
			}
			// No profile/rc: starts without loading the user's shell setup.
			argv := []string{"/bin/bash", "--noprofile", "--norc", "-c", in.Command}
			result, err := run(ctx, argv, cmdTimeout, c.OutputCap)
			result.PreserveOutput = result.PreserveOutput || in.ExactOutput
			return result, err
		},
	}
	runResult := t.RunResult
	t.Run = func(ctx context.Context, input json.RawMessage) (string, error) {
		result, err := runResult(ctx, input)
		return result.Output, err
	}
	return t
}

func run(ctx context.Context, argv []string, timeout time.Duration, outputCap int) (provider.Result, error) {
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	if env, ok := ctx.Value(bashEnvironmentKey{}).(map[string]string); ok {
		cmd.Env = mergeBashEnvironment(env)
	}
	// Own process group, so a timeout kills everything the command started.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second // don't hang on pipes held by leftover children
	out := newOutput(outputCap)
	cmd.Stdout, cmd.Stderr = out, out
	err := cmd.Run()
	s := out.String()
	if err != nil {
		s += "\n" + err.Error()
	}
	if parent.Err() != nil {
		return provider.Result{Output: s, PreserveOutput: true}, parent.Err()
	}
	// Our timeout, not the user's Ctrl-C: tell the model so it retries smaller.
	if ctx.Err() == context.DeadlineExceeded {
		s += fmt.Sprintf("\n(kh: timed out after %v and was killed. Try a narrower command.)", timeout)
	}
	// Preserve diagnostics beyond the shell's explicitly marked capture cap.
	return provider.Result{Output: s, PreserveOutput: err != nil || ctx.Err() != nil}, nil
}
