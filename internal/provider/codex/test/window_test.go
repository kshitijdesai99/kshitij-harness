package test

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"kh/internal/provider"
)

func TestCodexStatsDoesNotWaitForWindowCatalog(t *testing.T) {
	p := mockCodex(t, "")
	p.Use("first-model", "")
	fresh := accessToken(time.Now().Add(time.Hour))
	path := tokenFile(t, fresh)
	request := make(chan *http.Request, 1)
	release := make(chan struct{})
	var catalogCalls atomic.Int32
	http.DefaultClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/backend-api/codex/responses":
			return retryResponse(http.StatusOK, completeEvent), nil
		case "/backend-api/codex/models":
			if catalogCalls.Add(1) == 1 {
				request <- r
			}
			select {
			case <-release:
				return retryResponse(http.StatusOK, `{"models":[{"slug":"first-model","context_window":100},{"slug":"second-model","context_window":200}]}`), nil
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		default:
			return nil, fmt.Errorf("unexpected transport request")
		}
	})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()

	if got := p.Stats(); got != (provider.Stats{}) {
		t.Fatalf("usage before the first response: %+v", got)
	}
	turn, cancel := context.WithCancel(retryContext(t))
	if _, err := p.Step(turn, "first question", nil); err != nil {
		cancel()
		t.Fatal(err)
	}
	cancel() // this finished turn's cancellation must not cancel the catalog

	// The optional lookup must not run OAuth refresh, even when Token would.
	nearExpiry := accessToken(time.Now().Add(time.Minute))
	writeTokens(t, path, nearExpiry, "single-use")
	first := make(chan provider.Stats, 1)
	go func() { first <- p.Stats() }()
	var pending *http.Request
	select {
	case pending = <-request:
	case <-time.After(5 * time.Second):
		t.Fatal("no background catalog request")
	}
	if _, bounded := pending.Context().Deadline(); !bounded {
		t.Fatal("catalog request has no deadline")
	}
	if pending.Header.Get("Authorization") != "Bearer "+nearExpiry {
		t.Fatal("catalog lookup did not use the existing access token")
	}
	select {
	case got := <-first:
		if pending.Context().Err() != nil {
			t.Fatal("Stats did not return while catalog was pending")
		}
		assertWindowUsage(t, got, 0)
	case <-pending.Context().Done():
		t.Fatal("Stats waited for the blocked catalog request")
	}
	if got := p.Stats(); got != (provider.Stats{}) {
		t.Fatalf("metrics not consumed while catalog was pending: %+v", got)
	}

	writeTokens(t, path, fresh, "single-use")
	p.Use("second-model", "")
	ctx := retryContext(t)
	step := func() provider.Stats {
		t.Helper()
		if _, err := p.Step(ctx, "another question", nil); err != nil {
			t.Fatal(err)
		}
		return p.Stats()
	}
	assertWindowUsage(t, step(), 0) // another turn and model switch while the request is blocked
	close(release)

	wait := time.After(5 * time.Second)
	for got := step(); got.Window == 0; got = step() {
		select {
		case <-wait:
			t.Fatal("catalog result never became available")
		case <-time.After(time.Millisecond):
		}
	}
	assertWindowUsage(t, step(), 200)
	p.Use("first-model", "")
	assertWindowUsage(t, step(), 100)
	p.Use("absent-model", "")
	assertWindowUsage(t, step(), 0)
	if got := catalogCalls.Load(); got != 1 {
		t.Fatalf("catalog fetches = %d, want one", got)
	}
}

func assertWindowUsage(t *testing.T, got provider.Stats, window int) {
	t.Helper()
	if want := (provider.Stats{Attempts: 1, Completed: 1, UsageReports: 1, In: 10, Out: 5, Context: 15, Window: window}); got != want {
		t.Fatalf("Stats() = %+v, want %+v", got, want)
	}
}
