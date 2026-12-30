// Package readiness exposes the host-readiness operational surface. These are
// REST exception wrappers because the underlying endpoint is an owner-only
// operational document rather than a workflow RPC; they still use cli-core's
// authenticated ScenarioApp transport and standard report renderers.
package readiness

import (
	"crypto/ed25519"
	"encoding/base64"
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
			{Name: "profile", Default: "minimal", Description: "Setup profile embedded in the command"},
			{Name: "limit", Description: "Local access limit on the joining computer, e.g. look-only. Requires --release-version"},
			{Name: "release-version", Description: "Fixed tag of a release you verified, e.g. v1.2.3"},
			{Name: "install-base", Description: "Override the install script base URL"},
			{Name: "release-base", Description: "Override the signed release media base URL the joining machine fetches"},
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
	flags := []cliapp.Flag{
		{Name: "candidate-ip", Required: true, Description: "Candidate source IP recorded by a failed onboarding admission, reported by a pending machine join, or supplied explicitly by the owner"},
		{Name: "candidate-origin", Description: "Optional explicit candidate origin: machine (owner-supplied private LAN IPv4 on a LAN endpoint)"},
	}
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
	ReleaseBaseURL string `json:"release_base_url"`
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
		triage = append(triage, cliapp.TriageGroup{Heading: "Historic candidate admission", Items: items})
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
		next = append(next, "Confirm the joining computer's current private LAN IPv4 address, then have the owner inspect it with `vrooli-bridge readiness firewall-inspect --candidate-ip <address> --candidate-origin machine`. Inspecting does not grant access.")
	}
	report := cliapp.OperationalReport{Status: []string{"Bridge readiness: " + result.Status, strings.Join(lines, "\n")}, Triage: triage, NextSteps: next}
	if ctx.JSON() {
		return cliapp.PrintReportJSON(ctx.Stdout(), struct {
			cliapp.OperationalReport
			Host readinessResponse `json:"host"`
		}{report, result})
	}
	return ctx.RenderOperational(report)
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
	target, err := nodejoin.ParseTarget(ctx.Flag("os"))
	if err != nil {
		return err
	}
	payload := struct {
		nodejoin.Request
		OS nodejoin.Target `json:"os"`
	}{
		OS: target,
		Request: nodejoin.Request{
			NodeName: ctx.Flag("name"), Profile: ctx.Flag("profile"), InstallBaseURL: ctx.Flag("install-base"),
			Limit: ctx.Flag("limit"), ReleaseVersion: ctx.Flag("release-version"), ReleaseBaseURL: ctx.Flag("release-base"),
		},
	}
	if payload.Limit != "" || payload.ReleaseVersion != "" {
		if !nodejoin.FixedReleaseTag(payload.ReleaseVersion) {
			return fmt.Errorf("use --release-version with a verified fixed release tag before setting a local limit")
		}
	}
	commandData, err := session.RESTRequest(ctx.Core(), http.MethodPost, "/readiness/join-command", nil, payload)
	if err != nil {
		return fmt.Errorf("render Bridge join command: %w", err)
	}
	var rendered struct {
		nodejoin.Resolved
		ControlPlanePublicKey string          `json:"control_plane_public_key"`
		PrivateHTTPS          bool            `json:"private_https"`
		OS                    nodejoin.Target `json:"os"`
	}
	if err := json.Unmarshal(commandData, &rendered); err != nil {
		return fmt.Errorf("decode Bridge join command: %w", err)
	}
	if rendered.OS != target {
		return fmt.Errorf("Bridge returned a command for another operating system")
	}
	lines := []string{
		"Bridge readiness: " + result.Status,
		fmt.Sprintf("%s (source: %s; mode: %s)", result.Endpoint, result.EndpointSource, result.Mode),
		fmt.Sprintf("Setup profile: %s", rendered.Profile),
	}
	if payload.ReleaseVersion != "" {
		request := payload.Request
		request.ControlPlaneURL = result.Endpoint
		if request.InstallBaseURL == "" {
			request.InstallBaseURL = result.InstallBaseURL
		}
		if request.ReleaseBaseURL == "" {
			request.ReleaseBaseURL = rendered.ReleaseBaseURL
		}
		if result.Endpoint == "" || !rendered.Matches(request) {
			return fmt.Errorf("Bridge could not confirm the requested release, address and setup. Check readiness before trying again")
		}
		lines = append(lines, "Release: "+rendered.ReleaseVersion, "Installer: "+rendered.InstallBaseURL)
		if rendered.ReleaseBaseURL != "" {
			lines = append(lines, "Release source: "+rendered.ReleaseBaseURL)
		}
	} else {
		lines = append(lines, "No release pinned. Verify the release before using this command for a trial.")
	}
	if rendered.Limit != "" {
		lines = append(lines, "Local limit: "+rendered.Limit)
	}
	command := rendered.Command(target)
	if strings.TrimSpace(command) == "" {
		return fmt.Errorf("Bridge returned no %s join command", target)
	}
	report := cliapp.OperationalReport{
		Status: append(lines, "", "Run this on the new machine:", command),
		NextSteps: []string{
			"Use `vrooli-bridge pair list` to compare the request ID and all three words on both computers before choosing access.",
		},
	}
	if ctx.JSON() {
		// Preserve the server's public identity together with its endpoint for
		// clients that pin it before asking to join. Never infer a missing key.
		if key := rendered.ControlPlanePublicKey; key != "" {
			raw, err := base64.StdEncoding.Strict().DecodeString(key)
			if err != nil || len(raw) != ed25519.PublicKeySize || base64.StdEncoding.EncodeToString(raw) != key {
				return fmt.Errorf("Bridge returned an invalid controller identity")
			}
			if result.Endpoint == "" || result.Endpoint != rendered.ControlPlaneURL {
				return fmt.Errorf("Bridge changed addresses while preparing the connection. Check readiness again")
			}
		}
		var invitationURL string
		if rendered.PrivateHTTPS && target == nodejoin.TargetWindows && rendered.ControlPlanePublicKey != "" {
			var valid bool
			invitationURL, valid = nodejoin.PrivateInvitationURL(rendered.ControlPlaneURL)
			if !valid {
				return fmt.Errorf("Bridge returned an invalid private HTTPS address")
			}
		}
		return cliapp.PrintReportJSON(ctx.Stdout(), struct {
			cliapp.OperationalReport
			Endpoint      string `json:"control_plane_url,omitempty"`
			PublicKey     string `json:"control_plane_public_key,omitempty"`
			InvitationURL string `json:"private_invitation_url,omitempty"`
		}{report, rendered.ControlPlaneURL, rendered.ControlPlanePublicKey, invitationURL})
	}
	return ctx.RenderOperational(report)
}

