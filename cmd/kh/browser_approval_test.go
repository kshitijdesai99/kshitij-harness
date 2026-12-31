package main

import (
	"context"
	"strings"
	"testing"

	"kh/internal/delegation"
	"kh/internal/tools"
)

type stubApprover struct {
	allow   bool
	err     error
	calls   int
	lastCmd string
}

func (s *stubApprover) Approve(_ context.Context, command string, _ bool) (bool, error) {
	s.calls++
	s.lastCmd = command
	return s.allow, s.err
}

func TestApproveBrowserOrigins(t *testing.T) {
	t.Run("loopback auto-allowed without prompt", func(t *testing.T) {
		approver := &stubApprover{allow: false}
		h := &delegation.Handoff{
			Workflow:       delegation.WorkflowBrowser,
			AllowedOrigins: []string{"http://127.0.0.1:8080", "http://localhost:3000"},
		}
		if err := approveBrowserOrigins(withBrowserApprover(context.Background(), approver, nil), h); err != nil {
			t.Fatalf("expected loopback origins to be auto-allowed, got %v", err)
		}
		if approver.calls != 0 {
			t.Fatalf("expected 0 approval prompts for loopback, got %d", approver.calls)
		}
	})

	t.Run("external origin auto-approved when policy auto is enabled", func(t *testing.T) {
		approver := &stubApprover{allow: false}
		policy := tools.NewApprovalPolicy(true)
		h := &delegation.Handoff{
			Workflow:       delegation.WorkflowBrowser,
			AllowedOrigins: []string{"https://example.com"},
		}
		if err := approveBrowserOrigins(withBrowserApprover(context.Background(), approver, policy), h); err != nil {
			t.Fatalf("expected auto policy to approve external origin, got %v", err)
		}
		if approver.calls != 0 {
			t.Fatalf("expected 0 approval prompts when auto is enabled, got %d", approver.calls)
		}
	})

	t.Run("external origin allowed when approver approves", func(t *testing.T) {
		approver := &stubApprover{allow: true}
		h := &delegation.Handoff{
			Workflow:       delegation.WorkflowBrowser,
			AllowedOrigins: []string{"https://example.com"},
		}
		if err := approveBrowserOrigins(withBrowserApprover(context.Background(), approver, nil), h); err != nil {
			t.Fatalf("expected approved external origin to succeed, got %v", err)
		}
		if approver.calls != 1 || !strings.Contains(approver.lastCmd, "https://example.com") {
			t.Fatalf("unexpected approver calls=%d lastCmd=%q", approver.calls, approver.lastCmd)
		}
	})

	t.Run("external origin blocked when approver declines", func(t *testing.T) {
		approver := &stubApprover{allow: false}
		h := &delegation.Handoff{
			Workflow:       delegation.WorkflowBrowser,
			AllowedOrigins: []string{"https://example.com"},
		}
		err := approveBrowserOrigins(withBrowserApprover(context.Background(), approver, nil), h)
		if err == nil || !strings.Contains(err.Error(), "declined") {
			t.Fatalf("expected declined error, got %v", err)
		}
		if approver.calls != 1 {
			t.Fatalf("expected 1 prompt, got %d", approver.calls)
		}
	})

	t.Run("external origin fails closed when approver is nil", func(t *testing.T) {
		h := &delegation.Handoff{
			Workflow:       delegation.WorkflowBrowser,
			AllowedOrigins: []string{"https://example.com"},
		}
		err := approveBrowserOrigins(context.Background(), h)
		if err == nil || !strings.Contains(err.Error(), "approval") {
			t.Fatalf("expected approval-required error when approver is nil, got %v", err)
		}
	})
}
