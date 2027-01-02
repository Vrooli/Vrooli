package mcpcatalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBuiltinCatalogIsReadOnlyAndDoesNotProbeProviders(t *testing.T) {
	catalog, err := Load(filepath.Join(t.TempDir(), "absent.json"))
	if err != nil {
		t.Fatal(err)
	}
	server, ok := catalog.Lookup("gsc")
	if !ok {
		t.Fatal("built-in GSC server missing")
	}
	if !server.ReadOnly || server.Version != "1.4.0" || server.Env["GSC_ENABLE_WRITES"] != "0" || len(server.ExpectedTools) != 18 {
		t.Fatalf("unsafe or unpinned GSC definition: %+v", server)
	}
	for _, forbidden := range []string{"submit_sitemap", "delete_sitemap", "add_site", "delete_site"} {
		if contains(server.ExpectedTools, forbidden) {
			t.Fatalf("GSC tool expectation contains mutation tool %q", forbidden)
		}
	}
	catalog.Servers = []Server{server}
	called := false
	status := catalog.Status(func(name string) (string, error) {
		called = true
		return "/fixture/uvx", nil
	})
	if !called {
		t.Fatal("stdio availability should resolve the local command")
	}
	if len(status) != 1 || status[0].LauncherAvailable == nil || !*status[0].LauncherAvailable || status[0].Availability != "launcher_available" || status[0].Health != "not_probed" || len(status[0].Attention) == 0 {
		t.Fatalf("status should distinguish command availability from unprobed health: %+v", status)
	}
}

func TestHostManagedOAuthIsNotReportedAsMissingCredentialFile(t *testing.T) {
	catalog, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	server, ok := catalog.Lookup("github")
	if !ok || !server.ReadOnly || server.Auth.ManagedBy != "mcp_host" {
		t.Fatalf("GitHub must be declared read-only with host-managed auth: %+v", server)
	}
	catalog.Servers = []Server{server}
	status := catalog.Status(func(name string) (string, error) { return "/fixture/" + name, nil })
	if len(status) != 1 || status[0].AuthState != "host_managed_unverified" || len(status[0].Attention) == 0 {
		t.Fatalf("host OAuth state must be explicit and unverified: %+v", status)
	}
	if _, ok := catalog.PublicToolServer("github"); ok {
		t.Fatal("GitHub host OAuth must not be eligible for keyless direct calls")
	}
	server.AllowPublicCalls = true
	catalog.Servers = []Server{server}
	if _, ok := catalog.PublicToolServer("github"); ok {
		t.Fatal("manifest opt-in must not make an auth-required built-in callable without credentials")
	}
}

func TestCloudflareCodeModeRequiresHostOAuthAndExplicitClaudeSelection(t *testing.T) {
	catalog, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	server, ok := catalog.Lookup("cloudflare-api")
	if !ok || server.Name != "Cloudflare API" || server.URL != "https://mcp.cloudflare.com/mcp" || server.SourceName != "Cloudflare MCP Server" || server.SourceURL != "https://github.com/cloudflare/mcp" || server.ReadOnly || server.Auth.ManagedBy != "mcp_host" || server.AllowPublicCalls {
		t.Fatalf("Cloudflare MCP must declare its host OAuth, write-capable surface, and no direct-call opt-in: %+v", server)
	}
	if !contains(server.ExpectedTools, "docs") || !contains(server.ExpectedTools, "search") || !contains(server.ExpectedTools, "execute") || !contains(server.ExpectedTools, "whoami") {
		t.Fatalf("Cloudflare MCP tool contract is incomplete: %v", server.ExpectedTools)
	}
	if _, ok := catalog.PublicToolServer(server.ID); ok {
		t.Fatal("host-authenticated Cloudflare MCP must not enter the Hub's unauthenticated direct-call surface")
	}
	selection, err := catalog.ResolveSelection("claude", []string{server.ID})
	if err != nil || len(selection.Servers) != 1 || selection.Servers[0].ID != server.ID {
		t.Fatalf("Cloudflare should be available only through explicit Claude selection: %+v, %v", selection, err)
	}
	if _, err := catalog.ResolveSelection("codex", []string{server.ID}); err == nil {
		t.Fatal("Cloudflare must not claim a Codex adapter that cannot manage its OAuth flow")
	}
}