type firewallResult struct {
	Status  string `json:"status"`
	Changed bool   `json:"changed"`
	Code    string `json:"code,omitempty"`
	Subject *struct {
		CandidateIP string `json:"candidate_ip"`
		Port        int    `json:"port"`
	} `json:"subject,omitempty"`
	Evidence *struct {
		Available bool `json:"available"`
		Active    bool `json:"active"`
		RuleFound bool `json:"rule_found"`
		Managed   bool `json:"managed"`
	} `json:"evidence,omitempty"`
}

func firewallAction(action string, mutation bool) func(cliapp.RunContext) error {
	return func(ctx cliapp.RunContext) error {
		if mutation && ctx.Flag("confirm") != "true" {
			return fmt.Errorf("--confirm true is required for firewall mutation")
		}
		origin := strings.TrimSpace(ctx.Flag("candidate-origin"))
		if origin != "" && origin != "machine" {
			return fmt.Errorf("unsupported --candidate-origin %q: only machine is supported", origin)
		}
		payload := map[string]any{"action": action, "candidate_ip": ctx.Flag("candidate-ip")}
		if origin != "" {
			payload["candidate_origin"] = origin
		}
		if mutation {
			payload["confirm"] = ctx.Flag("confirm") == "true"
		}
		data, err := session.RESTRequest(ctx.Core(), http.MethodPost, "/readiness/firewall", nil, payload)
		if err != nil {
			return fmt.Errorf("%s Bridge firewall admission: %w", action, err)
		}
		var result firewallResult
		if err := json.Unmarshal(data, &result); err != nil {
			return fmt.Errorf("decode firewall result: %w", err)
		}
		// "verified" answers whether the broker completed its inspection. A
		// successful inspection can still report a missing allow rule.
		lines := []string{fmt.Sprintf("Firewall %s: %s", action, result.Status)}
		if result.Code != "" {
			lines = append(lines, result.Code)
		}
		e := result.Evidence
		switch {
		case action == "preview" && result.Subject != nil:
			lines = append(lines, fmt.Sprintf("Would allow %s to TCP port %d on this computer.", result.Subject.CandidateIP, result.Subject.Port))
		case e == nil || !e.Available:
			lines = append(lines, "Firewall rule state is unknown.")
		case !e.Active:
			lines = append(lines, "UFW is inactive.")
		case !e.RuleFound:
			lines = append(lines, "No matching allow rule was found.")
		case e.Managed:
			lines = append(lines, "Matching allow rule found, managed by Bridge.")
		default:
			lines = append(lines, "Matching allow rule found outside Bridge.")
		}
		changes := []string{fmt.Sprintf("candidate IP: %s", ctx.Flag("candidate-ip")), fmt.Sprintf("changed: %t", result.Changed)}
		if origin != "" {
			changes = append(changes, "candidate origin: "+origin)
		}
		report := cliapp.MutationReport{
			Result:      lines,
			Changes:     changes,
			NextCommand: []string{"Check reachability from the other computer separately."},
		}
		if ctx.JSON() {
			// Keep the existing report fields and preserve the typed observation.
			return cliapp.PrintReportJSON(ctx.Stdout(), struct {
				cliapp.MutationReport
				Action          string         `json:"action"`
				Candidate       string         `json:"candidate_ip"`
				CandidateOrigin string         `json:"candidate_origin,omitempty"`
				Admission       firewallResult `json:"admission"`
			}{report, action, ctx.Flag("candidate-ip"), origin, result})
		}
		return ctx.RenderMutation(report)
	}
}

func configure(ctx cliapp.RunContext) error {
	payload := map[string]string{"endpoint": ctx.Flag("endpoint"), "reachability_mode": ctx.Flag("reachability-mode")}
	if _, err := session.RESTRequest(ctx.Core(), http.MethodPut, "/readiness/endpoint", nil, payload); err != nil {
		return fmt.Errorf("configure Bridge endpoint: %w", err)
	}
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{"Bridge advertised endpoint configured."}, Changes: []string{"endpoint: " + ctx.Flag("endpoint"), "reachability mode: " + ctx.Flag("reachability-mode")}, NextCommand: []string{"`readiness status` — verify the persisted endpoint and candidate evidence"}})
}
