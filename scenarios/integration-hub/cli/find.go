package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/vrooli/cli-core/keycatalog"
)

const findHelp = `integration-hub find [task or provider] [--json]
Search managed connectors and local MCP tools offline.
For community listings use api-library catalog integrations <query>.`

type managedMatch struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Purpose       string `json:"purpose"`
	Scope         string `json:"scope,omitempty"`
	ProviderCheck bool   `json:"provider_check_supported"`
}

type findReport struct {
	Managed          []managedMatch `json:"connectors"`
	Tools            []toolMatch    `json:"tools"`
	MCPSource        string         `json:"mcp_source"`
	ConnectionSource string         `json:"connection_source"`
}

func findManaged(terms []string) []managedMatch {
	matches := []managedMatch{}
	add := func(m managedMatch) {
		text := strings.ToLower(strings.Join([]string{m.ID, m.Name, m.Kind, m.Purpose, m.Scope}, " "))
		for _, term := range terms {
			if !strings.Contains(text, strings.ToLower(term)) {
				return
			}
		}
		matches = append(matches, m)
	}
	for _, c := range keycatalog.All() {
		add(managedMatch{ID: c.ID, Name: c.Name, Kind: "api_key", Purpose: c.Purpose, Scope: c.Scope, ProviderCheck: c.ProviderCheck != ""})
	}
	add(managedMatch{ID: "gmail", Name: "Gmail", Kind: "oauth", Purpose: "Google OAuth account selection and mailbox binding for Vrooli Mail"})
	return matches
}

func findCommand(args []string, out io.Writer, now func() time.Time) error {
	var terms []string
	asJSON := false
	for _, arg := range args {
		switch arg {
		case "--json":
			asJSON = true
		case "--help", "-h":
			_, err := fmt.Fprintln(out, findHelp)
			return err
		default:
			if strings.HasPrefix(arg, "-") {
				return errors.New(findHelp)
			}
			terms = append(terms, strings.Fields(arg)...)
		}
	}
	rows, problem := findTools(terms, now())
	report := findReport{Managed: findManaged(terms), Tools: rows, MCPSource: "available", ConnectionSource: "skipped"}
	if problem != nil {
		report.MCPSource = "partial"
		if rows == nil {
			report.MCPSource = "unavailable"
			report.Tools = []toolMatch{}
		}
	}
	if asJSON {
		return errors.Join(json.NewEncoder(out).Encode(report), problem)
	}
	return errors.Join(report.render(out), problem)
}

func (r findReport) render(out io.Writer) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%d managed connectors · account status unchecked\n", len(r.Managed))
	for _, c := range r.Managed {
		fmt.Fprintf(&b, "  %s [%s] · %s\n    integration-hub status --connections-only --connector %s\n", c.Name, c.Kind, c.Purpose, c.ID)
	}
	fmt.Fprintf(&b, "%d matching MCP tools · local evidence %s\n", len(r.Tools), r.MCPSource)
	lastServer := ""
	for _, tool := range r.Tools {
		if lastServer != tool.Server {
			lastServer = tool.Server
			fmt.Fprintf(&b, "  %s · integration-hub status --mcp-only --connector %s\n", tool.Server, tool.Server)
			if tool.PublicCLI {
				fmt.Fprintf(&b, "    Live schemas · integration-hub mcp tools %s\n", tool.Server)
			}
		}
		state := tool.Protocol
		if !tool.Enabled {
			state = "disabled"
		}
		if tool.Availability == "launcher_missing" {
			state += " · launcher missing"
		}
		if tool.Auth != "" {
			state += " · " + tool.Auth
		}
		if tool.Surface != "" {
			state += " · " + tool.Surface
		}
		if tool.LastCall != "" {
			state += " · call " + tool.LastCall
		}
		fmt.Fprintf(&b, "    %s · %s\n      %s\n", tool.Name, state, tool.Purpose)
	}
	b.WriteString("More listings · api-library catalog integrations <query>\n")
	_, err := io.WriteString(out, b.String())
	return err
}
