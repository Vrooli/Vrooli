package vroolicli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/cli-core/agentcatalog/harness"
	"github.com/vrooli/cli-core/mcpcatalog"
	"github.com/vrooli/vrooli/internal/cli/clipolicy"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
)

const mcpInventorySchemaVersion = 2

func (app *App) runMCPCommand(ctx *AppContext, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		_, err := fmt.Fprintln(ctx.Stdout, "MCP management\n\nUsage:\n  vrooli [--json] mcp inventory [--check-updates]\n  vrooli [--json] mcp status [--check-updates]  (alias)\n  vrooli [--json] mcp update-check [id]\n  vrooli [--json] mcp probe <id>\n  vrooli [--json] mcp show <id>\n  vrooli mcp enable <id>\n  vrooli mcp disable <id>\n  vrooli mcp add --file <server.json>\n  vrooli mcp remove <id>\n\nThe same commands are available below `vrooli resource mcp`. Enable/disable controls eligibility for explicit Vrooli per-run selection; it does not rewrite native client configuration. Inventory calls local config readers only. --check-updates reads package metadata, never provider data. `probe` explicitly starts a stdio server or contacts a configured Streamable HTTP endpoint for initialize/discovery and tools/list only; it never calls an MCP tool or signs in. Starting a stdio server may execute configured code or download its package. HTTP redirects are refused to protect configured credentials. Removing a custom entry does not rewrite native client configuration; built-in entries can be disabled but not removed. The catalog is stored in the user config directory.")
		return err
	}
	path, err := mcpcatalog.DefaultConfigPath()
	if err != nil {
		return err
	}
	catalog, err := mcpcatalog.Load(path)
	if err != nil {
		return err
	}
	switch args[0] {
	case "status", "list", "inventory":
		checkUpdates := len(args) == 2 && args[1] == "--check-updates"
		if len(args) > 1 && !checkUpdates {
			return clipolicy.UsageErrorf("mcp status", "usage: vrooli mcp status [--check-updates]")
		}
		updates := map[string]mcpcatalog.UpdateResult{}
		if checkUpdates {
			updates, err = checkAndRecordMCPUpdates(ctx.OperationContext(), path, catalog.Servers)
			if err != nil {
				return err
			}
		} else {
			updates = loadMCPUpdateStatuses(path, catalog, time.Now().UTC())
		}
		probes := mcpProbeStatuses(path, catalog, time.Now().UTC())
		native, discoveryErr := codexMCPInventory(ctx.OperationContext(), catalog)
		var attention []string
		if discoveryErr != nil {
			attention = append(attention, discoveryErr.Error())
		}
		for _, discover := range []func(context.Context, mcpcatalog.Catalog) ([]nativeMCPEntry, error){grokMCPInventory, antigravityMCPInventory} {
			entries, discoveryErr := discover(ctx.OperationContext(), catalog)
			if discoveryErr != nil {
				attention = append(attention, discoveryErr.Error())
				continue
			}
			native = append(native, entries...)
		}
		home, homeErr := os.UserHomeDir()
		cwd, cwdErr := os.Getwd()
		if homeErr != nil || cwdErr != nil {
			attention = append(attention, "Claude Code and OpenCode inventory unavailable: home or working directory could not be resolved")
		} else {
			for _, report := range []harnessMCPDiscovery{
				discoverClaudeMCP(home, cwd, catalog),
				discoverOpenCodeMCP(home, os.Getenv("XDG_CONFIG_HOME"), cwd, catalog),
			} {
				native = append(native, report.Entries...)
				attention = append(attention, report.Warnings...)
			}
		}
		slices.SortFunc(native, compareHarnessMCPEntries)
		return app.printMCPStatus(ctx.Stdout, catalog, localCodingHarnessStatus(exec.LookPath), native, attention, updates, probes, ctx.Globals.JSON)
	case "update-check":
		if len(args) > 2 {
			return clipolicy.UsageErrorf("mcp update-check", "usage: vrooli mcp update-check [id]")
		}
		servers := catalog.Servers
		if len(args) == 2 {
			server, ok := catalog.Lookup(args[1])
			if !ok {
				return fmt.Errorf("MCP server %q is not in the shared catalog", args[1])
			}
			servers = []mcpcatalog.Server{server}
		}
		updates, err := checkAndRecordMCPUpdates(ctx.OperationContext(), path, servers)
		if err != nil {
			return err
		}
		if ctx.Globals.JSON {
			return json.NewEncoder(ctx.Stdout).Encode(updates)
		}
		for _, server := range servers {
			result := updates[server.ID]
			fmt.Fprintf(ctx.Stdout, "%-12s pinned=%-12s latest=%-12s state=%s\n", result.ID, result.Pinned, result.Latest, result.State)
			if result.Message != "" {
				fmt.Fprintf(ctx.Stdout, "  %s\n", result.Message)
			}
		}
		return nil
	case "probe":
		if len(args) != 2 {
			return clipolicy.UsageErrorf("mcp probe", "usage: vrooli [--json] mcp probe <id>")
		}
		server, ok := catalog.Lookup(args[1])
		if !ok {
			return fmt.Errorf("MCP server %q is not in the shared catalog", args[1])
		}
		probeCtx, cancel := context.WithTimeout(ctx.OperationContext(), 20*time.Second)
		defer cancel()
		result, probeErr := mcpcatalog.Probe(probeCtx, server)
		observedAt := time.Now().UTC()
		if err := mcpcatalog.SaveProbeReceipt(path, server, result, probeErr == nil, observedAt); err != nil {
			return fmt.Errorf("save MCP probe receipt: %w", err)
		}
		if ctx.Globals.JSON {
			state := "protocol_ok"
			if probeErr != nil {
				state = "probe_failed"
			}
			response := map[string]any{"server_id": server.ID, "state": state, "observed_at": observedAt, "protocol": result.ProtocolVersion, "tool_count": result.ToolCount, "tool_names": result.ToolNames, "tool_surface": probeToolSurface(server, result), "tools_called": false}
			if probeErr == nil && len(server.ExpectedTools) > 0 {
				unexpected, missing := mcpcatalog.CompareToolNames(server.ExpectedTools, result.ToolNames)
				response["unexpected_tools"] = unexpected
				response["missing_tools"] = missing
			}
			if probeErr != nil {
				response["error"] = probeErr.Error()
			}
			if err := json.NewEncoder(ctx.Stdout).Encode(response); err != nil {
				return err
			}
		} else if probeErr == nil {
			fmt.Fprintf(ctx.Stdout, "%s protocol probe succeeded: protocol=%s tools=%d; no tools were called\n", server.ID, result.ProtocolVersion, result.ToolCount)
		} else {
			fmt.Fprintf(ctx.Stdout, "%s protocol probe failed; failure receipt saved\n", server.ID)
		}
		return probeErr
	case "show":
		return app.showMCP(ctx.Stdout, catalog, args[1:], ctx.Globals.JSON)
	case "enable", "disable":
		if len(args) != 2 {
			return clipolicy.UsageErrorf("mcp "+args[0], "usage: vrooli mcp %s <id>", args[0])
		}
		changed := false
		for i := range catalog.Servers {
			if catalog.Servers[i].ID == args[1] {
				catalog.Servers[i].Enabled = args[0] == "enable"
				changed = true
				break
			}
		}
		if !changed {
			return fmt.Errorf("MCP server %q is not in the shared catalog", args[1])
		}
		if err := mcpcatalog.SaveOverlay(path, catalog); err != nil {
			return err
		}
		verb := "Disabled"
		if args[0] == "enable" {
			verb = "Enabled"
		}
		_, err := fmt.Fprintf(ctx.Stdout, "%s MCP server %s for Vrooli per-run selection in %s\n", verb, args[1], path)
		return err
	case "remove":
		if len(args) != 2 {
			return clipolicy.UsageErrorf("mcp remove", "usage: vrooli mcp remove <id>")
		}
		if _, ok := catalog.Lookup(args[1]); !ok {
			return fmt.Errorf("MCP server %q is not in the shared catalog", args[1])
		}
		if err := mcpcatalog.RemoveCustomOverlay(path, args[1]); err != nil {
			return err
		}
		_, err := fmt.Fprintf(ctx.Stdout, "Removed custom MCP server %s from the shared catalog; native client configuration was not changed\n", args[1])
		return err
	case "add":
		return app.addMCP(ctx, path, catalog, args[1:])
	default:
		return clipolicy.UsageErrorf("mcp", "unsupported MCP command %q (supported: inventory, status, update-check, probe, show, enable, disable, add, remove)", args[0])
	}
}

