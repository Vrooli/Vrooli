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
	ID                string `json:"id"`
	Name              string `json:"name"`
	Kind              string `json:"kind"`
	Purpose           string `json:"purpose"`
	Scope             string `json:"scope,omitempty"`
	ProviderCheck     bool   `json:"provider_check_supported"`
	ProviderCheckDocs string `json:"provider_check_docs,omitempty"`
	ProviderCheckNote string `json:"provider_check_note,omitempty"`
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
		add(managedMatch{ID: c.ID, Name: c.Name, Kind: "api_key", Purpose: c.Purpose, Scope: c.Scope, ProviderCheck: c.ProviderCheck != "", ProviderCheckDocs: c.ProviderCheckDocs, ProviderCheckNote: c.ProviderCheckNote})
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
	renderManagedMatches(&b, r.Managed)
	fmt.Fprintf(&b, "%d matching MCP tools · local evidence %s\n", len(r.Tools), r.MCPSource)
	renderToolMatches(&b, r.Tools)
	b.WriteString("More listings · api-library catalog integrations <query>\n")
	_, err := io.WriteString(out, b.String())
	return err
}

func renderManagedMatches(out io.Writer, rows []managedMatch) {
	for _, c := range rows {
		fmt.Fprintf(out, "  %s [%s] · %s\n    integration-hub status --connections-only --connector %s\n", c.Name, c.Kind, c.Purpose, c.ID)
		renderProviderCheckHint(out, c)
	}
}

func renderProviderCheckHint(out io.Writer, c managedMatch) {
	if c.ProviderCheck {
		fmt.Fprintf(out, "    Provider check supported · integration-hub verify --connector %s --id ID\n", c.ID)
		return
	}
	if c.ProviderCheckNote != "" {
		fmt.Fprintf(out, "    Provider check unavailable · %s\n", c.ProviderCheckNote)
	}
}

func renderToolMatches(out io.Writer, rows []toolMatch) {
	lastServer := ""
	for _, tool := range rows {
		if lastServer != tool.Server {
			lastServer = tool.Server
			fmt.Fprintf(out, "  %s · integration-hub status --mcp-only --connector %s\n", tool.Server, tool.Server)
			if tool.PublicCLI {
				fmt.Fprintf(out, "    Live schemas · integration-hub mcp tools %s\n", tool.Server)
			}
		}
		fmt.Fprintf(out, "    %s · %s\n      %s\n", tool.Name, toolHealthSummary(tool), tool.Purpose)
	}
}

func toolHealthSummary(tool toolMatch) string {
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
	return state
}
