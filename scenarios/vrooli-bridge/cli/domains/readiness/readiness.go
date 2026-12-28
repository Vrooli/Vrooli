// Package readiness exposes the host-readiness operational surface. These are
// REST exception wrappers because the underlying endpoint is an owner-only
// operational document rather than a workflow RPC; they still use cli-core's
// authenticated ScenarioApp transport and standard report renderers.
package readiness

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	nodejoin "github.com/vrooli/vrooli/packages/node-join"

	"vrooli-bridge/cli/internal/session"
)

// Register returns the `vrooli-bridge readiness` group: host readiness,
// exact machine-side join command generation, endpoint configuration, and
// scoped firewall admission.
func Register(core *cliapp.ScenarioApp, _ []byte) (cliapp.SubcommandGroup, error) {
	return cliapp.SubcommandGroup{Name: "readiness", Description: "Inspect and configure Bridge host readiness", NeedsAPI: true, Subcommands: []cliapp.Command{
		{Name: "status", Description: "Show canonical endpoint, local health, and latest candidate admission", NeedsAPI: true, DryRun: cliapp.DryRunUnsupported, RunCtx: status},
		{Name: "join-command", Description: "Print the exact copyable machine-side join command for a new node", NeedsAPI: true, DryRun: cliapp.DryRunUnsupported, Args: cliapp.ArgSchema{Flags: []cliapp.Flag{
			{Name: "os", Default: "unix", Description: "Target machine OS: unix (Linux/macOS) or windows"},
			{Name: "name", Description: "Optional node name embedded in the command"},
			{Name: "profile", Default: "production", Description: "Setup profile embedded in the command"},
			{Name: "install-base", Description: "Override the install script base URL"},
		}}, RunCtx: joinCommand},
		{Name: "configure", Description: "Persist the default advertised endpoint for future onboarding", NeedsAPI: true, DryRun: cliapp.DryRunUnsupported, Args: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "endpoint", Required: true, Description: "Absolute http(s) Bridge base URL"}, {Name: "reachability-mode", Required: true, Description: "lan, tunnel, or manual"}}}, RunCtx: configure},
		{Name: "firewall-inspect", Description: "Inspect exact UFW admission evidence through the setup-managed broker", NeedsAPI: true, DryRun: cliapp.DryRunUnsupported, Args: firewallArgs(false), RunCtx: firewallAction("inspect", false)},
		{Name: "firewall-preview", Description: "Preview the exact scoped admission before confirming a mutation", NeedsAPI: true, DryRun: cliapp.DryRunUnsupported, Args: firewallArgs(false), RunCtx: firewallAction("preview", false)},
		{Name: "firewall-verify", Description: "Verify exact UFW admission evidence through the setup-managed broker", NeedsAPI: true, DryRun: cliapp.DryRunUnsupported, Args: firewallArgs(false), RunCtx: firewallAction("verify", false)},
		{Name: "firewall-allow", Description: "Allow one candidate IP (onboarding admission, pending join, or explicit owner IP) to Bridge port 18767 after confirmation", NeedsAPI: true, DryRun: cliapp.DryRunUnsupported, Args: firewallArgs(true), RunCtx: firewallAction("allow", true)},
		{Name: "firewall-revoke", Description: "Remove the exact managed candidate admission rule after explicit confirmation", NeedsAPI: true, DryRun: cliapp.DryRunUnsupported, Args: firewallArgs(true), RunCtx: firewallAction("revoke", true)},
	}}, nil
}

func firewallArgs(mutation bool) cliapp.ArgSchema {
	flags := []cliapp.Flag{{Name: "candidate-ip", Required: true, Description: "Candidate source IP recorded by a failed onboarding admission, reported by a pending machine join, or supplied explicitly by the owner"}}
	if mutation {
		flags = append(flags, cliapp.Flag{Name: "confirm", Required: true, Description: "Required literal confirmation: true"})
	}
	return cliapp.ArgSchema{Flags: flags}
}

type readinessResponse struct {
	Status         string `json:"status"`
	Endpoint       string `json:"endpoint"`
	Port           int    `json:"port"`
	EndpointSource string `json:"endpoint_source"`
	InstallBaseURL string `json:"install_base_url"`
	Mode           string `json:"reachability_mode"`
	LocalAPI       bool   `json:"local_api"`
	LastCandidate  *struct {
		Host     string `json:"host"`
		State    string `json:"state"`
		Category string `json:"category"`
		SourceIP string `json:"source_ip"`
	} `json:"last_candidate"`
	PendingJoin *struct {
		Host     string `json:"host"`
		Endpoint string `json:"endpoint"`
		State    string `json:"state"`
		SourceIP string `json:"source_ip"`
	} `json:"pending_join"`
}

