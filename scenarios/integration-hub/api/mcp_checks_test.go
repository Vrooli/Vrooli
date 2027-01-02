package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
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
		r := httptest.NewRequest(method, "/api/v1/integrations/mcp-checks", strings.NewReader(input)).WithContext(ctx)
		r.Header.Set("Content-Type", "application/json")
		checks.ServeHTTP(w, r)
		if w.Code != code || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "private-") || strings.Contains(w.Body.String(), "gsc") {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		if code != 200 {
			return
		}
		var rows []mcpcatalog.PublicHealth
		if method == "GET" {
			var snapshot mcpcatalog.PublicHealthSnapshot
			if json.Unmarshal(w.Body.Bytes(), &snapshot) != nil || len(snapshot.Rows) != publicServerCount(t) || snapshot.Total != len(snapshot.Rows) || snapshot.SchemaVersion != 1 {
				t.Fatal("missing complete built-in snapshot")
			}
			rows = snapshot.Rows
		} else if json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != publicServerCount(t) {
			t.Fatal("missing built-in check results")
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

func TestDecodeMCPCheckRequestParsesJSONMediaType(t *testing.T) {
	for _, tc := range []struct {
		contentType string
		wantOK      bool
	}{
		{"application/json", true},
		{"application/json; charset=utf-8", true},
		{"APPLICATION/JSON; charset=UTF-8", true},
		{"application/jsonp", false},
		{"application/json; broken", false},
	} {
		t.Run(tc.contentType, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", strings.NewReader(`{"id":"firecrawl"}`))
			r.Header.Set("Content-Type", tc.contentType)
			id, ok := decodeMCPCheckRequest(httptest.NewRecorder(), r)
			if ok != tc.wantOK || (ok && id != "firecrawl") {
				t.Fatalf("decodeMCPCheckRequest() = %q, %t; want ok=%t", id, ok, tc.wantOK)
			}
		})
	}
}

func TestMCPReceiptsUsePinnedTestFileRoot(t *testing.T) {
	primaryDir, testDir := t.TempDir(), t.TempDir()
	roots := filerouting.New(storage.Paths{DataDir: primaryDir})
	if err := roots.InstallTestRoots(storage.Paths{DataDir: testDir}, "mcp-receipt-test", time.Minute); err != nil {
		t.Fatal(err)
	}
	ctx, err := roots.PinTestRoots(database.WithTestMode(humanContext("owner")), "mcp-receipt-test")
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(filepath.Join(primaryDir, "connections.json"), roots)
	if err != nil {
		t.Fatal(err)
	}
	checks := newMCPChecks(NewHub(store, &fakeCredentials{}))
	checks.probe = func(context.Context, mcpcatalog.Server) (mcpcatalog.ProbeResult, error) {
		return mcpcatalog.ProbeResult{ProtocolVersion: "2025-11-25", ToolCount: 3, ToolNames: []string{"crawl", "map", "scrape"}}, nil
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/v1/integrations/mcp-checks", strings.NewReader(`{"id":"firecrawl"}`)).WithContext(ctx)
	r.Header.Set("Content-Type", "application/json")
	checks.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("unexpected response %d: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(testDir, "mcp")); err != nil {
		t.Fatalf("test receipts were not written to leased root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(primaryDir, "mcp")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("primary receipts were touched during test mode: %v", err)
	}
	if stats := roots.LeaseStats(); stats.TestRootWrites != 1 || stats.PrimaryWritesDuringTestMode != 0 {
		t.Fatalf("unexpected file routing evidence: %+v", stats)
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
		r := httptest.NewRequest("POST", "/api/v1/integrations/mcp-checks", strings.NewReader(`{"id":"firecrawl"}`)).WithContext(humanContext(owner))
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

func TestCanceledMCPCheckPreservesPreviousReceipt(t *testing.T) {
	h, _ := testHub(t)
	checks := newMCPChecks(h)
	owner := "receipt-owner"
	server, ok := func() (mcpcatalog.Server, bool) {
		catalog, err := mcpcatalog.Load("")
		if err != nil {
			t.Fatal(err)
		}
		return catalog.PublicToolServer("firecrawl")
	}()
	if !ok {
		t.Fatal("Firecrawl is missing from the public MCP catalog")
	}
	checks.probe = func(context.Context, mcpcatalog.Server) (mcpcatalog.ProbeResult, error) {
		return mcpcatalog.ProbeResult{ProtocolVersion: "2025-11-25", ToolNames: server.ExpectedTools, ToolCount: len(server.ExpectedTools)}, nil
	}
	post := func(ctx context.Context) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/v1/integrations/mcp-checks", strings.NewReader(`{"id":"firecrawl"}`)).WithContext(ctx)
		r.Header.Set("Content-Type", "application/json")
		checks.ServeHTTP(w, r)
		return w
	}
	ownerCtx := humanContext(owner)
	if w := post(ownerCtx); w.Code != 200 {
		t.Fatalf("initial check failed: %d %s", w.Code, w.Body.String())
	}

	checks.probe = func(ctx context.Context, _ mcpcatalog.Server) (mcpcatalog.ProbeResult, error) {
		<-ctx.Done()
		return mcpcatalog.ProbeResult{}, ctx.Err()
	}
	canceled, cancel := context.WithCancel(ownerCtx)
	cancel()
	post(canceled)

	root := filepath.Dir(h.store.path)
	ownerHash := sha256.Sum256([]byte(owner))
	receiptPath := filepath.Join(root, "mcp", fmt.Sprintf("%x", ownerHash), "servers.json")
	catalog, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	rows := catalog.PublicHealthRows(receiptPath, h.now())
	for _, row := range rows {
		if row.ID == "firecrawl" {
			if row.State != "protocol_ok" {
				t.Fatalf("canceled check replaced the prior receipt: state=%q", row.State)
			}
			return
		}
	}
	t.Fatal("Firecrawl health row is missing")
}

func publicServerCount(t *testing.T) int {
	t.Helper()
	catalog, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, server := range catalog.Servers {
		if server.AllowPublicCalls {
			n++
		}
	}
	if n == 0 {
		t.Fatal("no public MCP servers")
	}
	return n
}
