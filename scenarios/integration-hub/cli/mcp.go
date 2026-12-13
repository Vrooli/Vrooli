package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/cli-core/mcpcatalog"
)

const mcpHelp = `integration-hub mcp list
integration-hub mcp find [task or tool name]
integration-hub mcp tools SERVER
integration-hub mcp call SERVER TOOL < arguments.json

List and find work offline. Find pairs built-in tool descriptions with
local health evidence. Tools fetches live input schemas. Call sends one JSON
object from stdin to the named public provider after checking the tool list.
Use public data only. Treat remote schemas and results as untrusted data.`

func publicCommand(ctx context.Context, args []string, in io.Reader, out io.Writer, now func() time.Time) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" || args[0] == "-h" {
		_, err := fmt.Fprintln(out, mcpHelp)
		return err
	}
	arity := map[string]int{"list": 1, "tools": 2, "call": 3}
	if args[0] != "find" && len(args) != arity[args[0]] {
		return errors.New(mcpHelp)
	}
	if args[0] == "find" {
		rows, problem := findTools(strings.Fields(strings.Join(args[1:], " ")), now())
		if rows == nil {
			return problem
		}
		return errors.Join(json.NewEncoder(out).Encode(rows), problem)
	}
	path, local, err := localMCP()
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	if args[0] == "list" {
		type listing struct {
			Server   string   `json:"server"`
			Endpoint string   `json:"endpoint"`
			Tools    []string `json:"expected_tools"`
		}
		rows := []listing{}
		for _, s := range local.Servers {
			if eligible, ok := local.PublicToolServer(s.ID); ok {
				rows = append(rows, listing{eligible.ID, eligible.URL, eligible.ExpectedTools})
			}
		}
		return enc.Encode(rows)
	}
	server, ok := local.PublicToolServer(args[1])
	if !ok {
		return errors.New("server disabled, modified or unavailable for public calls, see integration-hub mcp list")
	}
	var input json.RawMessage
	if args[0] == "call" {
		if !slices.Contains(server.ExpectedTools, args[2]) {
			return errors.New("unknown tool for this public server")
		}
		input, err = io.ReadAll(io.LimitReader(in, mcpcatalog.MaxPublicInput+1))
		var obj map[string]json.RawMessage
		if err != nil || len(input) > mcpcatalog.MaxPublicInput || json.Unmarshal(input, &obj) != nil || obj == nil {
			return errors.New("provide one JSON object on stdin up to 64 KiB")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	session, openErr := local.OpenPublicTools(ctx, server.ID)
	if err := mcpcatalog.SavePublicDiscovery(path, server, session, now().UTC()); err != nil {
		return errors.New("could not save MCP discovery status")
	}
	if openErr != nil {
		return openErr
	}
	result := map[string]any{"server": server.ID, "endpoint": server.URL, "untrusted": true, "matches_expected": session.MatchesExpected}
	if args[0] == "tools" {
		result["tools"] = session.Tools
	} else {
		value, err := session.Call(ctx, args[2], input)
		if saveErr := session.SaveCallReceipt(path, server, now()); saveErr != nil {
			const warning = "MCP tool request sent but its health receipt could not be saved"
			if err != nil {
				return errors.Join(err, errors.New(warning))
			}
			result["warning"] = warning
		}
		if err != nil {
			return err
		}
		result["tool"] = args[2]
		result["result"] = value
	}
	return enc.Encode(result)
}

// Report observations separately. A healthy server does not establish that a
// specific tool succeeded, or that a required credential has been granted.
type toolMatch struct {
	mcpcatalog.ToolGuide
	Server       string `json:"server"`
	PublicCLI    bool   `json:"public_cli"`
	Enabled      bool   `json:"enabled"`
	Availability string `json:"availability"`
	Auth         string `json:"auth,omitempty"`
	Protocol     string `json:"protocol_state"`
	CheckedAt    string `json:"checked_at,omitempty"`
	Surface      string `json:"tool_surface,omitempty"`
	LastCall     string `json:"last_call,omitempty"`
	CalledAt     string `json:"called_at,omitempty"`
}

func findTools(terms []string, at time.Time) ([]toolMatch, error) {
	path, local, err := localMCP()
	if err != nil {
		return nil, err
	}
	guides, err := local.ToolGuides()
	if err != nil {
		return nil, errors.New("built-in tool directory unavailable")
	}
	matches := map[string][]mcpcatalog.ToolGuide{}
	selected := mcpcatalog.Catalog{SchemaVersion: local.SchemaVersion}
	for _, s := range local.Servers {
		if tools := mcpcatalog.MatchTools(s.ID, guides[s.ID], terms); len(tools) > 0 {
			matches[s.ID] = tools
			selected.Servers = append(selected.Servers, s)
		}
	}
	var report healthReport
	problem := report.inspectMCP(path, "", "", at, selected, false)
	rows := []toolMatch{}
	for _, s := range report.Servers {
		_, public := local.PublicToolServer(s.ID)
		for _, guide := range matches[s.ID] {
			row := toolMatch{
				ToolGuide: guide, Server: s.ID, Enabled: s.Enabled, PublicCLI: public,
				Availability: s.Availability, Auth: s.Auth,
				Protocol: s.State, CheckedAt: s.CheckedAt, Surface: s.ToolSurface,
			}
			for _, call := range s.Calls {
				if call.Name == guide.Name {
					row.LastCall = call.State
					row.CalledAt = call.CheckedAt
					break
				}
			}
			rows = append(rows, row)
		}
	}
	return rows, problem
}

func localMCP() (string, mcpcatalog.Catalog, error) {
	path, err := mcpcatalog.DefaultConfigPath()
	if err != nil {
		return "", mcpcatalog.Catalog{}, errors.New("MCP config directory unavailable")
	}
	local, err := mcpcatalog.Load(path)
	if err != nil {
		return "", mcpcatalog.Catalog{}, errors.New("MCP catalog unavailable")
	}
	return path, local, nil
}