func status(ctx cliapp.RunContext) error {
	data, err := session.RESTRequest(ctx.Core(), http.MethodGet, "/readiness", url.Values{}, nil)
	if err != nil {
		return fmt.Errorf("get Bridge readiness: %w", err)
	}
	var result readinessResponse
	if err := json.Unmarshal(data, &result); err != nil {
		return fmt.Errorf("decode Bridge readiness: %w", err)
	}
	lines := []string{fmt.Sprintf("%s (source: %s; mode: %s)", result.Endpoint, result.EndpointSource, result.Mode), fmt.Sprintf("fixed API port: %d", result.Port)}
	if result.LocalAPI {
		lines = append(lines, "local API: healthy")
	} else {
		lines = append(lines, "local API: unhealthy")
	}
	triage := []cliapp.TriageGroup{}
	if result.LastCandidate != nil {
		items := []string{fmt.Sprintf("host: %s", result.LastCandidate.Host), fmt.Sprintf("state: %s", result.LastCandidate.State)}
		if result.LastCandidate.Category != "" {
			items = append(items, "category: "+result.LastCandidate.Category)
		}
		if result.LastCandidate.SourceIP != "" {
			items = append(items, "candidate source: "+result.LastCandidate.SourceIP)
		}
		triage = append(triage, cliapp.TriageGroup{Heading: "Latest candidate admission", Items: items})
	}
	if result.PendingJoin != nil {
		items := []string{fmt.Sprintf("name: %s", result.PendingJoin.Host), fmt.Sprintf("state: %s", result.PendingJoin.State)}
		if result.PendingJoin.Endpoint != "" {
			items = append(items, "endpoint: "+result.PendingJoin.Endpoint)
		}
		if result.PendingJoin.SourceIP != "" {
			items = append(items, "candidate source: "+result.PendingJoin.SourceIP)
		}
		triage = append(triage, cliapp.TriageGroup{Heading: "Pending machine join", Items: items})
	}
	next := []string{
		"Print the exact machine-side join command: `vrooli-bridge readiness join-command --os unix|windows --name <node>`.",
		"Use `vrooli-bridge readiness configure --endpoint <url> --reachability-mode <lan|tunnel|manual>` to set the default.",
	}
	if result.PendingJoin != nil && result.PendingJoin.SourceIP != "" {
		next = append(next, fmt.Sprintf("If the firewall blocks the join, run `vrooli-bridge readiness firewall-allow --candidate-ip %s --confirm true`.", result.PendingJoin.SourceIP))
	}
	return ctx.RenderOperational(cliapp.OperationalReport{Status: []string{"Bridge readiness: " + result.Status, strings.Join(lines, "\n")}, Triage: triage, NextSteps: next})
}

func joinCommand(ctx cliapp.RunContext) error {
	data, err := session.RESTRequest(ctx.Core(), http.MethodGet, "/readiness", url.Values{}, nil)
	if err != nil {
		return fmt.Errorf("get Bridge readiness: %w", err)
	}
	var result readinessResponse
	if err := json.Unmarshal(data, &result); err != nil {
		return fmt.Errorf("decode Bridge readiness: %w", err)
	}
	payload := map[string]string{
		"os":           ctx.Flag("os"),
		"name":         ctx.Flag("name"),
		"profile":      ctx.Flag("profile"),
		"install_base": ctx.Flag("install-base"),
	}
	commandData, err := session.RESTRequest(ctx.Core(), http.MethodPost, "/readiness/join-command", nil, payload)
	if err != nil {
		return fmt.Errorf("render Bridge join command: %w", err)
	}
	var rendered struct {
		OS       string `json:"os"`
		Profile  string `json:"profile"`
		Commands struct {
			Unix    string `json:"unix"`
			Windows string `json:"windows"`
		} `json:"commands"`
	}
	if err := json.Unmarshal(commandData, &rendered); err != nil {
		return fmt.Errorf("decode Bridge join command: %w", err)
	}
	command := rendered.Commands.Unix
	if strings.EqualFold(strings.TrimSpace(rendered.OS), string(nodejoin.TargetWindows)) {
		command = rendered.Commands.Windows
	}
	if strings.TrimSpace(command) == "" {
		return fmt.Errorf("Bridge returned no %s join command", strings.TrimSpace(rendered.OS))
	}
	return ctx.RenderOperational(cliapp.OperationalReport{
		Status: []string{
			"Bridge readiness: " + result.Status,
			fmt.Sprintf("%s (source: %s; mode: %s)", result.Endpoint, result.EndpointSource, result.Mode),
			fmt.Sprintf("Setup profile: %s", rendered.Profile),
			"",
			"Run this on the new machine:",
			command,
		},
		NextSteps: []string{
			"When the machine prints its request id and confirmation words, approve it: `vrooli-bridge pair list`.",
		},
	})
}

func firewallAction(action string, mutation bool) func(cliapp.RunContext) error {
	return func(ctx cliapp.RunContext) error {
		if mutation && ctx.Flag("confirm") != "true" {
			return fmt.Errorf("--confirm true is required for firewall mutation")
		}
		payload := map[string]any{"action": action, "candidate_ip": ctx.Flag("candidate-ip")}
		if mutation {
			payload["confirm"] = ctx.Flag("confirm") == "true"
		}
		data, err := session.RESTRequest(ctx.Core(), http.MethodPost, "/readiness/firewall", nil, payload)
		if err != nil {
			return fmt.Errorf("%s Bridge firewall admission: %w", action, err)
		}
		var result struct {
			Status  string `json:"status"`
			Changed bool   `json:"changed"`
			Code    string `json:"code"`
		}
		if err := json.Unmarshal(data, &result); err != nil {
			return fmt.Errorf("decode firewall result: %w", err)
		}
		return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Firewall %s: %s", action, result.Status)}, Changes: []string{fmt.Sprintf("candidate IP: %s", ctx.Flag("candidate-ip")), fmt.Sprintf("changed: %t", result.Changed)}, NextCommand: []string{"`readiness status` — refresh candidate admission evidence; retry onboarding after verified admission."}})
	}
}

func configure(ctx cliapp.RunContext) error {
	payload := map[string]string{"endpoint": ctx.Flag("endpoint"), "reachability_mode": ctx.Flag("reachability-mode")}
	if _, err := session.RESTRequest(ctx.Core(), http.MethodPut, "/readiness/endpoint", nil, payload); err != nil {
		return fmt.Errorf("configure Bridge endpoint: %w", err)
	}
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{"Bridge advertised endpoint configured."}, Changes: []string{"endpoint: " + ctx.Flag("endpoint"), "reachability mode: " + ctx.Flag("reachability-mode")}, NextCommand: []string{"`readiness status` — verify the persisted endpoint and candidate evidence"}})
}
