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
	"github.com/vrooli/vrooli/internal/cliout"
)

const mcpInventorySchemaVersion = 2
const maxMCPDefinitionBytes = 1 << 20

func (app *App) runMCPCommand(ctx *AppContext, args []string) error {
	if isMCPHelp(args) {
		return printMCPHelp(ctx.Stdout)
	}
	path, err := mcpcatalog.DefaultConfigPath()
	if err != nil {
		return err
	}
	catalog, err := mcpcatalog.Load(path)
	if err != nil {
		return err
	}
	command, rest := args[0], args[1:]
	handlers := map[string]func() error{
		"status":       func() error { return app.runMCPInventory(ctx, path, catalog, rest) },
		"list":         func() error { return app.runMCPInventory(ctx, path, catalog, rest) },
		"inventory":    func() error { return app.runMCPInventory(ctx, path, catalog, rest) },
		"update-check": func() error { return app.runMCPUpdateCheck(ctx, path, catalog, rest) },
		"probe":        func() error { return app.runMCPProbe(ctx, path, catalog, rest) },
		"show":         func() error { return app.showMCP(ctx.Stdout, catalog, rest, ctx.Globals.JSON) },
		"enable":       func() error { return updateMCPSelection(ctx.Stdout, path, catalog, command, rest) },
		"disable":      func() error { return updateMCPSelection(ctx.Stdout, path, catalog, command, rest) },
		"remove":       func() error { return removeMCPEntry(ctx.Stdout, path, catalog, rest) },
		"add":          func() error { return app.addMCP(ctx, path, catalog, rest) },
	}
	handler, ok := handlers[command]
	if !ok {
		return clipolicy.UsageErrorf("mcp", "unsupported MCP command %q (supported: inventory, status, update-check, probe, show, enable, disable, add, remove)", command)
	}
	return handler()
}

func isMCPHelp(args []string) bool {
	return len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help"
}

func printMCPHelp(out io.Writer) error {
	_, err := fmt.Fprintln(out, "MCP management\n\nUsage:\n  vrooli [--json] mcp inventory [--check-updates]\n  vrooli [--json] mcp status [--check-updates]  (alias)\n  vrooli [--json] mcp update-check [id]\n  vrooli [--json] mcp probe <id>\n  vrooli [--json] mcp show <id>\n  vrooli mcp enable <id>\n  vrooli mcp disable <id>\n  vrooli mcp add --file <server.json>\n  vrooli mcp remove <id>\n\nThe same commands are available below `vrooli resource mcp`. Enable/disable controls eligibility for explicit Vrooli per-run selection; it does not rewrite native client configuration. Inventory calls local config readers only. --check-updates reads package metadata, never provider data. `probe` explicitly starts a stdio server or contacts a configured Streamable HTTP endpoint for initialize/discovery and tools/list only; it never calls an MCP tool or signs in. Starting a stdio server may execute configured code or download its package. HTTP redirects are refused to protect configured credentials. Removing a custom entry does not rewrite native client configuration; built-in entries can be disabled but not removed. The catalog is stored in the user config directory.")
	return err
}

func (app *App) runMCPInventory(ctx *AppContext, path string, catalog mcpcatalog.Catalog, args []string) error {
	checkUpdates := len(args) == 1 && args[0] == "--check-updates"
	if len(args) > 0 && !checkUpdates {
		return clipolicy.UsageErrorf("mcp status", "usage: vrooli mcp status [--check-updates]")
	}
	updates := loadMCPUpdateStatuses(path, catalog, time.Now().UTC())
	if checkUpdates {
		var err error
		updates, err = checkAndRecordMCPUpdates(ctx.OperationContext(), path, catalog.Servers)
		if err != nil {
			return err
		}
	}
	probes := mcpProbeStatuses(path, catalog, time.Now().UTC())
	native, attention := discoverMCPNativeEntries(ctx, catalog)
	return app.printMCPStatus(ctx.Stdout, catalog, localCodingHarnessStatus(exec.LookPath), native, attention, updates, probes, ctx.Globals.JSON)
}