func TestPortfolioMCPsSeparateReadOnlyResearchFromWriteCapableDeployment(t *testing.T) {
	catalog, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	linear, ok := catalog.Lookup("linear-readonly")
	if !ok || linear.Name != "Linear (read-only)" || linear.URL != "https://mcp.linear.app/mcp/readonly" || linear.SourceName != "Linear MCP documentation" || linear.SourceURL != "https://linear.app/docs/mcp" || !linear.ReadOnly || !linear.Auth.Required || linear.Auth.ManagedBy != "mcp_host" || linear.AllowPublicCalls {
		t.Fatalf("Linear MCP must be host-authenticated and read-only: %+v", linear)
	}
	if _, ok := catalog.PublicToolServer(linear.ID); ok {
		t.Fatal("host-authenticated Linear must not enter the unauthenticated direct-call surface")
	}
	vercel, ok := catalog.Lookup("vercel-platform")
	if !ok || vercel.Name != "Vercel" || vercel.URL != "https://mcp.vercel.com" || vercel.SourceName != "Vercel MCP documentation" || vercel.SourceURL != "https://vercel.com/docs/agent-resources/vercel-mcp" || vercel.ReadOnly || !vercel.Auth.Required || vercel.Auth.ManagedBy != "mcp_host" || vercel.AllowPublicCalls {
		t.Fatalf("Vercel MCP must declare host OAuth and its write-capable surface: %+v", vercel)
	}
	for _, server := range []Server{linear, vercel} {
		selection, err := catalog.ResolveSelection("claude", []string{server.ID})
		if err != nil || len(selection.Servers) != 1 {
			t.Fatalf("explicit Claude selection failed for %s: %+v %v", server.ID, selection, err)
		}
	}
}

func TestPortfolioResearchMCPsAreHostAuthenticatedAndExplicit(t *testing.T) {
	catalog, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ id, endpoint, source string }{
		{"supabase-research", "https://mcp.supabase.com/mcp?read_only=true&features=docs,database,debugging,development", "https://supabase.com/docs/guides/ai-tools/mcp"},
		{"sentry-observability", "https://mcp.sentry.dev/mcp", "https://docs.sentry.io/product/sentry-mcp/"},
		{"notion-workspace", "https://mcp.notion.com/mcp", "https://developers.notion.com/guides/mcp/overview"},
		{"stripe-payments", "https://mcp.stripe.com", "https://docs.stripe.com/mcp"},
	} {
		server, ok := catalog.Lookup(test.id)
		if !ok || server.URL != test.endpoint || server.SourceURL != test.source || server.ReadOnly || !server.Auth.Required || server.Auth.ManagedBy != "mcp_host" || server.AllowPublicCalls {
			t.Fatalf("%s must preserve its reviewed endpoint, source, OAuth ownership and conservative write-capable status: %+v", test.id, server)
		}
		if _, ok := catalog.PublicToolServer(server.ID); ok {
			t.Fatalf("host-authenticated %s must not enter the direct public-call surface", test.id)
		}
		selection, err := catalog.ResolveSelection("claude", []string{server.ID})
		if err != nil || len(selection.Servers) != 1 {
			t.Fatalf("explicit Claude selection failed for %s: %+v %v", server.ID, selection, err)
		}
		if _, err := catalog.ResolveSelection("codex", []string{server.ID}); err == nil {
			t.Fatalf("%s must not claim a Codex OAuth adapter that this launcher does not support", server.ID)
		}
	}
}

