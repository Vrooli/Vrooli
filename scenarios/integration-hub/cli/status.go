package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/keycatalog"
	"github.com/vrooli/cli-core/mcpcatalog"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	commonv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
)

// Allowlist operational metadata. Catalog definitions, paths, owner claims,
// raw errors and credentials never enter the report.
type healthReport struct {
	Schema           int                `json:"schema_version"`
	MCPSource        string             `json:"mcp_source"`
	ConnectionSource string             `json:"connection_source"`
	Matched          int                `json:"matched"`
	Attention        int                `json:"attention"`
	Servers          []serverHealth     `json:"servers"`
	Connections      []connectionHealth `json:"connections"`
}
type serverHealth struct {
	ID           string                  `json:"id"`
	Enabled      bool                    `json:"enabled"`
	Availability string                  `json:"availability"`
	Auth         string                  `json:"auth,omitempty"`
	State        string                  `json:"state"`
	CheckedAt    string                  `json:"checked_at,omitempty"`
	ToolCount    *int                    `json:"tool_count,omitempty"`
	Calls        []mcpcatalog.ToolHealth `json:"tool_calls,omitempty"`
	ToolSurface  string                  `json:"tool_surface,omitempty"`
	Next         string                  `json:"next_action,omitempty"`
}
type connectionHealth struct {
	ID           string `json:"id"`
	Connector    string `json:"connector"`
	Name         string `json:"provider"`
	State        string `json:"state"`
	Freshness    string `json:"freshness"`
	CheckedAt    string `json:"storage_checked_at,omitempty"`
	Verification string `json:"provider_check,omitempty"`
	Bindings     int    `json:"bindings"`
	Next         string `json:"next_action,omitempty"`
	Attention    bool   `json:"needs_attention"`
}

func (report *healthReport) inspectMCP(path, filter, tool string, now time.Time, catalog mcpcatalog.Catalog, onlyAttention bool) error {
	report.MCPSource = "available"
	for i, entry := range catalog.Status(exec.LookPath) {
		s := catalog.Servers[i]
		if filter != "" && filter != s.ID {
			continue
		}
		status, err := mcpcatalog.LoadProbeStatus(path, s, now)
		if err != nil {
			report.MCPSource = "partial"
		}
		row := serverHealth{ID: s.ID, Enabled: s.Enabled, Availability: entry.Availability, Auth: entry.AuthState, State: status.State}
		if !status.ObservedAt.IsZero() {
			row.CheckedAt = status.ObservedAt.UTC().Format(time.RFC3339)
		}
		if status.State == "protocol_ok" {
			row.ToolCount = &status.ToolCount
			row.ToolSurface = status.ToolSurface
		}
		if s.Enabled {
			calls, err := catalog.ToolHealth(path, s.ID, now)
			if err != nil {
				report.MCPSource = "partial"
				row.Next = "Review unreadable tool receipts"
			}
			if tool != "" && err == nil {
				var selected []mcpcatalog.ToolHealth
				for _, call := range calls {
					if call.Name == tool {
						selected = append(selected, call)
					}
				}
				if len(selected) == 0 {
					continue
				}
				calls = selected
			}
			row.Calls = calls
			for _, call := range calls {
				if call.State != "succeeded" && (tool != "" || call.State != "not_called" && call.State != "stale") {
					row.Next = "Review " + call.Name + " (" + call.State + ")"
				}
			}
			switch {
			case entry.Availability == "launcher_missing":
				row.Next = "Install the configured launcher"
			case entry.AuthState == "credential_missing":
				row.Next = "Connect credentials"
			case entry.AuthState == "credential_permissions_insecure":
				row.Next = "Restrict credential file permissions"
			case entry.AuthState == "not_probed" || entry.AuthState == "credential_present_unverified":
				row.Next = "Verify access with the provider"
			case status.State != "protocol_ok":
				row.Next = "Run vrooli mcp probe " + s.ID
			case status.ToolSurface == "differs_from_expected":
				row.Next = "Review changed tools"
			case len(s.ExpectedTools) > 0 && status.ToolSurface == "":
				row.Next = "Probe again to compare tools"
			}
		}
		if tool != "" && !s.Enabled {
			continue
		}
		report.Matched++
		if row.Next != "" {
			report.Attention++
		} else if onlyAttention {
			continue
		}
		report.Servers = append(report.Servers, row)
	}
	if report.MCPSource == "partial" {
		return errors.New("one or more MCP receipts could not be read")
	}
	return nil
}

