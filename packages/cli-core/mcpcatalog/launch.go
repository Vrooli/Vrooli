package mcpcatalog

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	harnesscatalog "github.com/vrooli/cli-core/agentcatalog/harness"
)

type launchAdapter struct {
	id      string
	mode    string
	render  func([]Server) ([]byte, error)
	prepare func([]byte) (LaunchPlan, error)
}

var launchAdapters = []launchAdapter{
	{id: "claude", mode: "strict", render: RenderClaudeConfig, prepare: prepareClaudeConfig},
	{id: "codex", mode: "managed", render: RenderCodexConfig},
}

// RunSelectionMode reports the verified selection contract for this harness:
// "strict" is directly materialized by PrepareLaunch; "managed" requires an
// owning run manager to materialize it inside its isolated session home.
func RunSelectionMode(harness string) string {
	_, adapter, ok := lookupLaunchAdapter(harness)
	if !ok {
		return "unsupported"
	}
	return adapter.mode
}

// ResolvedSelection is the catalog-validated adapter projection used by every
// Vrooli launch surface. Config is rendered from the exact selected definitions
// whose digest is recorded in the run.
type ResolvedSelection struct {
	AdapterID string
	Servers   []Server
	Digest    string
	Config    []byte
}

// ResolveSelection applies the shared enabled-ID and adapter rules and renders
// one exact selection. Harness names and MCP capability come from the active
// harness catalog; launch surfaces do not maintain their own runner mapping.
func (c Catalog) ResolveSelection(harness string, ids []string) (ResolvedSelection, error) {
	if err := c.Validate(); err != nil {
		return ResolvedSelection{}, fmt.Errorf("validate shared MCP catalog: %w", err)
	}
	canonical, adapter, ok := lookupLaunchAdapter(harness)
	if !ok {
		return ResolvedSelection{}, fmt.Errorf("per-run MCP selection is not implemented for %s (no verified per-run adapter)", strings.TrimSpace(harness))
	}
	servers, err := c.Select(ids)
	if err != nil {
		return ResolvedSelection{}, err
	}
	for _, server := range servers {
		if !contains(server.Adapters, canonical) {
			return ResolvedSelection{}, fmt.Errorf("MCP server %q does not have a verified per-run adapter for %s", server.ID, canonical)
		}
	}
	digest, err := Digest(servers)
	if err != nil {
		return ResolvedSelection{}, err
	}
	config, err := adapter.render(servers)
	if err != nil {
		return ResolvedSelection{}, err
	}
	return ResolvedSelection{AdapterID: canonical, Servers: servers, Digest: digest, Config: config}, nil
}

func lookupLaunchAdapter(harness string) (string, launchAdapter, bool) {
	descriptor, found := harnesscatalog.Active().Lookup(harness)
	if !found || !descriptor.Features.MCP {
		return "", launchAdapter{}, false
	}
	for _, adapter := range launchAdapters {
		if descriptor.ID == adapter.id {
			return adapter.id, adapter, true
		}
	}
	return "", launchAdapter{}, false
}

// LaunchPlan contains only harness-native argv/environment changes. The
// caller owns Cleanup and must call it after the child process exits.
type LaunchPlan struct {
	Args    []string
	Env     []string
	Cleanup func() error
}

// PrepareLaunch validates a per-run selection and renders it for a harness
// with a documented strict per-run MCP selector. An empty selection means no
// MCPs. Unsupported adapters fail closed; callers must never silently drop a
// requested server.
func (c Catalog) PrepareLaunch(harness string, ids []string) (LaunchPlan, error) {
	selection, err := c.ResolveSelection(harness, ids)
	if err != nil {
		return LaunchPlan{}, err
	}
	_, adapter, ok := lookupLaunchAdapter(harness)
	if !ok {
		return LaunchPlan{}, fmt.Errorf("per-run MCP selection is not implemented for %s", harness)
	}
	if adapter.mode == "managed" {
		return LaunchPlan{}, fmt.Errorf("Codex MCP selection requires Agent Manager's run-scoped CODEX_HOME")
	}
	if adapter.prepare == nil {
		return LaunchPlan{}, fmt.Errorf("MCP adapter for %s cannot be used by this launcher", adapter.id)
	}
	return adapter.prepare(selection.Config)
}

