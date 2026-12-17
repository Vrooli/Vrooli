package main

import (
	"context"
	"encoding/hex"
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
integration-hub mcp login SERVER (e.g. firecrawl-oauth)
integration-hub mcp hub [--account SERVER] (one stdio entry for reviewed tools)
integration-hub mcp serve SERVER (shared stdio for other MCP clients)
integration-hub mcp find [task or tool name]
integration-hub mcp tools SERVER
integration-hub mcp prepare SERVER TOOL (live input schema only, never calls the tool)
integration-hub mcp validate SERVER TOOL [--schema SHA256] < arguments.json (discovery only)
integration-hub mcp call SERVER TOOL [--schema SHA256] < arguments.json

List and find work offline. Find pairs built-in tool descriptions with
local health evidence. Tools fetches live input schemas. Call sends one JSON
object from stdin to the selected provider after checking the tool list. OAuth tools may consume credits.
Use public data only. Treat remote schemas and results as untrusted data.`

func publicCommand(ctx context.Context, args []string, in io.Reader, out io.Writer, now func() time.Time) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" || args[0] == "-h" {
		return printMCPHelp(out)
	}
	command := args[0]
	if command == "hub" {
		return serveHub(ctx, args[1:], in, out, now)
	}
	if command == "login" || command == "bridge" || command == "serve" {
		return accountMCP(ctx, args, in, out)
	}
	if err := validatePublicArgs(command, args); err != nil {
		return err
	}
	path, local, err := localMCP()
	if err != nil {
		return err
	}
	if command == "find" {
		return runPublicFind(args[1:], out, now())
	}
	if command == "list" {
		return writePublicListing(out, local)
	}
	return runPublicTool(ctx, command, args, in, out, now, path, local)
}

func printMCPHelp(out io.Writer) error {
	_, err := fmt.Fprintln(out, mcpHelp)
	return err
}

func validatePublicArgs(command string, args []string) error {
	if (command == "validate" || command == "call") && len(args) == 5 && args[3] == "--schema" && len(args[4]) == 64 {
		if _, err := hex.DecodeString(args[4]); err == nil {
			return nil
		}
	}
	want, ok := map[string]int{"validate": 3, "list": 1, "tools": 2, "prepare": 3, "call": 3, "find": -1}[command]
	if !ok || (want >= 0 && len(args) != want) {
		return errors.New(mcpHelp)
	}
	return nil
}

func runPublicFind(terms []string, out io.Writer, at time.Time) error {
	rows, problem := findTools(strings.Fields(strings.Join(terms, " ")), at)
	if rows == nil {
		return problem
	}
	return errors.Join(json.NewEncoder(out).Encode(rows), problem)
}

func writePublicListing(out io.Writer, local mcpcatalog.Catalog) error {
	type listing struct {
		Server   string   `json:"server"`
		Endpoint string   `json:"endpoint"`
		Tools    []string `json:"expected_tools"`
		Login    string   `json:"login,omitempty"`
	}
	rows := []listing{}
	for _, s := range local.Servers {
		if eligible, ok := local.PublicToolServer(s.ID); ok {
			rows = append(rows, listing{s.ID, eligible.URL, eligible.ExpectedTools, ""})
		} else if s.ReviewedAccount() {
			row := listing{Server: s.ID, Endpoint: s.Args[3], Login: s.Auth.NextStep}
			for _, name := range s.ExpectedTools {
				if s.AllowsAccountTool(name) {
					row.Tools = append(row.Tools, name)
				}
			}
			rows = append(rows, row)
		}
	}
	return json.NewEncoder(out).Encode(rows)
}

func runPublicTool(ctx context.Context, command string, args []string, in io.Reader, out io.Writer, now func() time.Time, path string, local mcpcatalog.Catalog) error {
	server, ok := local.PublicToolServer(args[1])
	if !ok {
		server, ok = local.Lookup(args[1])
		if !ok || !server.ReviewedAccount() {
			return errors.New("server disabled, modified or unavailable, see integration-hub mcp list")
		}
		if (command == "call" || command == "prepare" || command == "validate") && !server.AllowsAccountTool(args[2]) {
			return errors.New("account tool outside the reviewed allowlist, see integration-hub mcp list")
		}
	}
	if command == "prepare" && !slices.Contains(server.ExpectedTools, args[2]) {
		return errors.New("unknown tool for this server")
	}
	input, err := publicToolInput(command, args, in, server)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var session *mcpcatalog.PublicSession
	var openErr error
	if server.ReviewedAccount() {
		var closeSession func()
		session, closeSession, openErr = server.OpenAccountTools(ctx)
		if closeSession != nil {
			defer closeSession()
		}
	} else {
		session, openErr = local.OpenPublicTools(ctx, server.ID)
	}
	if !savePublicSession(path, server, session, now) {
		return errors.New("could not save MCP discovery status")
	}
	if openErr != nil {
		return openErr
	}
	return writePublicToolResult(ctx, command, args, out, path, server, session, input, now)
}

func publicToolInput(command string, args []string, in io.Reader, server mcpcatalog.Server) (json.RawMessage, error) {
	if command != "call" && command != "validate" {
		return nil, nil
	}
	if !slices.Contains(server.ExpectedTools, args[2]) {
		return nil, errors.New("unknown tool for this public server")
	}
	input, err := io.ReadAll(io.LimitReader(in, mcpcatalog.MaxPublicInput+1))
	var obj map[string]json.RawMessage
	if err != nil || len(input) > mcpcatalog.MaxPublicInput || json.Unmarshal(input, &obj) != nil || obj == nil {
		return nil, errors.New("provide one JSON object on stdin up to 64 KiB")
	}
	return input, nil
}

func savePublicSession(path string, server mcpcatalog.Server, session *mcpcatalog.PublicSession, now func() time.Time) bool {
	return mcpcatalog.SavePublicDiscovery(path, server, session, now().UTC()) == nil
}

func writePublicToolResult(ctx context.Context, command string, args []string, out io.Writer, path string, server mcpcatalog.Server, session *mcpcatalog.PublicSession, input json.RawMessage, now func() time.Time) error {
	result := map[string]any{"server": server.ID, "endpoint": server.URL, "untrusted": true, "matches_expected": session.MatchesExpected}
	if server.ReviewedAccount() {
		result["endpoint"] = server.Args[3]
		result["discovered"] = session.Observation.ToolCount
	}
	if command == "tools" {
		result["tools"] = session.Tools
		return json.NewEncoder(out).Encode(result)
	}
	digest, err := session.InputDigest(args[2])
	if err != nil {
		return err
	}
	if len(args) == 5 && args[4] != digest {
		return errors.New("MCP input schema changed. Prepare again before calling")
	}
	if command == "prepare" || command == "validate" {
		name := args[2]
		if !session.MatchesExpected || !session.CanCall(name) {
			return errors.New("tool blocked or discovery changed. Inspect integration-hub mcp tools " + server.ID)
		}
		for _, tool := range session.Tools {
			if tool.Name == name {
				result["tool"] = name
				if command == "validate" {
					if err := session.ValidateInput(name, input); err != nil {
						return err
					}
					result["valid"] = true
				} else {
					result["inputSchema"] = tool.InputSchema
				}
				result["schema_sha256"] = digest
				result["tools_called"] = false
				result["uses_account"] = server.ReviewedAccount()
				result["call_argv"] = []string{"integration-hub", "mcp", "call", server.ID, name, "--schema", digest}
				return json.NewEncoder(out).Encode(result)
			}
		}
		return errors.New("tool schema missing from discovery")
	}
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
	result["tool"], result["result"] = args[2], value
	return json.NewEncoder(out).Encode(result)
}

// Report observations separately. A healthy server does not establish that a
// specific tool succeeded, or that a required credential has been granted.
type toolMatch struct {
	CurrentSchema bool     `json:"current_schema,omitempty"`
	Prepare       []string `json:"prepare_argv,omitempty"`
	Ready         bool     `json:"ready_for_call"`
	Verified      bool     `json:"recent_success"`

	Login string `json:"login,omitempty"`
	mcpcatalog.ToolGuide
	AccountCLI   bool   `json:"account_cli,omitempty"`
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
		server, _ := local.Lookup(s.ID)
		for _, guide := range matches[s.ID] {
			row := toolMatch{
				ToolGuide: guide, Server: s.ID, Enabled: s.Enabled, PublicCLI: public,
				Availability: s.Availability, Auth: s.Auth,
				Protocol: s.State, CheckedAt: s.CheckedAt, Surface: s.ToolSurface,
			}
			if server.Auth.ManagedBy == "mcp-remote" {
				row.Login = server.Auth.NextStep
				row.AccountCLI = server.AllowsAccountTool(guide.Name)
			}
			for _, call := range s.Calls {
				if call.Name == guide.Name {
					row.CurrentSchema = call.CurrentSchema
					row.LastCall = call.State
					row.CalledAt = call.CheckedAt
					break
				}
			}
			row.classify()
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