func (report *healthReport) addConnections(connections []*commonv1.Connection, onlyAttention bool) {
	report.ConnectionSource = "available"
	for _, c := range connections {
		row := connectionHealth{
			ID: c.GetId(), Name: c.GetConnectorName(), Connector: c.GetConnectorId(),
			State:     strings.ToLower(strings.TrimPrefix(c.GetStatus().String(), "CONNECTION_STATUS_")),
			Freshness: c.GetFreshness(), CheckedAt: c.GetLastVerifiedAt(), Bindings: len(c.GetBindings()), Next: c.GetNextAction(),
		}
		row.Attention = row.State != "connected" || row.Freshness != "fresh"
		if _, ok := keycatalog.CheckFor(row.Connector); ok && row.State == "connected" {
			row.Verification = "unchecked"
			if state, ok := strings.CutPrefix(c.GetReasonCode(), "provider_"); ok {
				row.Verification = state
			}
			if row.Verification != "accepted" {
				row.Attention = true
			}
		}
		if row.State == "connected" && row.Freshness != "fresh" && row.Connector != "gmail" {
			row.Next = "Probe stored key"
		}
		report.Matched++
		if row.Attention {
			report.Attention++
		} else if onlyAttention {
			continue
		}
		report.Connections = append(report.Connections, row)
	}
}

func (report healthReport) render(out io.Writer, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(out).Encode(report)
	}
	fmt.Fprintf(out, "%d integrations matched · %d need attention · MCP %s · connections %s\n", report.Matched, report.Attention, report.MCPSource, report.ConnectionSource)
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	if len(report.Servers) > 0 {
		fmt.Fprintln(w, "SERVER\tSELECTION\tPROTOCOL\tTOOLS\tRECENT CALLS\tCHECKED (UTC)\tAUTH\tNEXT ACTION")
		for _, row := range report.Servers {
			tools, selection := "—", "disabled"
			if row.Enabled {
				selection = "eligible"
			}
			if row.ToolCount != nil {
				tools = fmt.Sprint(*row.ToolCount)
				if row.ToolSurface == "differs_from_expected" {
					tools += " (changed)"
				}
			}
			summary := "—"
			if len(row.Calls) > 0 {
				successes, failures := 0, 0
				for _, call := range row.Calls {
					switch call.State {
					case "succeeded":
						successes++
					case "failed":
						failures++
					}
				}
				summary = fmt.Sprintf("%d/%d succeeded", successes, len(row.Calls))
				if failures > 0 {
					summary += fmt.Sprintf(", %d failed", failures)
				}
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", row.ID, selection, row.State, tools, summary, row.CheckedAt, row.Auth, row.Next)
		}
		details := false
		for _, row := range report.Servers {
			if len(row.Calls) == 0 || len(report.Servers) > 1 && row.Next == "" {
				continue
			}
			if !details {
				fmt.Fprintln(w, "\nSERVER\tTOOL\tCALL STATUS\tCALLED (UTC)")
				details = true
			}
			for _, call := range row.Calls {
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", row.ID, call.Name, call.State, call.CheckedAt)
			}
		}
		fmt.Fprintln(w, "Recent calls show the last direct CLI attempt per tool within 24 hours. Filter with --connector SERVER for details.")
		fmt.Fprintln(w, "Refresh eligible public servers with integration-hub status --mcp-only --refresh-public. Protocol checks do not invoke tools.")
	}
	if len(report.Connections) > 0 {
		fmt.Fprintln(w, "ID\tPROVIDER\tSTATE\tFRESHNESS\tBINDINGS\tPROVIDER CHECK\tNEXT ACTION")
		for _, c := range report.Connections {
			fmt.Fprintf(w, "%q\t%s\t%s\t%s\t%d\t%s\t%s\n", c.ID, c.Name, c.State, c.Freshness, c.Bindings, c.Verification, c.Next)
		}
		fmt.Fprintln(w, "Check storage with integration-hub probe --id ID. Check acceptance with integration-hub verify --connector NAME --id ID.")
	}
	return w.Flush()
}