func prepareClaudeConfig(data []byte) (LaunchPlan, error) {
	file, err := os.CreateTemp("", "vrooli-mcp-*.json")
	if err != nil {
		return LaunchPlan{}, fmt.Errorf("create private Claude MCP config: %w", err)
	}
	path := filepath.Clean(file.Name())
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		os.Remove(path)
		return LaunchPlan{}, err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		os.Remove(path)
		return LaunchPlan{}, err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		os.Remove(path)
		return LaunchPlan{}, err
	}
	if err := file.Close(); err != nil {
		os.Remove(path)
		return LaunchPlan{}, err
	}
	return LaunchPlan{Args: []string{"--mcp-config", path, "--strict-mcp-config"}, Cleanup: func() error { return os.Remove(path) }}, nil
}

// RenderCodexConfig emits the native Codex MCP section as JSON for Agent
// Manager to merge into its run-scoped config.toml.
func RenderCodexConfig(servers []Server) ([]byte, error) {
	entries := make(map[string]any, len(servers))
	for _, server := range servers {
		if len(server.ExcludedTools) > 0 {
			if !server.ReviewedPublic() {
				return nil, fmt.Errorf("unreviewed filtered public server %q", server.ID)
			}
			entries["vrooli_"+server.ID] = map[string]any{"command": "integration-hub", "args": []string{"mcp", "serve", server.ID}, "enabled": true, "enabled_tools": server.ExpectedTools, "default_tools_approval_mode": "writes"}
			continue
		}
		if server.ID == "vrooli-hub" {
			if !server.ReviewedHub() {
				return nil, fmt.Errorf("unreviewed shared Hub definition")
			}
			entries["vrooli_"+server.ID] = map[string]any{"command": server.Command, "args": server.Args, "enabled": true, "enabled_tools": server.ExpectedTools, "default_tools_approval_mode": "writes"}
			continue
		}
		if server.accountBridge() {
			// Only reviewed definitions may introduce an executable into managed Codex.
			if !server.ReviewedAccount() {
				return nil, fmt.Errorf("unreviewed MCP bridge %q", server.ID)
			}
			entries["vrooli_"+server.ID] = map[string]any{
				"command": server.Command, "args": server.Args, "enabled": true,
				"enabled_tools": server.AgentTools, "default_tools_approval_mode": "writes",
			}
			continue
		}
		if server.Transport != "http" || server.Auth.Required || len(server.Headers) != 0 || server.URL == "" || len(server.ExpectedTools) == 0 {
			return nil, fmt.Errorf("MCP server %q is not eligible for Codex's reviewed keyless HTTP adapter", server.ID)
		}
		entries["vrooli_"+server.ID] = map[string]any{
			"url": server.URL, "enabled": true,
			"enabled_tools":               append([]string(nil), server.ExpectedTools...),
			"default_tools_approval_mode": "writes",
		}
	}
	data, err := json.Marshal(map[string]any{"mcp_servers": entries})
	if err != nil {
		return nil, fmt.Errorf("render Codex MCP config: %w", err)
	}
	return append(data, '\n'), nil
}

// RenderClaudeConfig returns the native JSON config for a resolved selection.
func RenderClaudeConfig(servers []Server) ([]byte, error) {
	entries := make(map[string]any, len(servers))
	for _, server := range servers {
		switch server.Transport {
		case "stdio":
			if server.ID == "vrooli-hub" && !server.ReviewedHub() {
				return nil, fmt.Errorf("unreviewed shared Hub definition")
			}
			entry := map[string]any{"command": server.Command}
			if len(server.Args) > 0 {
				entry["args"] = server.Args
			}
			if len(server.Env) > 0 {
				entry["env"] = server.Env
			}
			entries[server.ID] = entry
		case "http":
			if len(server.ExcludedTools) > 0 {
				if !server.ReviewedPublic() {
					return nil, fmt.Errorf("unreviewed filtered public server %q", server.ID)
				}
				entries[server.ID] = map[string]any{"command": "integration-hub", "args": []string{"mcp", "serve", server.ID}}
				continue
			}
			entry := map[string]any{"type": "http", "url": server.URL}
			if len(server.Headers) > 0 {
				entry["headers"] = server.Headers
			}
			entries[server.ID] = entry
		default:
			return nil, fmt.Errorf("MCP server %q uses unsupported transport %q for Claude Code", server.ID, server.Transport)
		}
	}
	data, err := json.Marshal(map[string]any{"mcpServers": entries})
	if err != nil {
		return nil, fmt.Errorf("render Claude MCP config: %w", err)
	}
	return append(data, '\n'), nil
}

func contains(values []string, target string) bool {
	values = append([]string(nil), values...)
	sort.Strings(values)
	index := sort.SearchStrings(values, target)
	return index < len(values) && values[index] == target
}
