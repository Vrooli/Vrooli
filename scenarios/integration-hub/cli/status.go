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
	Routes           *providerRoutes          `json:"provider,omitempty"`
	Schema           int                      `json:"schema_version"`
	MCPSource        string                   `json:"mcp_source"`
	ConnectionSource string                   `json:"connection_source"`
	ConnectionError  string                   `json:"connection_error_code,omitempty"`
	ConnectionNext   string                   `json:"connection_next_action,omitempty"`
	Matched          int                      `json:"matched"`
	Attention        int                      `json:"attention"`
	Managed          []managedConnectorHealth `json:"managed_connectors"`
	Servers          []serverHealth           `json:"servers"`
	Connections      []connectionHealth       `json:"connections"`
}
type managedConnectorHealth struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Scope             string `json:"scope"`
	State             string `json:"state"`
	ProviderCheck     bool   `json:"provider_check_supported"`
	ProviderCheckNote string `json:"provider_check_note,omitempty"`
	Connections       *int   `json:"connections"`
	Next              string `json:"next_action,omitempty"`
}
type serverHealth struct {
	PublicTools  int                     `json:"public_tools,omitempty"`
	Login        string                  `json:"login_command,omitempty"`
	AccountTools int                     `json:"account_tools,omitempty"`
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
	ID                string `json:"id"`
	Connector         string `json:"connector"`
	Name              string `json:"provider"`
	State             string `json:"state"`
	Freshness         string `json:"freshness"`
	CheckedAt         string `json:"storage_checked_at,omitempty"`
	Verification      string `json:"provider_check,omitempty"`
	ProviderCheckedAt string `json:"provider_checked_at,omitempty"`
	Bindings          int    `json:"bindings"`
	Next              string `json:"next_action,omitempty"`
	Attention         bool   `json:"needs_attention"`
}