func statusCommand(ctx context.Context, args []string, out io.Writer, assertion string, now func() time.Time) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	filter := fs.String("connector", "", "exact connector or server id")
	tool := fs.String("tool", "", "require recent direct call success for an exact public tool (requires --connector, implies --mcp-only)")
	local := fs.Bool("mcp-only", false, "only inspect local MCP protocol receipts")
	remote := fs.Bool("connections-only", false, "only inspect saved owner connections")
	refresh := fs.Bool("refresh-public", false, "contact enabled, unchanged public built-ins for MCP protocol checks")
	only := fs.Bool("attention", false, "only show entries that need attention")
	strict := fs.Bool("check", false, "exit nonzero for attention items or no matches")
	asJSON := fs.Bool("json", false, "emit a versioned metadata-only report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tool != "" {
		if *filter == "" {
			return errors.New("--tool requires --connector SERVER")
		}
		*local = true
	}
	if fs.NArg() != 0 || (*remote && (*local || *refresh)) {
		return errors.New("invalid status options, see integration-hub status --help")
	}
	report := healthReport{Schema: 1, MCPSource: "skipped", ConnectionSource: "skipped", Servers: []serverHealth{}, Connections: []connectionHealth{}}
	var issues []error
	if !*remote {
		path, catalog, err := localMCP()
		if err != nil {
			report.MCPSource = "unavailable"
			issues = append(issues, errors.New("MCP catalog unavailable"))
		} else {
			refreshTarget := *refresh
			if refreshTarget && *tool != "" {
				server, ok := catalog.PublicToolServer(*filter)
				refreshTarget = ok && slices.Contains(server.ExpectedTools, *tool)
			}
			if refreshTarget {
				if err := refreshPublic(ctx, path, *filter, catalog, now, catalog.OpenPublicTools); err != nil {
					issues = append(issues, err)
				}
			}
			issues = append(issues, report.inspectMCP(path, *filter, *tool, now(), catalog, *only))
		}
	}
	if !*local {
		rows, err := ownerConnections(ctx, *filter, assertion)
		if err != nil {
			report.ConnectionSource = "unavailable"
			issues = append(issues, fmt.Errorf("owner connections unavailable (%s), check Hub and owner access", connect.CodeOf(err)))
		} else {
			report.addConnections(rows, *only)
		}
	}
	if err := report.render(out, *asJSON); err != nil {
		return err
	}
	if *strict && (report.Matched == 0 || report.Attention > 0) {
		issues = append(issues, errors.New("integration checks require attention or matched no entries"))
	}
	return errors.Join(issues...)
}

func ownerConnections(ctx context.Context, filter, assertion string) ([]*commonv1.Connection, error) {
	base, transport, err := hubTransport(ctx)
	if err != nil {
		return nil, err
	}
	client := commonv1connect.NewConnectionServiceClient(transport, base)
	req := connect.NewRequest(&commonv1.ListConnectionsRequest{ConnectorId: filter})
	withAccessAssertion(req, assertion)
	resp, err := client.ListConnections(ctx, req)
	if err != nil {
		return nil, err
	}
	return resp.Msg.GetConnections(), nil
}