func discoverMCPNativeEntries(ctx *AppContext, catalog mcpcatalog.Catalog) ([]nativeMCPEntry, []string) {
	native, err := codexMCPInventory(ctx.OperationContext(), catalog)
	var attention []string
	if err != nil {
		attention = append(attention, err.Error())
	}
	for _, discover := range []func(context.Context, mcpcatalog.Catalog) ([]nativeMCPEntry, error){grokMCPInventory, antigravityMCPInventory} {
		entries, discoverErr := discover(ctx.OperationContext(), catalog)
		if discoverErr != nil {
			attention = append(attention, discoverErr.Error())
			continue
		}
		native = append(native, entries...)
	}
	additional, warnings := discoverLocalMCPEntries(catalog)
	native = append(native, additional...)
	attention = append(attention, warnings...)
	slices.SortFunc(native, compareHarnessMCPEntries)
	return native, attention
}

func discoverLocalMCPEntries(catalog mcpcatalog.Catalog) ([]nativeMCPEntry, []string) {
	home, homeErr := os.UserHomeDir()
	cwd, cwdErr := os.Getwd()
	if homeErr != nil || cwdErr != nil {
		return nil, []string{"Claude Code and OpenCode inventory unavailable: home or working directory could not be resolved"}
	}
	var entries []nativeMCPEntry
	var warnings []string
	for _, report := range []harnessMCPDiscovery{discoverClaudeMCP(home, cwd, catalog), discoverOpenCodeMCP(home, os.Getenv("XDG_CONFIG_HOME"), cwd, catalog)} {
		entries = append(entries, report.Entries...)
		warnings = append(warnings, report.Warnings...)
	}
	return entries, warnings
}

func (app *App) runMCPUpdateCheck(ctx *AppContext, path string, catalog mcpcatalog.Catalog, args []string) error {
	if len(args) > 1 {
		return clipolicy.UsageErrorf("mcp update-check", "usage: vrooli mcp update-check [id]")
	}
	servers, err := selectedMCPServers(catalog, args)
	if err != nil {
		return err
	}
	updates, err := checkAndRecordMCPUpdates(ctx.OperationContext(), path, servers)
	if err != nil {
		return err
	}
	if ctx.Globals.JSON {
		return cliout.WriteJSON(ctx.Stdout, updates)
	}
	return printMCPUpdateResults(ctx.Stdout, servers, updates)
}

func selectedMCPServers(catalog mcpcatalog.Catalog, args []string) ([]mcpcatalog.Server, error) {
	if len(args) == 0 {
		return catalog.Servers, nil
	}
	server, ok := catalog.Lookup(args[0])
	if !ok {
		return nil, fmt.Errorf("MCP server %q is not in the shared catalog", args[0])
	}
	return []mcpcatalog.Server{server}, nil
}

func printMCPUpdateResults(out io.Writer, servers []mcpcatalog.Server, updates map[string]mcpcatalog.UpdateResult) error {
	for _, server := range servers {
		result := updates[server.ID]
		if _, err := fmt.Fprintf(out, "%-12s pinned=%-12s latest=%-12s state=%s\n", result.ID, result.Pinned, result.Latest, result.State); err != nil {
			return err
		}
		if result.Message != "" {
			if _, err := fmt.Fprintf(out, "  %s\n", result.Message); err != nil {
				return err
			}
		}
	}
	return nil
}

func (app *App) runMCPProbe(ctx *AppContext, path string, catalog mcpcatalog.Catalog, args []string) error {
	if len(args) != 1 {
		return clipolicy.UsageErrorf("mcp probe", "usage: vrooli [--json] mcp probe <id>")
	}
	server, ok := catalog.Lookup(args[0])
	if !ok {
		return fmt.Errorf("MCP server %q is not in the shared catalog", args[0])
	}
	probeCtx, cancel := context.WithTimeout(ctx.OperationContext(), 20*time.Second)
	defer cancel()
	result, probeErr := mcpcatalog.Probe(probeCtx, server)
	observedAt := time.Now().UTC()
	if err := mcpcatalog.SaveProbeOutcome(path, server, result, probeErr, observedAt); err != nil {
		return fmt.Errorf("save MCP probe receipt: %w", err)
	}
	if err := renderMCPProbeResult(ctx.Stdout, ctx.Globals.JSON, server, result, probeErr, observedAt); err != nil {
		return err
	}
	return probeErr
}

func renderMCPProbeResult(out io.Writer, asJSON bool, server mcpcatalog.Server, result mcpcatalog.ProbeResult, probeErr error, observedAt time.Time) error {
	if asJSON {
		return cliout.WriteJSON(out, mcpProbeResponse(server, result, probeErr, observedAt))
	}
	if probeErr == nil {
		_, err := fmt.Fprintf(out, "%s protocol probe succeeded: protocol=%s tools=%d; no tools were called\n", server.ID, result.ProtocolVersion, result.ToolCount)
		return err
	}
	_, err := fmt.Fprintf(out, "%s protocol probe failed; failure receipt saved\n", server.ID)
	return err
}

