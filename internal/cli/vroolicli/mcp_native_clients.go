package vroolicli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/cli-core/mcpcatalog"
)

// grokMCPInventory uses Grok's documented local configuration listing rather
// than starting an MCP server. Only names, enabled state, and comparable fields
// are retained; commands, URLs, headers, and environment values stay in memory.
func grokMCPInventory(parent context.Context, catalog mcpcatalog.Catalog) ([]nativeMCPEntry, error) {
	path, err := exec.LookPath("grok")
	if err != nil {
		return nil, errors.New("Grok inventory unavailable: executable not found")
	}
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "mcp", "list", "--json")
	cmd.Stderr = io.Discard
	var output boundedMCPOutput
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		return nil, errors.New("Grok inventory unavailable: local `grok mcp list --json` failed")
	}
	return parseGrokMCPList(output.Bytes(), catalog)
}

func parseGrokMCPList(data []byte, catalog mcpcatalog.Catalog) ([]nativeMCPEntry, error) {
	var rows []struct {
		Name    string            `json:"name"`
		Enabled *bool             `json:"enabled"`
		Command string            `json:"command"`
		Args    []string          `json:"args"`
		Env     map[string]string `json:"env"`
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
	}
	if err := json.Unmarshal(data, &rows); err != nil || rows == nil {
		return nil, errors.New("Grok inventory unavailable: local MCP list output was invalid")
	}
	entries := make([]nativeMCPEntry, 0, len(rows))
	for _, row := range rows {
		if strings.TrimSpace(row.Name) == "" {
			return nil, errors.New("Grok inventory unavailable: local MCP list contained an empty server name")
		}
		server, managed := catalog.Lookup(row.Name)
		entry := nativeMCPEntry{Harness: "grok", ID: row.Name, Enabled: row.Enabled, CatalogMatch: boolPointer(managed)}
		if managed {
			entry.CatalogEligible = boolPointer(server.Enabled)
			if row.Command != "" && row.URL == "" && server.Transport == "stdio" {
				entry.Drift = boolPointer(row.Command != server.Command || !slices.Equal(row.Args, server.Args) || !maps.Equal(row.Env, server.Env))
			} else if row.URL != "" && row.Command == "" && server.Transport == "http" {
				entry.Drift = boolPointer(row.URL != server.URL || !maps.Equal(row.Headers, server.Headers))
			}
		}
		entries = append(entries, entry)
	}
	slices.SortFunc(entries, compareHarnessMCPEntries)
	return entries, nil
}

// antigravityMCPInventory consumes the CLI's documented local server listing.
// Its current CLI has no JSON mode; parse only the stable name/type/status
// columns and fail closed if the output shape changes.
func antigravityMCPInventory(parent context.Context, catalog mcpcatalog.Catalog) ([]nativeMCPEntry, error) {
	path, err := exec.LookPath("agy")
	if err != nil {
		return nil, errors.New("Antigravity inventory unavailable: executable not found")
	}
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "mcp", "list")
	cmd.Stderr = io.Discard
	var output boundedMCPOutput
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		return nil, errors.New("Antigravity inventory unavailable: local `agy mcp list` failed")
	}
	entries, err := parseAntigravityMCPList(output.String())
	if err != nil {
		return nil, fmt.Errorf("Antigravity inventory unavailable: %w", err)
	}
	for i := range entries {
		server, managed := catalog.Lookup(entries[i].ID)
		entries[i].CatalogMatch = boolPointer(managed)
		if managed {
			entries[i].CatalogEligible = boolPointer(server.Enabled)
		}
	}
	slices.SortFunc(entries, compareHarnessMCPEntries)
	return entries, nil
}

func parseAntigravityMCPList(output string) ([]nativeMCPEntry, error) {
	output = strings.TrimSpace(output)
	if output == "" {
		return nil, errors.New("local MCP list output was empty")
	}
	if output == "No MCP servers configured." {
		return []nativeMCPEntry{}, nil
	}
	lines := strings.Split(output, "\n")
	if !slices.Equal(strings.Fields(lines[0]), []string{"NAME", "TYPE", "STATUS", "COMMAND/URL"}) {
		return nil, errors.New("local MCP list output had an unexpected header")
	}
	entries := make([]nativeMCPEntry, 0, len(lines)-1)
	seen := map[string]bool{}
	for _, line := range lines[1:] {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			return nil, errors.New("local MCP list output had an invalid server row")
		}
		id := fields[0]
		if seen[id] {
			return nil, errors.New("local MCP list output had a duplicate server name")
		}
		seen[id] = true
		entry := nativeMCPEntry{Harness: "agy", ID: id}
		switch fields[2] {
		case "enabled":
			entry.Enabled = boolPointer(true)
		case "disabled":
			entry.Enabled = boolPointer(false)
		default:
			return nil, errors.New("local MCP list output had an unknown server status")
		}
		entries = append(entries, entry)
	}
	return entries, nil
}
