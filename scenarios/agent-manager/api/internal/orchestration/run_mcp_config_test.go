package orchestration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent-manager/internal/domain"
	"agent-manager/internal/runstate"
	"github.com/google/uuid"
	"github.com/pelletier/go-toml/v2"
	"github.com/vrooli/cli-core/mcpcatalog"
)

func TestPrepareRunMCPConfigCreatesStrictPrivateClaudeSnapshot(t *testing.T) {
	configureMCPTestCatalog(t)
	catalog, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	servers, err := catalog.Select([]string{"gsc"})
	if err != nil {
		t.Fatal(err)
	}
	digest, err := mcpcatalog.Digest(servers)
	if err != nil {
		t.Fatal(err)
	}
	runID := uuid.New()
	root := t.TempDir()
	environment := map[string]string{}
	config := &domain.RunConfig{
		RunnerType: domain.RunnerTypeClaudeCode, NetworkAccess: domain.NetworkAccessFull,
		MCPServers: []string{"gsc"}, MCPCatalogDigest: digest,
	}
	if err := PrepareRunMCPConfig(root, runID, config, environment); err != nil {
		t.Fatal(err)
	}
	path := environment[claudeMCPConfigEnv]
	if path == "" {
		t.Fatal("Claude MCP config path was not added to the run environment")
	}
	runDir, err := runstate.RunDir(root, runID)
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(path) || filepath.Dir(path) != filepath.Join(runDir, RuntimeDirName, "mcp") {
		t.Fatalf("config path is outside the run runtime: %q", path)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o400 {
		t.Fatalf("runtime config permissions = %o, want 400", info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var configFile struct {
		Servers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &configFile); err != nil {
		t.Fatal(err)
	}
	if len(configFile.Servers) != 1 || configFile.Servers["gsc"]["command"] != "uvx" {
		t.Fatalf("run snapshot does not contain the exact selected MCP set: %s", data)
	}
}

func TestPrepareRunMCPConfigMakesEmptyClaudeSelectionStrict(t *testing.T) {
	root := t.TempDir()
	runID := uuid.New()
	environment := map[string]string{}
	config := &domain.RunConfig{RunnerType: domain.RunnerTypeClaudeCode, NetworkAccess: domain.NetworkAccessNone}
	if err := PrepareRunMCPConfig(root, runID, config, environment); err != nil {
		t.Fatal(err)
	}
	path := environment[claudeMCPConfigEnv]
	if path == "" {
		t.Fatal("empty selection did not install a strict Claude MCP config")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var configFile struct {
		Servers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &configFile); err != nil {
		t.Fatal(err)
	}
	if len(configFile.Servers) != 0 {
		t.Fatalf("empty selection inherited MCP entries: %s", data)
	}
}

func TestPrepareRunMCPConfigReplacesCodexMCPsInPrivateHome(t *testing.T) {
	configureMCPTestCatalog(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := t.TempDir()
	runID := uuid.New()
	env, err := PrepareCodecSessionHome(root, runID, domain.RunnerTypeCodex)
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(env["CODEX_HOME"], "config.toml")
	if err := os.WriteFile(configPath, []byte("model = 'gpt-test'\n\n[mcp_servers.personal]\nurl = 'https://example.test/mcp'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	servers, err := catalog.Select([]string{"firecrawl", "firecrawl-oauth", "vrooli-hub"})
	if err != nil {
		t.Fatal(err)
	}
	digest, err := mcpcatalog.Digest(servers)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &domain.RunConfig{RunnerType: domain.RunnerTypeCodex, NetworkAccess: domain.NetworkAccessFull, MCPServers: []string{"firecrawl", "firecrawl-oauth", "vrooli-hub"}, MCPCatalogDigest: digest}
	if err := PrepareRunMCPConfig(root, runID, cfg, env); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := toml.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	entries := got["mcp_servers"].(map[string]any)
	if len(entries) != 3 || entries["vrooli_vrooli-hub"].(map[string]any)["command"] != "integration-hub" || entries["vrooli_firecrawl-oauth"].(map[string]any)["command"] != "integration-hub" || entries["vrooli_firecrawl"] == nil || entries["personal"] != nil || got["model"] != "gpt-test" {
		t.Fatalf("run config did not preserve settings and replace MCP selection: %s", data)
	}
	if info, err := os.Stat(configPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("run Codex config mode = %v, err=%v; want 600", info, err)
	}
	empty := *cfg
	empty.MCPServers = nil
	empty.MCPCatalogDigest = ""
	if err := PrepareRunMCPConfig(root, runID, &empty, env); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	got = map[string]any{}
	if err := toml.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if len(got["mcp_servers"].(map[string]any)) != 0 {
		t.Fatalf("empty Codex selection inherited MCP entries: %s", data)
	}
}

func TestPrepareRunMCPConfigRejectsNetworkDeniedAndCatalogDrift(t *testing.T) {
	configureMCPTestCatalog(t)
	catalog, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	servers, err := catalog.Select([]string{"gsc"})
	if err != nil {
		t.Fatal(err)
	}
	digest, err := mcpcatalog.Digest(servers)
	if err != nil {
		t.Fatal(err)
	}
	base := &domain.RunConfig{RunnerType: domain.RunnerTypeClaudeCode, NetworkAccess: domain.NetworkAccessFull, MCPServers: []string{"gsc"}, MCPCatalogDigest: digest}
	denied := *base
	denied.NetworkAccess = domain.NetworkAccessNone
	if err := PrepareRunMCPConfig(t.TempDir(), uuid.New(), &denied, map[string]string{}); err == nil {
		t.Fatal("network-denied MCP run was allowed")
	}
	changed := catalog
	changed.Servers = append([]mcpcatalog.Server(nil), catalog.Servers...)
	for i := range changed.Servers {
		if changed.Servers[i].ID == "gsc" {
			changed.Servers[i].Version = "1.4.1"
		}
	}
	path, err := mcpcatalog.DefaultConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := mcpcatalog.SaveOverlay(path, changed); err != nil {
		t.Fatal(err)
	}
	if err := PrepareRunMCPConfig(t.TempDir(), uuid.New(), base, map[string]string{}); err == nil {
		t.Fatal("catalog drift was not rejected")
	}
}

func TestValidateMCPSelectionRecordsCatalogDigestAndRejectsUnsupportedRunner(t *testing.T) {
	configureMCPTestCatalog(t)
	config := &domain.RunConfig{RunnerType: domain.RunnerTypeClaudeCode, NetworkAccess: domain.NetworkAccessFull, MCPServers: []string{"gsc"}}
	if err := validateMCPSelection(config); err != nil {
		t.Fatal(err)
	}
	if config.MCPCatalogDigest == "" {
		t.Fatal("admitted MCP selection lacks a catalog digest")
	}
	unsupported := *config
	unsupported.RunnerType = domain.RunnerTypeCodex
	if err := validateMCPSelection(&unsupported); err == nil {
		t.Fatal("runner without a strict run-scoped adapter was accepted")
	} else if strings.Contains(err.Error(), "Codex runner") {
		t.Fatalf("unsupported-runner hint claims Codex MCP support: %v", err)
	}
}

func configureMCPTestCatalog(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	path, err := mcpcatalog.DefaultConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	if err := mcpcatalog.SaveOverlay(path, catalog); err != nil {
		t.Fatal(err)
	}
}
