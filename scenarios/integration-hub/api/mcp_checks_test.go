package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/cli-core/mcpcatalog"
)

func TestPublicMCPChecks(t *testing.T) {
	// [REQ:INTEGRATION-HUB-P0-004]
	h, _ := testHub(t)
	now := time.Now().UTC()
	h.now = func() time.Time { return now }
	checks := newMCPChecks(h)
	calls := 0
	checks.probe = func(ctx context.Context, s mcpcatalog.Server) (mcpcatalog.ProbeResult, error) {
		calls++
		if _, ok := ctx.Deadline(); !ok || s.ID != "firecrawl" || len(s.Headers) > 0 || s.Auth.Required {
			t.Fatal("unexpected target")
		}
		result := mcpcatalog.ProbeResult{ProtocolVersion: "2025-11-25", ToolNames: s.ExpectedTools, ToolCount: len(s.ExpectedTools)}
		if calls == 2 {
			result.ToolNames = []string{"private-remote-tool"}
			result.ToolCount = 1
		}
		if calls == 3 {
			return result, errors.New("private-error")
		}
		return result, nil
	}
	send := func(ctx context.Context, method, input string, code int, state string) {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/mcp-checks", strings.NewReader(input)).WithContext(ctx)
		r.Header.Set("Content-Type", "application/json")
		checks.ServeHTTP(w, r)
		if w.Code != code || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "private-") || strings.Contains(w.Body.String(), "gsc") {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		if code != 200 {
			return
		}
		var rows []mcpcatalog.PublicHealth
		if json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != 7 {
			t.Fatal("missing built-ins")
		}
		for _, row := range rows {
			if row.ID == "firecrawl" && row.State == state && len(row.Tools) == 3 {
				return
			}
		}
		t.Fatalf("missing %s", state)
	}
	owner := humanContext("private-owner")
	const payload = `{"id":"firecrawl"}`
	send(context.Background(), "GET", "", 401, "")
	send(context.Background(), "POST", payload, 401, "")
	send(owner, "POST", `{"id":"gsc"}`, 400, "")
	send(owner, "POST", `{"id":"firecrawl","url":"https://example.invalid"}`, 400, "")
	send(owner, "POST", payload+payload, 400, "")
	send(owner, "GET", "", 200, "not_probed")
	if calls != 0 {
		t.Fatal("unexpected probe")
	}
	send(owner, "POST", payload, 200, "protocol_ok")
	send(humanContext("other"), "GET", "", 200, "not_probed")
	send(owner, "GET", "", 200, "protocol_ok")
	now = now.Add(25 * time.Hour)
	send(owner, "GET", "", 200, "stale")
	send(owner, "POST", payload, 200, "changed")
	send(owner, "POST", payload, 200, "probe_failed")
	if calls != 3 {
		t.Fatal("unexpected probe count")
	}
}

func TestMCPCheckOverlapAndRecovery(t *testing.T) {
	h, _ := testHub(t)
	checks := newMCPChecks(h)
	entered := make(chan struct{})
	release := make(chan struct{}, 1)
	defer close(release)
	var calls atomic.Int32
	checks.probe = func(ctx context.Context, s mcpcatalog.Server) (mcpcatalog.ProbeResult, error) {
		if calls.Add(1) == 1 {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
			}
			return mcpcatalog.ProbeResult{}, errors.New("offline")
		}
		return mcpcatalog.ProbeResult{ProtocolVersion: "2025-11-25", ToolNames: s.ExpectedTools, ToolCount: len(s.ExpectedTools)}, nil
	}
	send := func(owner string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/mcp-checks", strings.NewReader(`{"id":"firecrawl"}`)).WithContext(humanContext(owner))
		r.Header.Set("Content-Type", "application/json")
		checks.ServeHTTP(w, r)
		return w
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- send("first") }()
	select {
	case <-entered:
	case <-done:
		t.Fatal("probe did not start")
	}
	if w := send("first"); w.Code != 429 || w.Header().Get("Retry-After") == "" || calls.Load() != 1 {
		t.Fatal("duplicate probe admitted")
	}
	if w := send("second"); w.Code != 200 || !strings.Contains(w.Body.String(), "protocol_ok") {
		t.Fatal("another owner was blocked")
	}
	release <- struct{}{}
	if w := <-done; w.Code != 200 || !strings.Contains(w.Body.String(), "probe_failed") {
		t.Fatal("failure was not recorded")
	}
	if w := send("first"); w.Code != 200 || !strings.Contains(w.Body.String(), "protocol_ok") || calls.Load() != 3 {
		t.Fatal("failed probe did not recover")
	}
}
