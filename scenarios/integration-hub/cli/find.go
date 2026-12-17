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

const findHelp = `integration-hub find [task or provider] [--ready | --verified] [--public | --account] [--json]
--ready requires current matching discovery and no adverse call evidence.
--verified also requires a recent successful call of that tool. Filters select MCP only.
Search managed connectors and local MCP tools offline.
For community listings use api-library catalog integrations <query>.`

type managedMatch struct {
	KeyPage           string `json:"key_page,omitempty"`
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
		add(managedMatch{KeyPage: c.KeyPage, ID: c.ID, Name: c.Name, Kind: "api_key", Purpose: c.Purpose, Scope: c.Scope, ProviderCheck: c.ProviderCheck != "", ProviderCheckDocs: c.ProviderCheckDocs, ProviderCheckNote: c.ProviderCheckNote})
	}
	add(managedMatch{ID: "gmail", Name: "Gmail", Kind: "oauth", Purpose: "Google OAuth account selection and mailbox binding for Vrooli Mail", ProviderCheckNote: keycatalog.GmailHealthEvidenceNote})
	return matches
}

func findCommand(args []string, out io.Writer, now func() time.Time) error {
	var terms []string
	asJSON := false
	var filter toolFilter
	for _, arg := range args {
		switch arg {
		case "--ready":
			filter.ready = true
		case "--verified":
			filter.verified = true
		case "--public":
			filter.public = true
		case "--account":
			filter.account = true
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
	if filter.public && filter.account || filter.ready && filter.verified {
		return errors.New(findHelp)
	}
	rows, problem := findTools(terms, now())
	report := findReport{Managed: findManaged(terms), Tools: rows, MCPSource: "available", ConnectionSource: "skipped"}
	if filter != (toolFilter{}) {
		report.Managed = []managedMatch{}
		report.Tools = []toolMatch{}
		for _, row := range rows {
			if filter.matches(row) {
				report.Tools = append(report.Tools, row)
			}
		}
	}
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
		if c.Kind == "api_key" {
			fmt.Fprintf(out, "    All routes · integration-hub status --provider %s\n", c.ID)
		}
		if c.KeyPage != "" {
			fmt.Fprintf(out, "    Connect · integration-hub connect %s\n", c.ID)
			fmt.Fprintf(out, "    Keys · %s · integration-hub setup %s --open\n", c.KeyPage, c.ID)
		}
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
			if tool.Login != "" {
				fmt.Fprintln(out, "    Account setup ·", tool.Login)
			}
			if tool.PublicCLI {
				fmt.Fprintf(out, "    Live schemas · integration-hub mcp tools %s\n", tool.Server)
			}
		}
		summary := toolHealthSummary(tool)
		if tool.Verified {
			summary += " · recent success"
		} else if tool.Ready {
			summary += " · ready to try"
		}
		if tool.Login != "" {
			if tool.AccountCLI {
				summary += " · account call enabled"
			} else {
				summary += " · discovery only"
			}
		}
		fmt.Fprintf(out, "    %s · %s\n      %s\n", tool.Name, summary, tool.Purpose)
		if len(tool.Prepare) > 0 {
			fmt.Fprintln(out, "      "+strings.Join(tool.Prepare, " "))
		}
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

type toolFilter struct{ ready, verified, public, account bool }

func (f toolFilter) matches(t toolMatch) bool {
	return (!f.ready || t.Ready) && (!f.verified || t.Verified) && (!f.public || t.PublicCLI) && (!f.account || t.AccountCLI)
}

func (t *toolMatch) classify() {
	if !t.Enabled || (!t.PublicCLI && !t.AccountCLI) || t.Availability == "launcher_missing" {
		return
	}
	t.Prepare = []string{"integration-hub", "mcp", "prepare", t.Server, t.Name}
	if !t.CurrentSchema || t.Protocol != "protocol_ok" || t.Surface != "matches_expected" {
		return
	}
	if t.AccountCLI && t.Auth != "account_discovered" && t.Auth != "account_call_verified" {
		return
	}
	switch t.LastCall {
	case "succeeded":
		t.Ready = true
		t.Verified = true
	case "not_called", "stale":
		t.Ready = true
	}
}
