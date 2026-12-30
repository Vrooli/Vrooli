// Package readiness exposes owner-visible Bridge host readiness. It is a REST
// exception because it is an operational inspection document, not a workflow
// mutation; onboarding remains the typed RPC owner of durable admission events.
package readiness

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"

	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/database"
	"vrooli-bridge/internal/hostbroker"
	"vrooli-bridge/internal/module"
	"vrooli-bridge/internal/onboard"
	internalreadiness "vrooli-bridge/internal/readiness"
	"vrooli-bridge/internal/releasebootstrap"

	"github.com/gorilla/mux"
	nodejoin "github.com/vrooli/vrooli/packages/node-join"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

const fixedAPIPort = 18767

// installScriptBaseURL derives the machine-side join command base from the same
// override the installers use, so Bridge never advertises the canonical
// repository for a fork. When the control plane serves its own release over
// HTTPS, the bootstrap scripts travel with it; a cleartext control-plane origin
// keeps the version-agnostic wrapper on the default base until the operator opts
// into full self-serving.
func installScriptBaseURL(endpoint string) string {
	if base := releaseSourceBaseURL(endpoint); strings.HasPrefix(base, "https://") {
		return base + "/install"
	}
	repository := strings.TrimSpace(os.Getenv("VROOLI_GITHUB_REPOSITORY"))
	if repository == "" {
		return nodejoin.DefaultInstallBaseURL
	}
	return "https://raw.githubusercontent.com/" + repository + "/main/install"
}

// releaseSourceBaseURL is the address the joining machine fetches the signed
// release media from (manifest, signature, binaries). Priority:
//  1. an explicit VROOLI_RELEASE_BASE_URL override (validated when rendered), or
//  2. the control plane's own public release edge when an absolute local media
//     folder and release version are configured.
//
// A self-hosted or working-tree controller therefore serves its own release and
// a machine can connect without a foreign GitHub release.
func releaseSourceBaseURL(endpoint string) string {
	if raw := strings.TrimSpace(os.Getenv("VROOLI_RELEASE_BASE_URL")); raw != "" {
		normalized, err := nodejoin.NormalizeControlPlaneURL(raw)
		if err != nil {
			return ""
		}
		return normalized
	}
	return releasebootstrap.ReleaseBase(endpoint)
}

type report struct {
	Status         string                  `json:"status"`
	Endpoint       string                  `json:"endpoint"`
	Port           int                     `json:"port"`
	EndpointSource string                  `json:"endpoint_source"`
	InstallBaseURL string                  `json:"install_base_url"`
	ReleaseBaseURL string                  `json:"release_base_url,omitempty"`
	Mode           string                  `json:"reachability_mode"`
	LocalAPI       bool                    `json:"local_api"`
	Checks         checks                  `json:"checks"`
	LastCandidate  *candidate              `json:"last_candidate,omitempty"`
	PendingJoin    *candidate              `json:"pending_join,omitempty"`
	Firewall       *firewall               `json:"firewall,omitempty"`
	Profiles       []setupcontract.Profile `json:"profiles,omitempty"`
}
type checks struct {
	Listener bool `json:"listener"`
	API      bool `json:"api"`
	Auth     bool `json:"auth"`
	Storage  bool `json:"storage"`
	Keys     bool `json:"keys"`
}
type candidate struct {
	Host     string `json:"host"`
	Endpoint string `json:"endpoint"`
	Mode     string `json:"mode"`
	State    string `json:"state"`
	Category string `json:"category,omitempty"`
	SourceIP string `json:"source_ip,omitempty"`
}
type firewall struct {
	Managed         *bool  `json:"managed,omitempty"`
	Available       bool   `json:"available"`
	Inspectable     bool   `json:"inspectable"`
	Active          bool   `json:"active"`
	RuleFound       bool   `json:"rule_found"`
	Privileged      bool   `json:"privileged"`
	BrokerAvailable bool   `json:"broker_available"`
	BrokerStatus    string `json:"broker_status,omitempty"`
	CandidateIP     string `json:"candidate_ip,omitempty"`
}

type firewallReceipt struct {
	hostbroker.Result
	Subject hostbroker.Subject `json:"subject"`
}

type joinCommandResponse struct {
	nodejoin.Resolved
	OS                    string `json:"os,omitempty"`
	ControlPlanePublicKey string `json:"control_plane_public_key,omitempty"`
	PrivateHTTPS          bool   `json:"private_https,omitempty"`
}