type nativeMCPEntry = harnessMCPDiscoveryEntry

type codingHarnessMCPStatus struct {
	ID              string `json:"id"`
	BinaryAvailable bool   `json:"binary_available"`
	MCPSupported    bool   `json:"mcp_supported"`
	RunSelection    string `json:"run_selection"`
}

func localCodingHarnessStatus(lookPath func(string) (string, error)) []codingHarnessMCPStatus {
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	result := make([]codingHarnessMCPStatus, 0)
	for _, descriptor := range harness.Builtin().All() {
		_, err := lookPath(descriptor.Binary)
		mode := "not_supported"
		if descriptor.Features.MCP {
			mode = mcpcatalog.RunSelectionMode(descriptor.ID)
		}
		result = append(result, codingHarnessMCPStatus{
			ID: descriptor.ID, BinaryAvailable: err == nil,
			MCPSupported: descriptor.Features.MCP, RunSelection: mode,
		})
	}
	return result
}

func checkAndRecordMCPUpdates(ctx context.Context, catalogPath string, servers []mcpcatalog.Server) (map[string]mcpcatalog.UpdateResult, error) {
	results := make(map[string]mcpcatalog.UpdateResult, len(servers))
	observedAt := time.Now().UTC()
	for _, server := range servers {
		result := mcpcatalog.CheckUpdate(ctx, server, nil)
		result.ObservedAt = observedAt
		if err := mcpcatalog.SaveUpdateReceipt(catalogPath, server, result, observedAt); err != nil {
			return nil, fmt.Errorf("save update receipt for MCP %s: %w", server.ID, err)
		}
		results[server.ID] = result
	}
	return results, nil
}