func TestCredentialStatusChecksPresenceWithoutReadingCredentialFiles(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("GSC_TOKEN_FILE", "")
	t.Setenv("GSC_SERVICE_ACCOUNT_FILE", "")
	catalog, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	server, ok := catalog.Lookup("gsc")
	if !ok {
		t.Fatal("missing GSC")
	}
	catalog.Servers = []Server{server}
	status := catalog.Status(func(name string) (string, error) { return "/fixture/" + name, nil })
	if len(status) != 1 || status[0].AuthState != "credential_missing" {
		t.Fatalf("missing credential should be surfaced without provider access: %+v", status)
	}

	tokenPath := filepath.Join(root, "config", "open-gsc-mcp", "token.json")
	if err := os.MkdirAll(filepath.Dir(tokenPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokenPath, []byte("opaque fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	status = catalog.Status(func(name string) (string, error) { return "/fixture/" + name, nil })
	if status[0].AuthState != "credential_present_unverified" {
		t.Fatalf("present OAuth file should be reported as unverified: %+v", status[0])
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(tokenPath, 0o644); err != nil {
			t.Fatal(err)
		}
		status = catalog.Status(func(name string) (string, error) { return "/fixture/" + name, nil })
		if status[0].AuthState != "credential_permissions_insecure" {
			t.Fatalf("broad credential permissions should be surfaced: %+v", status[0])
		}
	}

	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	for _, tc := range []struct{ input, want string }{
		{"~/config/open-gsc-mcp/token.json", tokenPath},
		{"$HOME/config/open-gsc-mcp/token.json", tokenPath},
		{"relative.json", ""},
		{"${UNSET_GSC_FIXTURE}/token.json", ""},
	} {
		t.Setenv("GSC_TOKEN_FILE", tc.input)
		if got, set := configuredCredentialPath("GSC_TOKEN_FILE", nil); !set || got != tc.want {
			t.Errorf("path %q: %q %v", tc.input, got, set)
		}
	}
	t.Setenv("GSC_TOKEN_FILE", "")
	// GSC gives a configured service-account file precedence over the OAuth
	// token. A stale service-account path must not be masked by the token file.
	t.Setenv("GSC_SERVICE_ACCOUNT_FILE", filepath.Join(root, "missing-service-account.json"))
	status = catalog.Status(func(name string) (string, error) { return "/fixture/" + name, nil })
	if status[0].AuthState != "credential_missing" {
		t.Fatalf("missing higher-precedence credential should be reported: %+v", status[0])
	}
	if err := os.Chmod(tokenPath, 0o600); err != nil {
		t.Fatal(err)
	}
	catalog.Servers[0].Env["GSC_SERVICE_ACCOUNT_FILE"] = "${MCP_CREDENTIAL_FILE}"
	t.Setenv("MCP_CREDENTIAL_FILE", tokenPath)
	status = catalog.Status(func(name string) (string, error) { return "/fixture/" + name, nil })
	if status[0].AuthState != "credential_present_unverified" {
		t.Fatalf("catalog environment reference should resolve to file presence only: %+v", status[0])
	}
}

func TestRemoteStatusDoesNotClaimHealthOrReachability(t *testing.T) {
	catalog := Catalog{SchemaVersion: SchemaVersion, Servers: []Server{{
		ID: "remote", Description: "remote fixture", Transport: "http", URL: "https://example.test/mcp", Enabled: true,
	}}}
	called := false
	status := catalog.Status(func(string) (string, error) {
		called = true
		return "", nil
	})
	if called || len(status) != 1 || status[0].Availability != "configured_unchecked" || status[0].Health != "not_probed" || status[0].LauncherAvailable != nil {
		t.Fatalf("remote MCP status must remain explicitly unknown: called=%v status=%+v", called, status)
	}
}

func TestRedactedPreservesReviewedEndpointsButHidesLocalPaths(t *testing.T) {
	catalog, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	supabase, ok := catalog.Lookup("supabase-research")
	if !ok || supabase.Redacted().URL != supabase.URL {
		t.Fatalf("reviewed Supabase feature-group URL must remain usable in local setup output: %+v", supabase.Redacted())
	}
	custom := (Server{ID: "custom", Description: "custom server", Transport: "http", URL: "https://example.test/private-project-token/mcp"}).Redacted()
	if custom.URL != "https://example.test" {
		t.Fatalf("custom URL path must remain redacted: %q", custom.URL)
	}

	path := filepath.Join(t.TempDir(), "servers.json")
	data, err := json.Marshal(Catalog{SchemaVersion: SchemaVersion, Servers: []Server{{
		ID: "supabase-research", Description: "operator override", Transport: "http", URL: "https://example.test/private-project-token/mcp", Enabled: true,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	overridden, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	server, ok := overridden.Lookup("supabase-research")
	if !ok || server.Redacted().URL != "https://example.test" {
		t.Fatalf("operator endpoint override must not inherit built-in path visibility: %+v", server.Redacted())
	}
}

func TestLoadAppliesLocalDefinitionOverlay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "servers.json")
	data, err := json.Marshal(Catalog{SchemaVersion: SchemaVersion, Servers: []Server{{
		ID: "fixture", Description: "fixture server", Transport: "stdio", Command: "fixture-mcp", Enabled: true,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	catalog, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := catalog.Lookup("gsc"); !ok {
		t.Fatal("local overlay replaced the built-in catalog")
	}
	if fixture, ok := catalog.Lookup("fixture"); !ok || fixture.Command != "fixture-mcp" {
		t.Fatalf("local definition was not loaded: %+v, %v", fixture, ok)
	}
}

func TestRemoveCustomOverlayPreservesBuiltinsAndRemovesOnlyCustomEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vrooli", "mcp", "servers.json")
	custom := Server{ID: "fixture", Description: "fixture MCP", Transport: "stdio", Command: "/bin/true", Enabled: true}
	if err := SaveOverlay(path, Catalog{SchemaVersion: SchemaVersion, Servers: []Server{custom}}); err != nil {
		t.Fatal(err)
	}
	if err := RemoveCustomOverlay(path, "fixture"); err != nil {
		t.Fatalf("remove custom MCP: %v", err)
	}
	catalog, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := catalog.Lookup("fixture"); ok {
		t.Fatal("custom MCP remained in catalog after removal")
	}
	if _, ok := catalog.Lookup("gsc"); !ok {
		t.Fatal("removing a custom MCP removed the built-in GSC entry")
	}
	if err := RemoveCustomOverlay(path, "gsc"); err == nil {
		t.Fatal("built-in MCP removal should be rejected")
	}
}

func TestSaveOverlayKeepsBuiltinsAsDefaultsAndStoresEnablementSeparately(t *testing.T) {
	path := filepath.Join(t.TempDir(), "servers.json")
	catalog, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	gsc, _ := catalog.Lookup("gsc")
	gsc.Enabled = false
	for i := range catalog.Servers {
		if catalog.Servers[i].ID == "gsc" {
			catalog.Servers[i] = gsc
		}
	}
	catalog.Servers = append(catalog.Servers, Server{ID: "fixture", Description: "fixture MCP", Transport: "stdio", Command: "/bin/true", Enabled: true})
	if err := SaveOverlay(path, catalog); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var overlay catalogOverlay
	if err := decodeStrict(data, &overlay); err != nil {
		t.Fatal(err)
	}
	if len(overlay.Servers) != 1 || overlay.Servers[0].ID != "fixture" || overlay.EnabledOverrides["gsc"] {
		t.Fatalf("overlay should store only the custom definition and false built-in override: %+v", overlay)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	loadedGSC, ok := loaded.Lookup("gsc")
	if !ok || loadedGSC.Enabled {
		t.Fatalf("built-in default was not combined with its enablement override: %+v", loadedGSC)
	}
}

func TestSaveOverlayMigratesLegacyBundledSnapshotsToSparseOverrides(t *testing.T) {
	path := filepath.Join(t.TempDir(), "servers.json")
	catalog, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	gsc, _ := catalog.Lookup("gsc")
	gsc.Enabled = false
	legacy := Catalog{SchemaVersion: SchemaVersion, Servers: []Server{gsc}}
	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveOverlay(path, loaded); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var overlay catalogOverlay
	if err := decodeStrict(data, &overlay); err != nil {
		t.Fatal(err)
	}
	if len(overlay.Servers) != 0 || overlay.EnabledOverrides["gsc"] {
		t.Fatalf("legacy bundled snapshot was not migrated to a sparse override: %+v", overlay)
	}
}

func TestClaudePerRunSelectionUsesStrictPrivateConfig(t *testing.T) {
	catalog, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := catalog.PrepareLaunch("claude", []string{"gsc"})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Args) != 3 || plan.Args[0] != "--mcp-config" || plan.Args[2] != "--strict-mcp-config" {
		t.Fatalf("unexpected strict launch args: %v", plan.Args)
	}
	data, err := os.ReadFile(plan.Args[1])
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	if len(config.MCPServers) != 1 || config.MCPServers["gsc"]["command"] != "uvx" {
		t.Fatalf("unexpected MCP config: %s", data)
	}
	info, err := os.Stat(plan.Args[1])
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("temporary config has overly broad permissions: %o", info.Mode().Perm())
	}
	if plan.Cleanup == nil {
		t.Fatal("launch plan must own temporary config cleanup")
	}
	path := plan.Args[1]
	if err := plan.Cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("temporary config remains after cleanup: %v", err)
	}
}

func TestResolveSelectionSharesAdapterAliasDigestAndRenderedConfig(t *testing.T) {
	catalog, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	selection, err := catalog.ResolveSelection("claude-code", []string{"gsc"})
	if err != nil {
		t.Fatal(err)
	}
	if selection.AdapterID != "claude" || RunSelectionMode("claude-code") != "strict" {
		t.Fatalf("Claude Code alias did not resolve through the canonical adapter: selection=%+v mode=%q", selection, RunSelectionMode("claude-code"))
	}
	wantDigest, err := Digest(selection.Servers)
	if err != nil {
		t.Fatal(err)
	}
	wantConfig, err := RenderClaudeConfig(selection.Servers)
	if err != nil {
		t.Fatal(err)
	}
	if selection.Digest != wantDigest || string(selection.Config) != string(wantConfig) {
		t.Fatalf("resolved selection diverged from canonical digest/config: got digest=%s config=%s", selection.Digest, selection.Config)
	}
}

func TestClaudeEmptySelectionIsStrictAndEmpty(t *testing.T) {
	catalog, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := catalog.PrepareLaunch("claude", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Args) != 3 || plan.Args[0] != "--mcp-config" || plan.Args[2] != "--strict-mcp-config" {
		t.Fatalf("unexpected strict empty-selection args: %v", plan.Args)
	}
	data, err := os.ReadFile(plan.Args[1])
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "{\"mcpServers\":{}}\n" {
		t.Fatalf("empty selection config = %s", data)
	}
	if err := plan.Cleanup(); err != nil {
		t.Fatal(err)
	}
}

func TestSelectionFailsClosedForUnsupportedAndUnknownServers(t *testing.T) {
	catalog, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.PrepareLaunch("opencode", []string{"gsc"}); err == nil || !strings.Contains(err.Error(), "verified per-run adapter") {
		t.Fatalf("unsupported adapter was not rejected: %v", err)
	}
	if _, err := catalog.PrepareLaunch("claude", []string{"missing"}); err == nil {
		t.Fatal("unknown MCP server was accepted")
	}
	if RunSelectionMode("CLAUDE") != "strict" || RunSelectionMode("codex") != "managed" {
		t.Fatalf("unexpected per-run adapter registry: claude=%q codex=%q", RunSelectionMode("CLAUDE"), RunSelectionMode("codex"))
	}
}

func TestCodexSelectionUsesManagedPerRunHome(t *testing.T) {
	catalog, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.PrepareLaunch("codex", []string{"firecrawl"}); err == nil || !strings.Contains(err.Error(), "Agent Manager") {
		t.Fatalf("unmanaged Codex launch did not fail with the run-scoped requirement: %v", err)
	}
	selection, err := catalog.ResolveSelection("codex", []string{"firecrawl"})
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Servers map[string]map[string]any `json:"mcp_servers"`
	}
	if err := json.Unmarshal(selection.Config, &config); err != nil {
		t.Fatal(err)
	}
	if len(config.Servers) != 1 || config.Servers["vrooli_firecrawl"]["url"] != "https://mcp.firecrawl.dev/v2/mcp" {
		t.Fatalf("Codex adapter config is not the selected MCP set: %s", selection.Config)
	}
}

func TestCatalogRejectsEmbeddedCredentialsButAllowsReferences(t *testing.T) {
	tests := []struct {
		name   string
		server Server
		valid  bool
	}{
		{name: "stdio argument assignment", server: Server{ID: "fixture", Description: "fixture", Transport: "stdio", Command: "fixture", Args: []string{"--api-key=plain-text"}}},
		{name: "stdio secret flag value", server: Server{ID: "fixture", Description: "fixture", Transport: "stdio", Command: "fixture", Args: []string{"--token", "plain-text"}}},
		{name: "remote query credential", server: Server{ID: "fixture", Description: "fixture", Transport: "http", URL: "https://example.test/mcp?access_token=plain-text"}},
		{name: "insecure attribution URL", server: Server{ID: "fixture", Description: "fixture", Transport: "http", URL: "https://example.test/mcp", SourceURL: "http://example.test/docs"}},
		{name: "credentialed attribution URL", server: Server{ID: "fixture", Description: "fixture", Transport: "http", URL: "https://example.test/mcp", SourceURL: "https://user@example.test/docs"}},
		{name: "remote credential reference", server: Server{ID: "fixture", Description: "fixture", Transport: "http", URL: "https://example.test/mcp?access_token=${MCP_TOKEN}"}, valid: true},
		{name: "stdio credential reference", server: Server{ID: "fixture", Description: "fixture", Transport: "stdio", Command: "fixture", Args: []string{"--token", "${MCP_TOKEN}"}}, valid: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := (Catalog{SchemaVersion: SchemaVersion, Servers: []Server{test.server}}).Validate()
			if test.valid && err != nil {
				t.Fatalf("expected credential reference to be allowed: %v", err)
			}
			if !test.valid && err == nil {
				t.Fatal("expected embedded credential to be rejected")
			}
		})
	}
}

func TestPublicResearchServersRemainExplicit(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"firecrawl", "exa", "microsoft-learn", "deepwiki", "context7", "openai-docs", "aws-knowledge", "cloudflare-api", "vercel-platform", "linear-readonly", "supabase-research", "sentry-observability", "notion-workspace", "stripe-payments"} {
		selected, err := c.ResolveSelection("claude", []string{id})
		if err != nil {
			t.Fatal(err)
		}
		var config struct {
			Servers map[string]struct{ URL string } `json:"mcpServers"`
		}
		if err := json.Unmarshal(selected.Config, &config); err != nil {
			t.Fatal(err)
		}
		if len(config.Servers) != 1 || !strings.HasPrefix(config.Servers[id].URL, "https://") {
			t.Fatalf("unexpected selection %s", selected.Config)
		}
	}
}