// PendingJoinCandidate is the narrow view of the latest pending machine-initiated
// pairing request needed for readiness and owner-confirmed firewall admission.
type PendingJoinCandidate struct {
	Name     string
	Endpoint string
	State    string
}

// PendingJoinSource supplies the latest pending machine join request. The
// control plane wires it over the pairing domain; readiness treats it as
// candidate evidence only, never as authority to open a rule without the owner.
type PendingJoinSource interface {
	PendingJoinCandidate(context.Context) (PendingJoinCandidate, bool, error)
}

// Dependencies are the optional readiness integrations. They are explicit
// fields instead of a variadic bag so wiring mistakes fail at compile time.
type Dependencies struct {
	Inspector    onboard.FirewallInspector
	Broker       hostbroker.Client
	PendingJoins PendingJoinSource
	// ControlPlanePublicKey is the long-lived controller identity a receiving
	// computer pins before approval. It is public, never credential material.
	ControlPlanePublicKey string
	// PrivateHTTPS is set only when this Bridge serves the paired TLS listener.
	PrivateHTTPS bool
}

// Module mounts a small owner-only readiness card data source. It reports the
// canonical default endpoint and the last durable candidate admission result;
// it never pretends local health proves remote reachability.
func Module(pinger database.Pinger, onboardSvc onboard.Service, endpoints *internalreadiness.Store, keyReady bool, deps Dependencies) module.Module {
	inspector := deps.Inspector
	broker := deps.Broker
	pendingJoins := deps.PendingJoins
	h := func(w http.ResponseWriter, r *http.Request) {
		if _, err := auth.RequireOwner(r.Context()); err != nil {
			http.Error(w, "owner authentication required", http.StatusUnauthorized)
			return
		}
		selected, err := endpoints.Resolve(r.Context())
		if err != nil {
			http.Error(w, "read bridge endpoint configuration: "+err.Error(), http.StatusServiceUnavailable)
			return
		}
		// Reaching this owner-gated handler proves the live HTTP listener and
		// authenticator boundary. Database Ping is the storage/API dependency
		// check; the key readiness bit is set only after cpkeys.LoadOrCreate
		// completed during process boot.
		report := report{Endpoint: strings.TrimSpace(selected.URL), Port: fixedAPIPort, EndpointSource: selected.Source, InstallBaseURL: installScriptBaseURL(selected.URL), ReleaseBaseURL: releaseSourceBaseURL(selected.URL), Mode: selected.Mode, Checks: checks{Listener: true, Auth: true, Keys: keyReady}, Profiles: setupcontract.All()}
		if err := pinger.PingContext(r.Context()); err == nil {
			report.LocalAPI = true
			report.Checks.API = true
			report.Checks.Storage = true
		}
		ops, err := onboardSvc.ListOps(r.Context(), onboard.ListFilter{Limit: 1})
		if err == nil && len(ops) == 1 {
			op := ops[0]
			report.LastCandidate = &candidate{Host: op.Host, Endpoint: op.ControlPlaneURL, Mode: op.ReachabilityMode, State: op.State.String(), Category: string(op.FailureReason)}
			if _, events, getErr := onboardSvc.GetOp(r.Context(), op.ID); getErr == nil {
				for _, event := range events {
					if event.StepID != onboard.StepAdmission {
						continue
					}
					if ip := admissionSourceIP(event.Detail); ip != "" {
						report.LastCandidate.SourceIP = ip
					}
				}
			}
			if report.LastCandidate.Category == string(onboard.FailureControlPlaneUnreachable) {
				report.LastCandidate.SourceIP = remediationCandidateIP(report.LastCandidate.Host, report.LastCandidate.SourceIP, report.LastCandidate.Endpoint)
			}
		}
		if pendingJoins != nil {
			if join, ok, joinErr := pendingJoins.PendingJoinCandidate(r.Context()); joinErr == nil && ok {
				ip := candidateIPFromEndpoint(join.Endpoint)
				report.PendingJoin = &candidate{Host: strings.TrimSpace(join.Name), Endpoint: strings.TrimSpace(join.Endpoint), Mode: report.Mode, State: join.State, Category: "pairing_request", SourceIP: ip}
			}
		}
		// Select firewall evidence before one inspection. A pending machine join
		// takes precedence over historical SSH admission evidence, and a pending
		// join without a usable address does not fall back to stale SSH history.
		inspectIP := ""
		if report.PendingJoin != nil {
			inspectIP = report.PendingJoin.SourceIP
		} else if report.LastCandidate != nil &&
			report.LastCandidate.Category == string(onboard.FailureControlPlaneUnreachable) &&
			report.LastCandidate.SourceIP != "" {
			inspectIP = report.LastCandidate.SourceIP
		}
		if inspectIP != "" {
			if broker != nil {
				result, brokerErr := broker.Call(r.Context(), hostbroker.AdmissionRequest("bridge.ufw.inspect", brokerRequestID("inspect"), inspectIP))
				if brokerErr == nil {
					report.Firewall = &firewall{Available: result.Evidence.Available, Inspectable: true, Active: result.Evidence.Active, RuleFound: result.Evidence.RuleFound, Privileged: true, BrokerAvailable: true, BrokerStatus: result.Status, CandidateIP: inspectIP, Managed: &result.Evidence.Managed}
				} else {
					report.Firewall = &firewall{BrokerStatus: "unavailable", CandidateIP: inspectIP}
				}
			} else if inspector != nil {
				observed := inspector.InspectUFW(r.Context(), inspectIP, fixedAPIPort)
				report.Firewall = &firewall{Available: observed.Available, Inspectable: observed.Inspectable, Active: observed.Active, RuleFound: observed.RuleFound, Privileged: observed.Privileged, CandidateIP: inspectIP}
			}
		}
		if report.Firewall == nil {
			if broker != nil {
				report.Firewall = &firewall{BrokerAvailable: true}
			} else if inspector != nil {
				observed := inspector.InspectUFW(r.Context(), "", fixedAPIPort)
				report.Firewall = &firewall{Available: observed.Available, Inspectable: observed.Inspectable, Active: observed.Active, Privileged: observed.Privileged}
			}
		}
		if report.PendingJoin == nil && report.LastCandidate != nil && report.LastCandidate.Category == string(onboard.FailureControlPlaneUnreachable) && report.LastCandidate.State == onboard.StateFailed.String() {
			report.Status = "candidate_blocked"
		} else if report.LocalAPI && report.Endpoint != "" {
			report.Status = "ready"
		} else {
			report.Status = "not_ready"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(report)
	}
	firewallAction := func(w http.ResponseWriter, r *http.Request) {
		if _, err := auth.RequireOwner(r.Context()); err != nil {
			http.Error(w, "owner authentication required", http.StatusUnauthorized)
			return
		}
		if broker == nil {
			http.Error(w, "privilege broker unavailable; re-run sudo vrooli setup", http.StatusServiceUnavailable)
			return
		}
		var body struct {
			Action          string `json:"action"`
			Confirm         bool   `json:"confirm"`
			CandidateIP     string `json:"candidate_ip"`
			CandidateOrigin string `json:"candidate_origin"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "decode firewall action: "+err.Error(), http.StatusBadRequest)
			return
		}
		action := strings.TrimSpace(body.Action)
		if action != "preview" && action != "inspect" && action != "verify" && action != "allow" && action != "revoke" {
			http.Error(w, "unsupported firewall action", http.StatusBadRequest)
			return
		}
		if (action == "allow" || action == "revoke") && !body.Confirm {
			http.Error(w, "confirmation is required for firewall mutation", http.StatusBadRequest)
			return
		}
		origin := strings.TrimSpace(body.CandidateOrigin)
		if origin != "" && origin != "machine" {
			http.Error(w, "unsupported candidate_origin", http.StatusBadRequest)
			return
		}
		requested := strings.TrimSpace(body.CandidateIP)
		selectedIP := ""
		recordedIP := ""
		if origin == "machine" {
			// Explicit owner-directed LAN join from the machine help may name
			// its own address. It is accepted only in current LAN mode with a
			// canonical private IPv4 that is not the controller endpoint, and it
			// intentionally ignores unrelated stale SSH admission history.
			ip, ipErr := normalizePrivateLANCandidateIP(requested)
			if ipErr != nil {
				http.Error(w, ipErr.Error(), http.StatusBadRequest)
				return
			}
			selected, resolveErr := endpoints.Resolve(r.Context())
			if resolveErr != nil {
				http.Error(w, "read bridge endpoint configuration: "+resolveErr.Error(), http.StatusServiceUnavailable)
				return
			}
			if selected.Mode != string(onboard.ReachabilityLAN) {
				http.Error(w, "candidate_origin machine requires current LAN reachability mode", http.StatusConflict)
				return
			}
			if sameEndpointIP(net.ParseIP(ip), selected.URL) {
				http.Error(w, "candidate_ip must not be the controller's own endpoint", http.StatusBadRequest)
				return
			}
			selectedIP = ip
		} else {
			ops, opsErr := onboardSvc.ListOps(r.Context(), onboard.ListFilter{Limit: 1})
			if opsErr == nil && len(ops) == 1 && ops[0].FailureReason == onboard.FailureControlPlaneUnreachable && ops[0].State == onboard.StateFailed {
				_, events, getErr := onboardSvc.GetOp(r.Context(), ops[0].ID)
				if getErr != nil {
					http.Error(w, "read candidate admission evidence: "+getErr.Error(), http.StatusServiceUnavailable)
					return
				}
				observed := ""
				for _, event := range events {
					if event.StepID == onboard.StepAdmission {
						observed = admissionSourceIP(event.Detail)
					}
				}
				recordedIP = remediationCandidateIP(ops[0].Host, observed, ops[0].ControlPlaneURL)
			}
			if recordedIP != "" {
				if requested != "" && requested != recordedIP {
					http.Error(w, "candidate_ip does not match the latest failed candidate admission", http.StatusBadRequest)
					return
				}
				selectedIP = recordedIP
			} else if requested != "" {
				// A machine-initiated join has no SSH admission record to derive the
				// source IP from. The authenticated owner may supply it explicitly;
				// the broker policy still restricts the mutation to one unicast host on
				// the fixed Bridge port and requires confirmation above.
				selectedIP = requested
			} else if pendingJoins != nil {
				if join, ok, joinErr := pendingJoins.PendingJoinCandidate(r.Context()); joinErr == nil && ok {
					selectedIP = candidateIPFromEndpoint(join.Endpoint)
				}
			}
		}
		if selectedIP == "" {
			http.Error(w, "no candidate IP is available; complete a candidate admission or supply candidate_ip for the joining machine", http.StatusConflict)
			return
		}
		ip, ipErr := normalizeFirewallCandidateIP(selectedIP)
		if ipErr != nil {
			http.Error(w, ipErr.Error(), http.StatusBadRequest)
			return
		}
		// The preview and all receipts name the exact broker subject. A client
		// editing a second address must never apply these observations to it.
		request := hostbroker.AdmissionRequest("bridge.ufw."+action, brokerRequestID(action), ip)
		reply := firewallReceipt{Subject: request.Subject}
		if action == "preview" {
			reply.Action = "bridge.ufw.allow"
			reply.Status = "preview"
		} else {
			result, err := broker.Call(r.Context(), request)
			if err != nil {
				http.Error(w, "Could not verify network access. Check the address again before making changes.", http.StatusServiceUnavailable)
				return
			}
			reply.Result = result
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(reply)
	}
	joinCommand := func(w http.ResponseWriter, r *http.Request) {
		if _, err := auth.RequireOwner(r.Context()); err != nil {
			http.Error(w, "owner authentication required", http.StatusUnauthorized)
			return
		}
		var body struct {
			nodejoin.Request
			OS string `json:"os"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "decode join command request: "+err.Error(), http.StatusBadRequest)
			return
		}
		endpoint := strings.TrimSpace(body.ControlPlaneURL)
		overridden := endpoint != ""
		if !overridden {
			selected, err := endpoints.Resolve(r.Context())
			if err != nil {
				http.Error(w, "read bridge endpoint configuration: "+err.Error(), http.StatusServiceUnavailable)
				return
			}
			endpoint = strings.TrimSpace(selected.URL)
		}
		if endpoint == "" {
			http.Error(w, "Bridge has no advertised endpoint yet; run `vrooli-bridge readiness configure --endpoint <url> --reachability-mode <lan|tunnel|manual>` first", http.StatusConflict)
			return
		}
		target, err := nodejoin.ParseTarget(body.OS)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		body.ControlPlaneURL = endpoint
		if strings.TrimSpace(body.InstallBaseURL) == "" {
			body.InstallBaseURL = installScriptBaseURL(endpoint)
		}
		if strings.TrimSpace(body.ReleaseBaseURL) == "" {
			body.ReleaseBaseURL = releaseSourceBaseURL(endpoint)
		}
		resolved, err := nodejoin.Resolve(body.Request)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		response := joinCommandResponse{Resolved: resolved, ControlPlanePublicKey: deps.ControlPlanePublicKey}
		// Only the controller-selected address can carry a listener guarantee.
		// Legacy bootstrap commands remain independent of typed invitations.
		if target == nodejoin.TargetWindows && deps.PrivateHTTPS && deps.ControlPlanePublicKey != "" && !overridden {
			_, response.PrivateHTTPS = nodejoin.PrivateInvitationURL(resolved.ControlPlaneURL)
		}
		if strings.TrimSpace(body.OS) != "" {
			response.OS = string(target)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}
	configure := func(w http.ResponseWriter, r *http.Request) {
		if _, err := auth.RequireOwner(r.Context()); err != nil {
			http.Error(w, "owner authentication required", http.StatusUnauthorized)
			return
		}
		var body struct {
			Endpoint string `json:"endpoint"`
			Mode     string `json:"reachability_mode"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "decode endpoint configuration: "+err.Error(), http.StatusBadRequest)
			return
		}
		selected, err := endpoints.Save(r.Context(), body.Endpoint, body.Mode)
		if err != nil {
			http.Error(w, fmt.Sprintf("invalid endpoint configuration: %v", err), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(report{Status: "configured", Endpoint: selected.URL, EndpointSource: selected.Source, Mode: selected.Mode, Port: fixedAPIPort})
	}
	return module.Module{Name: "readiness", Mount: func(r *mux.Router) {
		r.HandleFunc("/api/v1/readiness", h).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/readiness/join-command", joinCommand).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/readiness/endpoint", configure).Methods(http.MethodPut)
		r.HandleFunc("/api/v1/readiness/firewall", firewallAction).Methods(http.MethodPost)
	}, Endpoints: Endpoints}
}

func brokerRequestID(action string) string {
	return fmt.Sprintf("bridge-%s-%d", action, time.Now().UnixNano())
}

func admissionSourceIP(detail string) string {
	const prefix = "candidate source "
	_, rest, found := strings.Cut(detail, prefix)
	if !found {
		return ""
	}
	value, _, _ := strings.Cut(rest, ";")
	return strings.TrimSpace(value)
}

// remediationCandidateIP rejects legacy SSH_CONNECTION evidence that equals
// the Bridge endpoint itself, then resolves a literal or candidate hostname as
// a compatibility fallback. New probes report the route-selected source IP.
func remediationCandidateIP(host, observed, endpoint string) string {
	if ip := net.ParseIP(strings.TrimSpace(observed)); ip != nil && !sameEndpointIP(ip, endpoint) {
		return ip.String()
	}
	if ip := net.ParseIP(strings.TrimSpace(host)); ip != nil && !ip.IsLoopback() && !ip.IsUnspecified() {
		return ip.String()
	}
	ips, err := net.LookupIP(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if err != nil {
		return ""
	}
	for _, ip := range ips {
		if ip.To4() != nil && !ip.IsLoopback() && !ip.IsUnspecified() {
			return ip.String()
		}
	}
	return ""
}

func sameEndpointIP(ip net.IP, endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	endpointIP := net.ParseIP(u.Hostname())
	return endpointIP != nil && endpointIP.Equal(ip)
}

func normalizeFirewallCandidateIP(raw string) (string, error) {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil {
		return "", fmt.Errorf("candidate_ip must be a literal IP address")
	}
	if ip.IsUnspecified() || ip.IsLoopback() || ip.IsMulticast() {
		return "", fmt.Errorf("candidate_ip must be a unicast host address")
	}
	return ip.String(), nil
}

// ParseAddr rejects non-canonical octets. Is4 excludes mapped IPv6 addresses.
func normalizePrivateLANCandidateIP(raw string) (string, error) {
	ip, err := netip.ParseAddr(raw)
	if err != nil || !ip.Is4() || !ip.IsPrivate() {
		return "", fmt.Errorf("candidate_ip must be a private IPv4 address")
	}
	return ip.String(), nil
}

func candidateIPFromEndpoint(endpoint string) string {
	value := strings.TrimSpace(endpoint)
	if value == "" {
		return ""
	}
	candidates := []string{value}
	if strings.Contains(value, "://") {
		if parsed, err := url.Parse(value); err == nil {
			candidates = append(candidates, parsed.Hostname())
		}
	}
	if host, _, err := net.SplitHostPort(value); err == nil {
		candidates = append(candidates, host)
	}
	for _, candidate := range candidates {
		if ip, err := normalizeFirewallCandidateIP(candidate); err == nil {
			return ip
		}
	}
	return ""
}

func Schema() string { return "" }