func loadMCPUpdateStatuses(catalogPath string, catalog mcpcatalog.Catalog, now time.Time) map[string]mcpcatalog.UpdateResult {
	results := make(map[string]mcpcatalog.UpdateResult, len(catalog.Servers))
	for _, server := range catalog.Servers {
		if server.Package == "" || server.Version == "" {
			continue
		}
		status, err := mcpcatalog.LoadUpdateStatus(catalogPath, server, now)
		if err != nil {
			status.State = "receipt_unavailable"
		}
		results[server.ID] = mcpcatalog.UpdateResult{
			ID: server.ID, Pinned: server.Version, Latest: status.Latest,
			State: status.State, Message: status.Message, ObservedAt: status.ObservedAt,
		}
	}
	return results
}

func codexMCPInventory(parent context.Context, catalog mcpcatalog.Catalog) ([]nativeMCPEntry, error) {
	path, err := exec.LookPath("codex")
	if err != nil {
		return nil, fmt.Errorf("Codex inventory unavailable: executable not found")
	}
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "mcp", "list", "--json")
	cmd.Stderr = io.Discard
	var output boundedMCPOutput
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("Codex inventory unavailable: local `codex mcp list --json` failed")
	}
	var rows []struct {
		Name      string `json:"name"`
		Enabled   bool   `json:"enabled"`
		Transport struct {
			Type    string            `json:"type"`
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
			URL     string            `json:"url"`
		} `json:"transport"`
	}
	if err := json.Unmarshal(output.Bytes(), &rows); err != nil {
		return nil, fmt.Errorf("Codex inventory unavailable: local MCP list output was invalid")
	}
	entries := make([]nativeMCPEntry, 0, len(rows))
	for _, row := range rows {
		server, managed := catalog.Lookup(row.Name)
		var drift *bool
		if managed {
			driftValue := false
			switch server.Transport {
			case "stdio":
				driftValue = row.Transport.Type != "stdio" || row.Transport.Command != server.Command || !slices.Equal(row.Transport.Args, server.Args) || !maps.Equal(row.Transport.Env, server.Env)
			case "http":
				driftValue = row.Transport.Type != "http" || row.Transport.URL != server.URL
			}
			drift = boolPointer(driftValue)
		}
		entry := nativeMCPEntry{Harness: "codex", ID: row.Name, Enabled: boolPointer(row.Enabled), CatalogMatch: boolPointer(managed), Drift: drift}
		if managed {
			entry.CatalogEligible = boolPointer(server.Enabled)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

type boundedMCPOutput struct{ bytes.Buffer }

func (b *boundedMCPOutput) Write(p []byte) (int, error) {
	const maxBytes = 1 << 20
	if b.Len()+len(p) > maxBytes {
		return 0, fmt.Errorf("Codex MCP inventory exceeds 1 MiB")
	}
	return b.Buffer.Write(p)
}

func mcpProbeStatuses(catalogPath string, catalog mcpcatalog.Catalog, now time.Time) map[string]mcpcatalog.ProbeStatus {
	probes := make(map[string]mcpcatalog.ProbeStatus, len(catalog.Servers))
	for _, server := range catalog.Servers {
		status, err := mcpcatalog.LoadProbeStatus(catalogPath, server, now)
		if err != nil {
			if status.State == "" {
				status.State = "invalid_receipt"
			}
			probes[server.ID] = status
			continue
		}
		probes[server.ID] = status
	}
	return probes
}

func (app *App) printMCPStatus(out io.Writer, catalog mcpcatalog.Catalog, harnesses []codingHarnessMCPStatus, native []nativeMCPEntry, discoveryAttention []string, updates map[string]mcpcatalog.UpdateResult, probes map[string]mcpcatalog.ProbeStatus, asJSON bool) error {
	statuses := catalog.Status(exec.LookPath)
	for i := range statuses {
		probe := probes[statuses[i].Server.ID]
		if probe.State == "" {
			probe.State = "not_probed"
		}
		statuses[i].ProbeState = probe.State
		if !probe.ObservedAt.IsZero() {
			observedAt := probe.ObservedAt
			statuses[i].LastProbeAt = &observedAt
		}
		statuses[i].ProbeProtocol = probe.Protocol
		if probe.State == "protocol_ok" {
			toolCount := probe.ToolCount
			statuses[i].ProbeToolCount = &toolCount
			statuses[i].ProbeToolSurface = probe.ToolSurface
			statuses[i].UnexpectedTools = probe.UnexpectedTools
			statuses[i].MissingTools = probe.MissingTools
			if len(statuses[i].Server.ExpectedTools) > 0 && probe.ToolSurface == "" {
				statuses[i].ProbeToolSurface = "not_recorded"
				statuses[i].Attention = append(statuses[i].Attention, "Declared tool surface has no comparison receipt; run `vrooli mcp probe`")
			}
			if probe.ToolSurface == "differs_from_expected" {
				statuses[i].Attention = append(statuses[i].Attention, "Discovered tool surface differs from the catalog expectation; review before selection")
			}
		}
		switch probe.State {
		case "probe_failed":
			statuses[i].Attention = append(statuses[i].Attention, "MCP protocol probe failed; rerun `vrooli mcp probe "+statuses[i].Server.ID+"` to inspect the result")
		case "invalid_receipt", "stale", "stale_config":
			statuses[i].Attention = append(statuses[i].Attention, "MCP protocol evidence needs refresh; run `vrooli mcp probe "+statuses[i].Server.ID+"`")
		case "receipt_unavailable":
			statuses[i].Attention = append(statuses[i].Attention, "MCP protocol receipt could not be read; check catalog config-directory access")
		}
		if update, ok := updates[statuses[i].Server.ID]; ok {
			statuses[i].UpdateState = update.State
			statuses[i].LatestVersion = update.Latest
			if !update.ObservedAt.IsZero() {
				observedAt := update.ObservedAt
				statuses[i].LastUpdateCheckAt = &observedAt
			}
			switch update.State {
			case "current", "version_differs", "unknown":
				statuses[i].Attention = withoutAttention(statuses[i].Attention, "Check whether a newer package version is available")
			}
			if update.State == "version_differs" && update.Message == "" {
				update.Message = "review package release notes and terms before changing the pin"
			}
			if (update.State == "version_differs" || update.State == "unknown") && update.Message != "" {
				statuses[i].Attention = append(statuses[i].Attention, update.Message)
			}
			if update.State == "receipt_unavailable" || update.State == "invalid_receipt" {
				statuses[i].Attention = append(statuses[i].Attention, "Package update check receipt needs attention; run `vrooli mcp update-check`")
			}
		}
	}
	if asJSON {
		response := map[string]any{"schema_version": mcpInventorySchemaVersion, "servers": statuses, "harnesses": harnesses, "native_config": native}
		if len(discoveryAttention) > 0 {
			response["discovery_attention"] = discoveryAttention
		}
		return json.NewEncoder(out).Encode(response)
	}
	if len(statuses) == 0 {
		_, err := fmt.Fprintln(out, "No MCP servers are declared.")
		return err
	}
	for _, status := range statuses {
		selection := "disabled"
		if status.Server.Enabled {
			selection = "eligible"
		}
		auth := status.AuthState
		if auth == "" {
			auth = "not_required"
		}
		fmt.Fprintf(out, "%-12s selection=%-8s availability=%-20s %-8s health=%-12s auth=%s %s\n", status.Server.ID, selection, status.Availability, status.Server.Transport, status.Health, auth, status.Server.Description)
		if status.Server.Version != "" {
			fmt.Fprintf(out, "  pinned: %s", status.Server.Version)
			if status.Server.Package != "" {
				fmt.Fprintf(out, " (%s)", status.Server.Package)
			}
			fmt.Fprintln(out)
			if status.LatestVersion != "" {
				fmt.Fprintf(out, "  latest: %s (%s)", status.LatestVersion, status.UpdateState)
				if status.LastUpdateCheckAt != nil {
					fmt.Fprintf(out, " checked=%s", status.LastUpdateCheckAt.UTC().Format(time.RFC3339))
				}
				fmt.Fprintln(out)
			}
		}
		probe := status.ProbeState
		if probe == "" {
			probe = "not_probed"
		}
		if status.ProbeProtocol != "" {
			fmt.Fprintf(out, "  protocol probe: %s protocol=%s tools=%d", probe, status.ProbeProtocol, valueOrZero(status.ProbeToolCount))
			if status.ProbeToolSurface != "" {
				fmt.Fprintf(out, " tool-surface=%s", status.ProbeToolSurface)
			}
			if status.LastProbeAt != nil {
				fmt.Fprintf(out, " at=%s", status.LastProbeAt.UTC().Format(time.RFC3339))
			}
			fmt.Fprintln(out)
			if len(status.UnexpectedTools) > 0 {
				fmt.Fprintf(out, "  unexpected tools: %s\n", strings.Join(status.UnexpectedTools, ", "))
			}
			if len(status.MissingTools) > 0 {
				fmt.Fprintf(out, "  missing expected tools: %s\n", strings.Join(status.MissingTools, ", "))
			}
		} else {
			fmt.Fprintf(out, "  protocol probe: %s\n", probe)
		}
		for _, item := range status.Attention {
			fmt.Fprintf(out, "  attention: %s\n", item)
		}
	}
	for _, status := range harnesses {
		binary := "missing"
		if status.BinaryAvailable {
			binary = "available"
		}
		mcp := "unsupported"
		if status.MCPSupported {
			mcp = "supported"
		}
		fmt.Fprintf(out, "harness %-12s binary=%-9s mcp=%-11s per-run=%s\n", status.ID, binary, mcp, status.RunSelection)
	}
	for _, entry := range native {
		state := "unknown"
		if entry.Enabled != nil {
			state = "disabled"
			if *entry.Enabled {
				state = "enabled"
			}
		}
		ownership := "comparison unknown"
		if entry.CatalogMatch != nil && !*entry.CatalogMatch {
			ownership = "not in shared catalog"
		} else if entry.CatalogMatch != nil && *entry.CatalogMatch {
			ownership = "catalog match; drift unknown"
		}
		if entry.Drift != nil && *entry.Drift {
			ownership = "drift from catalog"
		} else if entry.Drift != nil && !*entry.Drift && entry.CatalogMatch != nil && *entry.CatalogMatch {
			ownership = "catalog match"
		}
		fmt.Fprintf(out, "%-12s %-11s %-8s native config (%s)\n", entry.ID, state, entry.Harness, ownership)
		if entry.Drift != nil && *entry.Drift {
			fmt.Fprintf(out, "  attention: reconcile native config from the shared catalog\n")
		} else if entry.CatalogMatch != nil && !*entry.CatalogMatch && entry.Enabled != nil && *entry.Enabled {
			fmt.Fprintf(out, "  note: this native server is unmanaged by the shared catalog\n")
		} else if entry.CatalogMatch != nil && *entry.CatalogMatch && entry.Drift == nil {
			fmt.Fprintf(out, "  attention: comparison is inconclusive; inspect client config in its secure local file\n")
		} else if entry.CatalogMatch == nil {
			fmt.Fprintf(out, "  attention: catalog ownership is unknown; inspect client config in its secure local file\n")
		}
		if entry.Enabled != nil && *entry.Enabled && entry.CatalogMatch != nil && *entry.CatalogMatch {
			fmt.Fprintf(out, "  attention: this catalog-listed ID is enabled in native client config independently of Vrooli per-run selection\n")
		}
		if entry.Enabled != nil && *entry.Enabled && entry.CatalogEligible != nil && !*entry.CatalogEligible {
			fmt.Fprintf(out, "  attention: catalog selection is disabled; this does not disable the native client entry\n")
		}
	}
	for _, warning := range discoveryAttention {
		fmt.Fprintf(out, "attention: %s\n", warning)
	}
	_, err := fmt.Fprintln(out, "\nVrooli-managed Claude runs use the shared selection, empty by default; native client entries remain independently configured outside those run paths. Other harnesses without a verified selector retain native behavior. Credential file presence is checked locally without reading contents; provider connections, credential validity/scopes, and property access are not probed. Client inventory shows IDs and status only, never configuration values. Use `vrooli mcp help` for catalog management.")
	return err
}

func valueOrZero(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}

func withoutAttention(items []string, unwanted string) []string {
	filtered := items[:0]
	for _, item := range items {
		if item != unwanted {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func (app *App) showMCP(out io.Writer, catalog mcpcatalog.Catalog, args []string, asJSON bool) error {
	if len(args) != 1 {
		return clipolicy.UsageErrorf("mcp show", "usage: vrooli mcp show <id>")
	}
	server, ok := catalog.Lookup(args[0])
	if !ok {
		return fmt.Errorf("MCP server %q is not in the shared catalog", args[0])
	}
	server = server.Redacted()
	if asJSON {
		return json.NewEncoder(out).Encode(server)
	}
	data, err := json.MarshalIndent(server, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, string(data))
	return err
}

func (app *App) addMCP(ctx *AppContext, path string, catalog mcpcatalog.Catalog, args []string) error {
	fs := commandtree.NewFlagSet("vrooli mcp add")
	fs.SetOutput(ctx.Stderr)
	filePath := fs.String("file", "", "JSON file containing one MCP server definition")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*filePath) == "" {
		return clipolicy.UsageErrorf("mcp add", "usage: vrooli mcp add --file <server.json>")
	}
	data, err := os.ReadFile(*filePath)
	if err != nil {
		return fmt.Errorf("read server definition: %w", err)
	}
	server, err := mcpcatalog.DecodeServer(data)
	if err != nil {
		return err
	}
	for i := range catalog.Servers {
		if catalog.Servers[i].ID == server.ID {
			catalog.Servers[i] = server
			if err := mcpcatalog.SaveOverlay(path, catalog); err != nil {
				return err
			}
			_, err := fmt.Fprintf(ctx.Stdout, "Updated MCP server %s\n", server.ID)
			return err
		}
	}
	catalog.Servers = append(catalog.Servers, server)
	if err := mcpcatalog.SaveOverlay(path, catalog); err != nil {
		return err
	}
	_, err = fmt.Fprintf(ctx.Stdout, "Added MCP server %s\n", server.ID)
	return err
}

func probeToolSurface(server mcpcatalog.Server, result mcpcatalog.ProbeResult) string {
	if len(server.ExpectedTools) == 0 {
		return "not_declared"
	}
	if result.ProtocolVersion == "" {
		return "not_recorded"
	}
	unexpected, missing := mcpcatalog.CompareToolNames(server.ExpectedTools, result.ToolNames)
	if len(unexpected) > 0 || len(missing) > 0 {
		return "differs_from_expected"
	}
	return "matches_expected"
}