func (report *healthReport) inspectMCP(path, filter, tool string, now time.Time, catalog mcpcatalog.Catalog, onlyAttention bool) error {
	report.MCPSource = "available"
	for i, entry := range catalog.Status(exec.LookPath) {
		s := catalog.Servers[i]
		if filter != "" && filter != s.ID {
			continue
		}
		row, include, partial := inspectMCPServer(path, catalog, s, entry, tool, now)
		if partial {
			report.MCPSource = "partial"
		}
		if !include {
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

func inspectMCPServer(path string, catalog mcpcatalog.Catalog, server mcpcatalog.Server, entry mcpcatalog.EntryStatus, tool string, now time.Time) (serverHealth, bool, bool) {
	status, statusErr := mcpcatalog.LoadProbeStatus(path, server, now)
	row := serverHealth{ID: server.ID, Enabled: server.Enabled, Availability: entry.Availability, Auth: entry.AuthState, State: status.State}
	if server.ReviewedPublic() {
		row.PublicTools = len(server.ExpectedTools)
	}
	if server.ReviewedAccount() {
		row.Login = "integration-hub mcp login " + server.ID
		row.AccountTools = len(server.AgentTools)
	}
	if !status.ObservedAt.IsZero() {
		row.CheckedAt = status.ObservedAt.UTC().Format(time.RFC3339)
	}
	if status.State == "protocol_ok" {
		if server.ReviewedAccount() && mcpcatalog.ProbeIsCurrent(status.ObservedAt, now) {
			row.Auth = "account_discovered"
		}
		row.ToolCount = &status.ToolCount
		row.ToolSurface = status.ToolSurface
	}
	partial := statusErr != nil
	if !server.Enabled {
		return row, tool == "", partial
	}
	calls, callsErr := catalog.ToolHealth(path, server.ID, now)
	if callsErr != nil {
		partial = true
		row.Next = "Review unreadable tool receipts"
	}
	if tool != "" && callsErr == nil {
		var found bool
		calls, found = selectToolHealth(calls, tool)
		if !found {
			return row, partial, partial
		}
	}
	if partial {
		row.Next = "Review unreadable MCP health receipts"
	}
	if row.Auth == "account_discovered" {
		for _, call := range calls {
			if call.State == "succeeded" {
				row.Auth = "account_call_verified"
				break
			}
		}
	}
	row.Calls = calls
	row.Next = reviewToolHealth(calls, tool, row.Next)
	row.Next = mcpNextAction(server, entry, status, row.Next)
	if partial {
		row.Next = "Review unreadable MCP health receipts"
	}
	return row, true, partial
}

func selectToolHealth(calls []mcpcatalog.ToolHealth, tool string) ([]mcpcatalog.ToolHealth, bool) {
	selected := make([]mcpcatalog.ToolHealth, 0, 1)
	for _, call := range calls {
		if call.Name == tool {
			selected = append(selected, call)
		}
	}
	return selected, len(selected) > 0
}

func reviewToolHealth(calls []mcpcatalog.ToolHealth, tool, next string) string {
	for _, call := range calls {
		if call.State != "succeeded" && (tool != "" || call.State != "not_called" && call.State != "stale") {
			next = "Review " + call.Name + " (" + call.State + ")"
		}
	}
	return next
}

func mcpNextAction(server mcpcatalog.Server, entry mcpcatalog.EntryStatus, status mcpcatalog.ProbeStatus, current string) string {
	if action, found := mcpAvailabilityNextAction(entry); found {
		return action
	}
	if action, found := mcpAuthenticationNextAction(server, entry, status); found {
		return action
	}
	return mcpProtocolNextAction(server, status, current)
}

func mcpAvailabilityNextAction(entry mcpcatalog.EntryStatus) (string, bool) {
	if entry.Availability == "launcher_missing" {
		return "Install the configured launcher", true
	}
	return "", false
}

func mcpAuthenticationNextAction(server mcpcatalog.Server, entry mcpcatalog.EntryStatus, status mcpcatalog.ProbeStatus) (string, bool) {
	switch entry.AuthState {
	case "credential_missing":
		if provider, mode := server.ProviderRoute(); provider != "" && (mode == "oauth" || server.ID == "gsc") {
			return "integration-hub connect " + provider + " --mcp " + server.ID, true
		}
		return "Connect credentials", true
	case "credential_permissions_insecure":
		return "Restrict credential file permissions", true
	case "not_probed", "credential_present_unverified":
		return "Verify access with the provider", true
	case "host_managed_unverified":
		if status.State == "access_denied" {
			return "Anonymous check denied (401/403). Verify access in your MCP host. " + server.Auth.NextStep, true
		}
		if status.State == "probe_failed" {
			return mcpProtocolNextAction(server, status, ""), true
		}
		// An anonymous catalog probe cannot see the OAuth session in the host.
		if status.State != "protocol_ok" && strings.TrimSpace(server.Auth.NextStep) != "" {
			return server.Auth.NextStep, true
		}
	}
	return "", false
}

func mcpProtocolNextAction(server mcpcatalog.Server, status mcpcatalog.ProbeStatus, current string) string {
	switch {
	case status.State == "access_denied":
		return "Check credentials and provider permissions"
	case status.State == "probe_failed":
		return "Review server configuration and connectivity before retrying the protocol probe"
	case status.State != "protocol_ok":
		if server.AllowPublicCalls && !server.Auth.Required {
			return "Run integration-hub mcp tools " + server.ID
		}
		return "Check the configured server in the selected MCP host"
	case status.ToolSurface == "differs_from_expected":
		return "Review changed tools"
	case len(server.ExpectedTools) > 0 && status.ToolSurface == "":
		return "Probe again to compare tools"
	default:
		return current
	}
}

func (report *healthReport) addConnections(connections []*commonv1.Connection, onlyAttention bool) {
	report.ConnectionSource = "available"
	report.Managed = managedConnectorInventory("available", connections, "")
	if onlyAttention {
		report.Managed = slices.DeleteFunc(report.Managed, func(row managedConnectorHealth) bool { return row.State != "needs_attention" })
	}
	for _, c := range connections {
		row := connectionHealthFromProto(c)
		report.Matched++
		if row.Attention {
			report.Attention++
		} else if onlyAttention {
			continue
		}
		report.Connections = append(report.Connections, row)
	}
}

func managedConnectorInventory(source string, connections []*commonv1.Connection, filter string) []managedConnectorHealth {
	rows := make([]managedConnectorHealth, 0)
	connectors := append(keycatalog.All(), keycatalog.Connector{
		ID: "gmail", Name: "Gmail", Scope: "mailbox", Purpose: "Google OAuth mailbox access",
		ProviderCheckNote: keycatalog.GmailHealthEvidenceNote,
	})
	for _, connector := range connectors {
		if filter != "" && connector.ID != filter {
			continue
		}
		row := managedConnectorHealth{ID: connector.ID, Name: connector.Name, Scope: connector.Scope, State: "unknown", ProviderCheck: connector.ProviderCheck != "", ProviderCheckNote: connector.ProviderCheckNote}
		row = populateManagedConnectorState(row, source, connections)
		rows = append(rows, row)
	}
	return rows
}

func populateManagedConnectorState(row managedConnectorHealth, source string, connections []*commonv1.Connection) managedConnectorHealth {
	if source != "available" {
		row.Next = "Check owner connection access"
		return row
	}
	row.State = "unconfigured"
	count := 0
	row.Connections = &count
	row.Next = "Create connection when needed"
	if c, ok := keycatalog.Lookup(row.ID); ok && c.KeyPage != "" {
		row.Next = "integration-hub connect " + c.ID
	}
	for _, connection := range connections {
		if connection.GetConnectorId() != row.ID {
			continue
		}
		*row.Connections++
		row = mergeManagedConnection(row, connection)
	}
	return row
}

func mergeManagedConnection(row managedConnectorHealth, connection *commonv1.Connection) managedConnectorHealth {
	state := strings.ToLower(strings.TrimPrefix(connection.GetStatus().String(), "CONNECTION_STATUS_"))
	if state != "connected" {
		row.State, row.Next = "needs_attention", connection.GetNextAction()
		return row
	}
	health := connectionHealthFromProto(connection)
	if health.Attention {
		row.State, row.Next = "needs_attention", health.Next
		return row
	}
	if row.State == "needs_attention" {
		return row
	}
	row.State, row.Next = "configured", ""
	return row
}

func connectionHealthFromProto(connection *commonv1.Connection) connectionHealth {
	row := connectionHealth{
		ID: connection.GetId(), Name: connection.GetConnectorName(), Connector: connection.GetConnectorId(),
		State:     strings.ToLower(strings.TrimPrefix(connection.GetStatus().String(), "CONNECTION_STATUS_")),
		Freshness: connection.GetFreshness(), CheckedAt: connection.GetLastVerifiedAt(),
		ProviderCheckedAt: connection.GetProviderCheckedAt(), Bindings: len(connection.GetBindings()), Next: connection.GetNextAction(),
	}
	storageStale := row.Connector != "gmail" && row.Freshness != "fresh"
	row.Attention = row.State != "connected" || storageStale
	setProviderVerification(&row, connection.GetReasonCode())
	if row.State == "connected" && row.Freshness != "fresh" && row.Connector != "gmail" {
		row.Next = "Probe stored key"
	}
	return row
}

func setProviderVerification(row *connectionHealth, reason string) {
	if _, ok := keycatalog.CheckFor(row.Connector); !ok || row.State != "connected" {
		return
	}
	row.Verification = "unchecked"
	if state, ok := strings.CutPrefix(reason, "provider_"); ok {
		row.Verification = state
	}
	if row.Verification != "accepted" {
		row.Attention = true
	}
}

func (report healthReport) render(out io.Writer, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(out).Encode(report)
	}
	fmt.Fprintf(out, "%d integrations matched · %d need attention · %d managed connector types · MCP %s · connections %s\n", report.Matched, report.Attention, len(report.Managed), report.MCPSource, report.ConnectionSource)
	if report.Routes != nil {
		report.Routes.render(out)
	}
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	if len(report.Servers) > 0 {
		renderMCPServers(w, report.Servers)
	}
	if len(report.Connections) > 0 {
		renderConnections(w, report.Connections)
	}
	if len(report.Managed) > 0 {
		renderManagedConnectors(w, report.Managed)
	}
	return w.Flush()
}

func renderManagedConnectors(w io.Writer, connectors []managedConnectorHealth) {
	fmt.Fprintln(w, "\nMANAGED CONNECTORS\tSCOPE\tSTATE\tCONNECTIONS\tPROVIDER CHECK\tLIMITATION\tNEXT ACTION")
	for _, connector := range connectors {
		check := "unsupported"
		if connector.ProviderCheck {
			check = "supported"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", connector.Name, connector.Scope, connector.State, managedConnectionCount(connector.Connections), check, connector.ProviderCheckNote, connector.Next)
	}
}

func managedConnectionCount(count *int) string {
	if count == nil {
		return "—"
	}
	return fmt.Sprint(*count)
}

func renderMCPServers(w io.Writer, servers []serverHealth) {
	fmt.Fprintln(w, "SERVER\tSELECTION\tPROTOCOL\tTOOLS\tRECENT CALLS\tCHECKED (UTC)\tAUTH\tNEXT ACTION")
	for _, row := range servers {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", row.ID, serverSelection(row.Enabled), row.State, serverToolCount(row), serverCallSummary(row.Calls), row.CheckedAt, row.Auth, row.Next)
	}
	for _, row := range servers {
		if row.Login != "" {
			fmt.Fprintf(w, "%s · %d tools approved for agent use · %s\n", row.ID, row.AccountTools, row.Login)
		}
	}
	renderToolCallDetails(w, servers)
	fmt.Fprintln(w, "Recent calls show the last CLI or shared account bridge attempt per tool within 24 hours. Filter with --connector SERVER for details.")
	fmt.Fprintln(w, "Refresh eligible public servers with integration-hub status --mcp-only --refresh-public. Protocol checks do not invoke tools.")
}

func serverSelection(enabled bool) string {
	if enabled {
		return "eligible"
	}
	return "disabled"
}

func serverToolCount(row serverHealth) string {
	if row.ToolCount == nil {
		return "—"
	}
	count := fmt.Sprint(*row.ToolCount)
	if row.PublicTools > 0 && row.PublicTools != *row.ToolCount && row.ToolSurface == "matches_expected" {
		count = fmt.Sprintf("%d of %d public", row.PublicTools, *row.ToolCount)
	}
	if row.ToolSurface == "differs_from_expected" {
		count += " (changed)"
	}
	return count
}

func serverCallSummary(calls []mcpcatalog.ToolHealth) string {
	if len(calls) == 0 {
		return "—"
	}
	successes, failures := 0, 0
	for _, call := range calls {
		switch call.State {
		case "succeeded":
			successes++
		case "failed":
			failures++
		}
	}
	if successes+failures == 0 {
		return "no recent calls"
	}
	summary := fmt.Sprintf("%d succeeded", successes)
	if failures > 0 {
		summary += fmt.Sprintf(", %d failed", failures)
	}
	return summary
}

func renderToolCallDetails(w io.Writer, servers []serverHealth) {
	details := false
	for _, row := range servers {
		if len(row.Calls) == 0 || len(servers) > 1 && row.Next == "" {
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
}

func renderConnections(w io.Writer, connections []connectionHealth) {
	fmt.Fprintln(w, "ID\tPROVIDER\tSTATE\tSTORAGE\tPROVIDER CHECK\tPROVIDER CHECKED (UTC)\tBINDINGS\tNEXT ACTION")
	for _, connection := range connections {
		fmt.Fprintf(w, "%q\t%s\t%s\t%s\t%s\t%s\t%d\t%s\n", connection.ID, connection.Name, connection.State, connection.Freshness, connection.Verification, connection.ProviderCheckedAt, connection.Bindings, connection.Next)
	}
	fmt.Fprintln(w, "Check storage with integration-hub probe --id ID. Check acceptance with integration-hub verify --connector NAME --id ID.")
}

type statusOptions struct {
	login                         bool
	filter, tool, provider        string
	local, remote, refresh, host  bool
	onlyAttention, strict, asJSON bool
}

func parseStatusOptions(args []string) (statusOptions, error) {
	var options statusOptions
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.StringVar(&options.provider, "provider", "", "group a managed provider with related MCP servers and setup routes")
	fs.StringVar(&options.filter, "connector", "", "exact connector or server id")
	fs.StringVar(&options.tool, "tool", "", "require recent direct call success for an exact public tool (requires --connector, implies --mcp-only)")
	fs.BoolVar(&options.local, "mcp-only", false, "only inspect local MCP protocol receipts")
	fs.BoolVar(&options.login, "login", false, "sign in through Web Console on swarminator to include saved connections")
	fs.BoolVar(&options.remote, "connections-only", false, "only inspect saved owner connections")
	fs.BoolVar(&options.host, "refresh-host", false, "check unchanged host-managed HTTP built-ins anonymously")
	fs.BoolVar(&options.refresh, "refresh-public", false, "contact enabled, unchanged public built-ins for MCP protocol checks")
	fs.BoolVar(&options.onlyAttention, "attention", false, "only show entries that need attention")
	fs.BoolVar(&options.strict, "check", false, "exit nonzero for attention items or no matches")
	fs.BoolVar(&options.asJSON, "json", false, "emit a versioned metadata-only report")
	if err := fs.Parse(args); err != nil {
		return statusOptions{}, err
	}
	if options.host {
		if options.provider != "" || options.tool != "" || options.remote || options.refresh {
			return statusOptions{}, errors.New("--refresh-host supports MCP status with optional --connector only")
		}
		options.local = true
	}
	if options.provider != "" {
		if options.filter != "" || options.tool != "" || options.refresh || routesFor(options.provider) == nil {
			return statusOptions{}, errors.New("use --provider with a known provider ID and without --connector, --tool or --refresh-public")
		}
		options.filter = options.provider
	}
	if options.tool != "" {
		if options.filter == "" {
			return statusOptions{}, errors.New("--tool requires --connector SERVER")
		}
		options.local = true
	}
	if options.login && (options.local || options.refresh) {
		return statusOptions{}, errors.New("--login requires owner connection status without MCP refresh")
	}
	if fs.NArg() != 0 || (options.remote && (options.local || options.refresh)) {
		return statusOptions{}, errors.New("invalid status options, see integration-hub status --help")
	}
	return options, nil
}

func statusCommand(ctx context.Context, args []string, out io.Writer, assertion string, now func() time.Time) error {
	options, err := parseStatusOptions(args)
	if err != nil {
		return err
	}
	report := healthReport{Schema: 2, MCPSource: "skipped", ConnectionSource: "skipped", Managed: []managedConnectorHealth{}, Servers: []serverHealth{}, Connections: []connectionHealth{}}
	if options.provider != "" {
		report.Routes = routesFor(options.provider)
	}
	var issues []error
	if !options.remote {
		issues = append(issues, inspectStatusMCP(ctx, &report, options, now))
	}
	if !options.local {
		issues = append(issues, inspectStatusConnections(ctx, &report, options, assertion))
	}
	if err := report.render(out, options.asJSON); err != nil {
		return err
	}
	if options.strict && (report.Matched == 0 || report.Attention > 0) {
		issues = append(issues, errors.New("integration checks require attention or matched no entries"))
	}
	return errors.Join(issues...)
}

func inspectStatusMCP(ctx context.Context, report *healthReport, options statusOptions, now func() time.Time) error {
	path, catalog, err := localMCP()
	if err != nil {
		report.MCPSource = "unavailable"
		return errors.New("MCP catalog unavailable")
	}
	if options.provider != "" {
		var issues []error
		report.MCPSource = "available"
		for _, id := range providerServers[options.provider] {
			if _, ok := catalog.Lookup(id); !ok {
				issues = append(issues, fmt.Errorf("expected MCP server %s missing", id))
				continue
			}
			issues = append(issues, report.inspectMCP(path, id, "", now(), catalog, options.onlyAttention))
		}
		if err := errors.Join(issues...); err != nil {
			report.MCPSource = "partial"
			return err
		}
		return nil
	}
	if options.host {
		err := refreshHost(ctx, path, options.filter, catalog, now, mcpcatalog.ProbeHTTP)
		return errors.Join(err, report.inspectMCP(path, options.filter, options.tool, now(), catalog, options.onlyAttention))
	}
	if shouldRefreshStatusMCP(catalog, options) {
		if err := refreshPublic(ctx, path, options.filter, catalog, now, catalog.OpenPublicTools); err != nil {
			return errors.Join(err, report.inspectMCP(path, options.filter, options.tool, now(), catalog, options.onlyAttention))
		}
	}
	return report.inspectMCP(path, options.filter, options.tool, now(), catalog, options.onlyAttention)
}

func shouldRefreshStatusMCP(catalog mcpcatalog.Catalog, options statusOptions) bool {
	if !options.refresh {
		return false
	}
	if options.tool == "" {
		return true
	}
	server, ok := catalog.PublicToolServer(options.filter)
	return ok && slices.Contains(server.ExpectedTools, options.tool)
}

func inspectStatusConnections(ctx context.Context, report *healthReport, options statusOptions, assertion string) error {
	if options.login {
		var err error
		assertion, err = statusLogin(ctx)
		if err != nil {
			report.ConnectionSource = "unavailable"
			report.Managed = managedConnectorInventory("unavailable", nil, options.filter)
			report.ConnectionError = "login_failed"
			report.ConnectionNext = err.Error()
			return err
		}
	}
	rows, err := ownerConnections(ctx, options.filter, assertion)
	if err != nil {
		report.ConnectionSource = "unavailable"
		report.Managed = managedConnectorInventory("unavailable", nil, options.filter)
		code := connect.CodeOf(err)
		next := "check Hub and owner access"
		if code == connect.CodeUnauthenticated && !options.login {
			next = statusLoginHint
		} else if code == connect.CodePermissionDenied || code == connect.CodeUnauthenticated {
			next = "use a verified owner session to inspect saved connections"
		}
		report.ConnectionError = fmt.Sprint(code)
		report.ConnectionNext = next
		return fmt.Errorf("owner connections unavailable (%s); %s", report.ConnectionError, next)
	}
	report.addConnections(rows, options.onlyAttention)
	return nil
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