func updateMCPSelection(out io.Writer, path string, catalog mcpcatalog.Catalog, action string, args []string) error {
	if len(args) != 1 {
		return clipolicy.UsageErrorf("mcp "+action, "usage: vrooli mcp %s <id>", action)
	}
	server, ok := catalog.Lookup(args[0])
	if !ok {
		return fmt.Errorf("MCP server %q is not in the shared catalog", args[0])
	}
	for i := range catalog.Servers {
		if catalog.Servers[i].ID == server.ID {
			catalog.Servers[i].Enabled = action == "enable"
			break
		}
	}
	if err := mcpcatalog.SaveOverlay(path, catalog); err != nil {
		return err
	}
	verb := "Disabled"
	if action == "enable" {
		verb = "Enabled"
	}
	_, err := fmt.Fprintf(out, "%s MCP server %s for Vrooli per-run selection in %s\n", verb, server.ID, path)
	return err
}

func removeMCPEntry(out io.Writer, path string, catalog mcpcatalog.Catalog, args []string) error {
	if len(args) != 1 {
		return clipolicy.UsageErrorf("mcp remove", "usage: vrooli mcp remove <id>")
	}
	if _, ok := catalog.Lookup(args[0]); !ok {
		return fmt.Errorf("MCP server %q is not in the shared catalog", args[0])
	}
	if err := mcpcatalog.RemoveCustomOverlay(path, args[0]); err != nil {
		return err
	}
	_, err := fmt.Fprintf(out, "Removed custom MCP server %s from the shared catalog; native client configuration was not changed\n", args[0])
	return err
}

func mcpProbeResponse(server mcpcatalog.Server, result mcpcatalog.ProbeResult, probeErr error, observedAt time.Time) map[string]any {
	state := mcpcatalog.ProbeState(probeErr)
	response := map[string]any{"server_id": server.ID, "state": state, "observed_at": observedAt, "tools_called": false}
	if probeErr != nil {
		response["error"] = probeErr.Error()
		return response
	}
	response["protocol"] = result.ProtocolVersion
	response["tool_count"] = result.ToolCount
	response["tool_names"] = result.ToolNames
	response["tool_surface"] = probeToolSurface(server, result)
	if len(server.ExpectedTools) > 0 {
		unexpected, missing := server.CompareInventory(result.ToolNames)
		response["unexpected_tools"] = unexpected
		response["missing_tools"] = missing
	}
	return response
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
	output, err := readCodexMCPInventory(parent, path)
	if err != nil {
		return nil, err
	}
	rows, err := decodeCodexMCPInventory(output)
	if err != nil {
		return nil, err
	}
	return mapCodexMCPEntries(rows, catalog), nil
}

func readCodexMCPInventory(parent context.Context, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "mcp", "list", "--json")
	cmd.Stderr = io.Discard
	var output boundedMCPOutput
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("Codex inventory unavailable: local `codex mcp list --json` failed")
	}
	return output.Bytes(), nil
}

type codexMCPRow struct {
	Name      string               `json:"name"`
	Enabled   bool                 `json:"enabled"`
	Transport codexMCPRowTransport `json:"transport"`
}

