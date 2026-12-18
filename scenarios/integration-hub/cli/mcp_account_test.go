package main

import (
	"github.com/vrooli/cli-core/mcpcatalog"
	"io"
	"strings"
	"testing"
)

func TestReviewedLogin(t *testing.T) {
	const endpoint = "https://www.firecrawl.dev/api/oauth/authorize"
	const params = "?state=s&code_challenge=c"
	if !reviewedAuthorization(endpoint+params, endpoint) {
		t.Fatal("missing handoff")
	}
	for _, raw := range []string{endpoint, endpoint + "/wrong" + params, "https://evil.invalid/" + params, endpoint + params + "#secret"} {
		if reviewedAuthorization(raw, endpoint) {
			t.Fatal("unreviewed handoff")
		}
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	c, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"codex", "claude"} {
		sel, err := c.ResolveSelection(agent, []string{"firecrawl-oauth"})
		if err != nil || !strings.Contains(string(sel.Config), "integration-hub") {
			t.Fatal(agent, err)
		}
	}
	s, _ := c.Lookup("firecrawl-oauth")
	s.Args[2] = "modified"
	if _, err := mcpcatalog.RenderCodexConfig([]mcpcatalog.Server{s}); err == nil {
		t.Fatal("accepted modified bridge")
	}
	if _, ok := c.PublicToolServer("firecrawl-oauth"); ok {
		t.Fatal("account exposed as public")
	}
	for _, args := range [][]string{{"login", "firecrawl"}, {"bridge", "firecrawl-oauth", "https://evil.invalid"}} {
		if accountMCP(t.Context(), args, strings.NewReader(""), io.Discard) == nil {
			t.Fatal("unreviewed server")
		}
	}
}