type codexMCPRowTransport struct {
	Type    string            `json:"type"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
	URL     string            `json:"url"`
}

func decodeCodexMCPInventory(data []byte) ([]codexMCPRow, error) {
	var rows []codexMCPRow
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("Codex inventory unavailable: local MCP list output was invalid")
	}
	return rows, nil
}

func mapCodexMCPEntries(rows []codexMCPRow, catalog mcpcatalog.Catalog) []nativeMCPEntry {
	entries := make([]nativeMCPEntry, 0, len(rows))
	for _, row := range rows {
		server, managed := catalog.Lookup(row.Name)
		var drift *bool
		if managed {
			driftValue := codexMCPTransportDrift(row.Transport, server)
			drift = boolPointer(driftValue)
		}
		entry := nativeMCPEntry{Harness: "codex", ID: row.Name, Enabled: boolPointer(row.Enabled), CatalogMatch: boolPointer(managed), Drift: drift}
		if managed {
			entry.CatalogEligible = boolPointer(server.Enabled)
		}
		entries = append(entries, entry)
	}
	return entries
}

func codexMCPTransportDrift(observed codexMCPRowTransport, expected mcpcatalog.Server) bool {
	switch expected.Transport {
	case "stdio":
		return observed.Type != "stdio" || observed.Command != expected.Command || !slices.Equal(observed.Args, expected.Args) || !maps.Equal(observed.Env, expected.Env)
	case "http":
		return observed.Type != "http" || observed.URL != expected.URL
	default:
		return false
	}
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
		applyMCPProbeStatus(&statuses[i], probes[statuses[i].Server.ID])
		applyMCPUpdateStatus(&statuses[i], updates[statuses[i].Server.ID], hasMCPUpdate(updates, statuses[i].Server.ID))
	}
	if asJSON {
		return cliout.WriteJSON(out, newMCPStatusResponse(statuses, harnesses, native, discoveryAttention))
	}
	if len(statuses) == 0 {
		_, err := fmt.Fprintln(out, "No MCP servers are declared.")
		return err
	}
	for _, status := range statuses {
		printMCPServerStatus(out, status)
	}
	return printMCPStatusFooter(out, harnesses, native, discoveryAttention)
}

func hasMCPUpdate(updates map[string]mcpcatalog.UpdateResult, id string) bool {
	_, ok := updates[id]
	return ok
}

type mcpStatusResponse struct {
	SchemaVersion      int                      `json:"schema_version"`
	Servers            []mcpcatalog.EntryStatus `json:"servers"`
	Harnesses          []codingHarnessMCPStatus `json:"harnesses"`
	NativeConfig       []nativeMCPEntry         `json:"native_config"`
	DiscoveryAttention []string                 `json:"discovery_attention,omitempty"`
}

func newMCPStatusResponse(statuses []mcpcatalog.EntryStatus, harnesses []codingHarnessMCPStatus, native []nativeMCPEntry, attention []string) mcpStatusResponse {
	return mcpStatusResponse{SchemaVersion: mcpInventorySchemaVersion, Servers: statuses, Harnesses: harnesses, NativeConfig: native, DiscoveryAttention: attention}
}

func applyMCPProbeStatus(status *mcpcatalog.EntryStatus, probe mcpcatalog.ProbeStatus) {
	if probe.State == "" {
		probe.State = "not_probed"
	}
	status.ProbeState = probe.State
	if !probe.ObservedAt.IsZero() {
		observed := probe.ObservedAt
		status.LastProbeAt = &observed
	}
	status.ProbeProtocol = probe.Protocol
	if probe.State == "protocol_ok" {
		count := probe.ToolCount
		status.ProbeToolCount, status.ProbeToolSurface = &count, probe.ToolSurface
		status.UnexpectedTools, status.MissingTools = probe.UnexpectedTools, probe.MissingTools
		if len(status.Server.ExpectedTools) > 0 && probe.ToolSurface == "" {
			status.ProbeToolSurface = "not_recorded"
			status.Attention = append(status.Attention, "Declared tool surface has no comparison receipt; run `vrooli mcp probe`")
		}
		if probe.ToolSurface == "differs_from_expected" {
			status.Attention = append(status.Attention, "Discovered tool surface differs from the catalog expectation; review before selection")
		}
	}
	switch probe.State {
	case "access_denied":
		status.Attention = append(status.Attention, "Endpoint denied probe access (HTTP 401/403). Check access in the selected MCP host separately.")
	case "probe_failed":
		status.Attention = append(status.Attention, "MCP protocol probe failed; rerun `vrooli mcp probe "+status.Server.ID+"` to inspect the result")
	case "invalid_receipt", "stale", "stale_config":
		status.Attention = append(status.Attention, "MCP protocol evidence needs refresh; run `vrooli mcp probe "+status.Server.ID+"`")
	case "receipt_unavailable":
		status.Attention = append(status.Attention, "MCP protocol receipt could not be read; check catalog config-directory access")
	}
}

func applyMCPUpdateStatus(status *mcpcatalog.EntryStatus, update mcpcatalog.UpdateResult, exists bool) {
	if !exists {
		return
	}
	status.UpdateState, status.LatestVersion = update.State, update.Latest
	if !update.ObservedAt.IsZero() {
		observed := update.ObservedAt
		status.LastUpdateCheckAt = &observed
	}
	applyMCPUpdateAttention(status, update)
}

func applyMCPUpdateAttention(status *mcpcatalog.EntryStatus, update mcpcatalog.UpdateResult) {
	switch update.State {
	case "current", "version_differs", "unknown":
		status.Attention = withoutAttention(status.Attention, "Check whether a newer package version is available")
	}
	if update.State == "version_differs" && update.Message == "" {
		update.Message = "review package release notes and terms before changing the pin"
	}
	if (update.State == "version_differs" || update.State == "unknown") && update.Message != "" {
		status.Attention = append(status.Attention, update.Message)
	}
	if update.State == "receipt_unavailable" || update.State == "invalid_receipt" {
		status.Attention = append(status.Attention, "Package update check receipt needs attention; run `vrooli mcp update-check`")
	}
}

func printMCPServerStatus(out io.Writer, status mcpcatalog.EntryStatus) {
	selection, auth := "disabled", status.AuthState
	if status.Server.Enabled {
		selection = "eligible"
	}
	if auth == "" {
		auth = "not_required"
	}
	fmt.Fprintf(out, "%-12s selection=%-8s availability=%-20s %-8s health=%-12s auth=%s %s\n", status.Server.ID, selection, status.Availability, status.Server.Transport, status.Health, auth, status.Server.Description)
	printMCPVersionStatus(out, status)
	printMCPProbeStatus(out, status)
	for _, item := range status.Attention {
		fmt.Fprintf(out, "  attention: %s\n", item)
	}
}

func printMCPVersionStatus(out io.Writer, status mcpcatalog.EntryStatus) {
	if status.Server.Version == "" {
		return
	}
	fmt.Fprintf(out, "  pinned: %s", status.Server.Version)
	if status.Server.Package != "" {
		fmt.Fprintf(out, " (%s)", status.Server.Package)
	}
	fmt.Fprintln(out)
	if status.LatestVersion == "" {
		return
	}
	fmt.Fprintf(out, "  latest: %s (%s)", status.LatestVersion, status.UpdateState)
	if status.LastUpdateCheckAt != nil {
		fmt.Fprintf(out, " checked=%s", status.LastUpdateCheckAt.UTC().Format(time.RFC3339))
	}
	fmt.Fprintln(out)
}

func printMCPProbeStatus(out io.Writer, status mcpcatalog.EntryStatus) {
	probe := status.ProbeState
	if probe == "" {
		probe = "not_probed"
	}
	if status.ProbeProtocol == "" {
		fmt.Fprintf(out, "  protocol probe: %s\n", probe)
		return
	}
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
}

func printMCPStatusFooter(out io.Writer, harnesses []codingHarnessMCPStatus, native []nativeMCPEntry, attention []string) error {
	for _, status := range harnesses {
		printMCPHarnessStatus(out, status)
	}
	for _, entry := range native {
		printNativeMCPStatus(out, entry)
	}
	for _, warning := range attention {
		fmt.Fprintf(out, "attention: %s\n", warning)
	}
	_, err := fmt.Fprintln(out, "\nVrooli-managed Claude runs use the shared selection, empty by default; native client entries remain independently configured outside those run paths. Other harnesses without a verified selector retain native behavior. Credential file presence is checked locally without reading contents; provider connections, credential validity/scopes, and property access are not probed. Client inventory shows IDs and status only, never configuration values. Use `vrooli mcp help` for catalog management.")
	return err
}

func printMCPHarnessStatus(out io.Writer, status codingHarnessMCPStatus) {
	binary, support := "missing", "unsupported"
	if status.BinaryAvailable {
		binary = "available"
	}
	if status.MCPSupported {
		support = "supported"
	}
	fmt.Fprintf(out, "harness %-12s binary=%-9s mcp=%-11s per-run=%s\n", status.ID, binary, support, status.RunSelection)
}

func printNativeMCPStatus(out io.Writer, entry nativeMCPEntry) {
	state := "unknown"
	if entry.Enabled != nil {
		state = "disabled"
		if *entry.Enabled {
			state = "enabled"
		}
	}
	ownership := nativeMCPOwnership(entry)
	fmt.Fprintf(out, "%-12s %-11s %-8s native config (%s)\n", entry.ID, state, entry.Harness, ownership)
	printNativeMCPOwnershipAttention(out, entry)
	printNativeMCPSelectionAttention(out, entry)
}

func printNativeMCPSelectionAttention(out io.Writer, entry nativeMCPEntry) {
	if entry.Enabled == nil || !*entry.Enabled {
		return
	}
	if entry.CatalogMatch != nil && *entry.CatalogMatch {
		fmt.Fprintln(out, "  attention: this catalog-listed ID is enabled in native client config independently of Vrooli per-run selection")
	}
	if entry.CatalogEligible != nil && !*entry.CatalogEligible {
		fmt.Fprintln(out, "  attention: catalog selection is disabled; this does not disable the native client entry")
	}
}

func nativeMCPOwnership(entry nativeMCPEntry) string {
	if entry.Drift != nil {
		if *entry.Drift {
			return "drift from catalog"
		}
		if entry.CatalogMatch != nil && *entry.CatalogMatch {
			return "catalog match"
		}
	}
	if entry.CatalogMatch != nil {
		if *entry.CatalogMatch {
			return "catalog match; drift unknown"
		}
		return "not in shared catalog"
	}
	return "comparison unknown"
}

func printNativeMCPOwnershipAttention(out io.Writer, entry nativeMCPEntry) {
	if entry.Drift != nil && *entry.Drift {
		fmt.Fprintln(out, "  attention: reconcile native config from the shared catalog")
		return
	}
	printNativeMCPUnmanagedAttention(out, entry)
}

func printNativeMCPUnmanagedAttention(out io.Writer, entry nativeMCPEntry) {
	if entry.CatalogMatch != nil && !*entry.CatalogMatch && entry.Enabled != nil && *entry.Enabled {
		fmt.Fprintln(out, "  note: this native server is unmanaged by the shared catalog")
	} else if entry.CatalogMatch != nil && *entry.CatalogMatch && entry.Drift == nil {
		fmt.Fprintln(out, "  attention: comparison is inconclusive; inspect client config in its secure local file")
	} else if entry.CatalogMatch == nil {
		fmt.Fprintln(out, "  attention: catalog ownership is unknown; inspect client config in its secure local file")
	}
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
	server, err := parseMCPAddRequest(ctx.Stderr, args)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	for i := range catalog.Servers {
		if catalog.Servers[i].ID == server.ID {
			catalog.Servers[i] = server
			return persistMCPAddResult(ctx.Stdout, path, catalog, server, true)
		}
	}
	catalog.Servers = append(catalog.Servers, server)
	return persistMCPAddResult(ctx.Stdout, path, catalog, server, false)
}

func parseMCPAddRequest(stderr io.Writer, args []string) (mcpcatalog.Server, error) {
	fs := commandtree.NewFlagSet("vrooli mcp add")
	fs.SetOutput(stderr)
	filePath := fs.String("file", "", "JSON file containing one MCP server definition")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return mcpcatalog.Server{}, flag.ErrHelp
		}
		return mcpcatalog.Server{}, err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*filePath) == "" {
		return mcpcatalog.Server{}, clipolicy.UsageErrorf("mcp add", "usage: vrooli mcp add --file <server.json>")
	}
	file, err := os.Open(*filePath)
	if err != nil {
		return mcpcatalog.Server{}, fmt.Errorf("read server definition: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxMCPDefinitionBytes+1))
	if err != nil {
		return mcpcatalog.Server{}, fmt.Errorf("read server definition: %w", err)
	}
	if len(data) > maxMCPDefinitionBytes {
		return mcpcatalog.Server{}, fmt.Errorf("server definition exceeds %d-byte limit", maxMCPDefinitionBytes)
	}
	return mcpcatalog.DecodeServer(data)
}

func persistMCPAddResult(out io.Writer, path string, catalog mcpcatalog.Catalog, server mcpcatalog.Server, updated bool) error {
	if err := mcpcatalog.SaveOverlay(path, catalog); err != nil {
		return err
	}
	verb := "Added"
	if updated {
		verb = "Updated"
	}
	_, err := fmt.Fprintf(out, "%s MCP server %s\n", verb, server.ID)
	return err
}

func probeToolSurface(server mcpcatalog.Server, result mcpcatalog.ProbeResult) string {
	if len(server.ExpectedTools) == 0 {
		return "not_declared"
	}
	if result.ProtocolVersion == "" {
		return "not_recorded"
	}
	unexpected, missing := server.CompareInventory(result.ToolNames)
	if len(unexpected) > 0 || len(missing) > 0 {
		return "differs_from_expected"
	}
	return "matches_expected"
}
