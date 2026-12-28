// DOC: docs/concepts/ONBOARDING-BOUNDARY.md
// Package onboarding is the transport-neutral contract between vrooli-bridge
// and vrooli-onboarding. Bridge owns reaching a node; this package owns the
// stable selection document and the machine-readable result of applying it.
package onboarding

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/vrooli/api-core/operatorsession"
)

// LocalOwnerCredential returns this machine's local owner session as a
// scheme-carrying credential ("LocalSession <token>"). vrooli-onboarding
// accepts it from loopback callers, so a control plane without a configured
// service token can still hand configuration to its own onboarding service.
func LocalOwnerCredential() (string, error) {
	store, err := operatorsession.DefaultFileStore()
	if err != nil {
		return "", err
	}
	resolution, err := (operatorsession.LocalResolver{Store: store}).Resolve()
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(resolution.Token)
	if token == "" {
		return "", fmt.Errorf("no local owner session is available")
	}
	return operatorsession.LocalSessionScheme + " " + token, nil
}

// Selection is intentionally capability-shaped rather than an operator-state
// document. It can therefore cross a deployment boundary without coupling
// bridge to onboarding's persistence schema.
// Selection is the proto-free JSON shape of the versioned setup contract.
// Keeping this DTO separate from the generated protobuf message is important:
// protobuf messages contain an internal mutex and must not be copied by value.
// The handler performs the explicit proto-to-DTO conversion at the boundary.
type Selection struct {
	SchemaVersion                 string                               `json:"schema_version,omitempty"`
	Target                        string                               `json:"target,omitempty"`
	Scenarios                     []string                             `json:"scenarios,omitempty"`
	OptionalResources             []string                             `json:"optional_resources,omitempty"`
	CoreSeed                      []string                             `json:"core_seed,omitempty"`
	TrustedBase                   []string                             `json:"trusted_base,omitempty"`
	HostTools                     []string                             `json:"host_tools,omitempty"`
	HostSafeguards                []string                             `json:"host_safeguards,omitempty"`
	CredentialAddresses           []string                             `json:"credential_addresses,omitempty"`
	TrustPosture                  string                               `json:"trust_posture,omitempty"`
	UpdateControl                 string                               `json:"update_control,omitempty"`
	SessionMode                   string                               `json:"session_mode,omitempty"`
	OperatingMode                 map[string]string                    `json:"operating_mode,omitempty"`
	Apply                         bool                                 `json:"apply,omitempty"`
	CapacityPosture               string                               `json:"capacity_posture,omitempty"`
	TransientHeadroomReserveBytes uint64                               `json:"transient_headroom_reserve_bytes,omitempty"`
	ResourceCapacity              map[string]ResourceCapacitySelection `json:"resource_capacity,omitempty"`
	FieldPresence                 map[string]string                    `json:"field_presence,omitempty"`
}

// ResourceCapacitySelection is the proto-free projection of one resource's
// target-local capacity choice. Keeping it in the handoff DTO prevents a
// remote target from silently losing reviewed capacity settings.
type ResourceCapacitySelection struct {
	Rung             string            `json:"rung,omitempty"`
	Tunables         map[string]string `json:"tunables,omitempty"`
	GPUIndex         uint32            `json:"gpu_index,omitempty"`
	Priority         string            `json:"priority,omitempty"`
	YieldWhenIdle    bool              `json:"yield_when_idle,omitempty"`
	IdleGraceSeconds uint32            `json:"idle_grace_seconds,omitempty"`
}

// HandoffRequest is the only identity Bridge sends across the scenario
// boundary. It deliberately contains no credentials or Bridge persistence
// details; onboarding remains the authority for the returned selection.
type HandoffRequest struct {
	Target    string `json:"target"`
	MachineID string `json:"machine_id"`
	NodeID    string `json:"node_id"`
	NodeKind  string `json:"node_kind"`
	// DesiredSelection is resolved by Bridge from the selected Machine's
	// versioned desired document. When present, onboarding must apply this
	// document instead of mirroring its own control-plane operator state.
	DesiredSelection *Selection `json:"desired_selection,omitempty"`
}

// HandoffClient is the cross-scenario selection seam. Production composition
// must supply a reachable onboarding endpoint whenever configuration is
// requested; pairing-only operations do not invoke this seam.
type HandoffClient interface {
	Resolve(ctx context.Context, request HandoffRequest) (Selection, error)
}

// HandoffPath is the stable HTTP route exposed by vrooli-onboarding. Scenario
// discovery returns a scenario base URL, so Bridge must add this route before
// constructing the client.
const HandoffPath = "/api/v2/handoff"

// HandoffEndpoint converts a discovered onboarding scenario base URL into the
// stable handoff endpoint. Keeping this join here prevents callers from
// accidentally POSTing to the scenario root (which returns HTTP 404).
func HandoffEndpoint(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return ""
	}
	if strings.HasSuffix(base, HandoffPath) {
		return base
	}
	return base + HandoffPath
}

// HTTPHandoffClient calls the onboarding scenario's stable JSON surface. The
// endpoint is configured by the operator; Bridge does not assume onboarding is
// installed or reachable.
type HTTPHandoffClient struct {
	Endpoint string
	// Token is a service-to-service owner credential. It is never included in
	// the handoff document or persisted operation state. A value that already
	// carries an auth scheme ("LocalSession …") is sent as-is; a bare value is
	// sent as a Bearer token.
	Token string
	// ResolveEndpoint and ResolveToken, when set, are consulted on every call
	// instead of Endpoint/Token. Resolving once at startup left a control plane
	// that booted before vrooli-onboarding was reachable, or without an env
	// token, silently pairing-only until its next restart.
	ResolveEndpoint func(context.Context) (string, error)
	ResolveToken    func(context.Context) (string, error)
	Client          *http.Client
}

func (c HTTPHandoffClient) Resolve(ctx context.Context, request HandoffRequest) (Selection, error) {
	// The handoff is served by this control plane's own vrooli-onboarding, not
	// the target's; the remedies below name the machine that must change.
	endpoint := strings.TrimSpace(c.Endpoint)
	if c.ResolveEndpoint != nil {
		resolved, err := c.ResolveEndpoint(ctx)
		if err != nil {
			return Selection{}, fmt.Errorf("onboarding handoff is unavailable on this control plane (%v); start vrooli-onboarding on the control plane and retry configuration", err)
		}
		endpoint = HandoffEndpoint(resolved)
	}
	if endpoint == "" {
		return Selection{}, fmt.Errorf("onboarding handoff endpoint is not configured; start vrooli-onboarding on the control plane and retry configuration")
	}
	token := strings.TrimSpace(c.Token)
	if token == "" && c.ResolveToken != nil {
		if resolved, err := c.ResolveToken(ctx); err == nil {
			token = strings.TrimSpace(resolved)
		}
	}
	if token == "" {
		return Selection{}, fmt.Errorf("onboarding handoff authorization is not configured on the control plane; set VROOLI_ONBOARDING_API_TOKEN for vrooli-bridge (or sign in locally) and retry configuration")
	}
	c.Endpoint, c.Token = endpoint, token
	payload, err := json.Marshal(request)
	if err != nil {
		return Selection{}, fmt.Errorf("encode onboarding handoff: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, strings.NewReader(string(payload)))
	if err != nil {
		return Selection{}, fmt.Errorf("create onboarding handoff request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.Contains(c.Token, " ") {
		req.Header.Set("Authorization", c.Token)
	} else {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	client := c.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return Selection{}, fmt.Errorf("onboarding handoff: %w", err)
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if readErr != nil {
		return Selection{}, fmt.Errorf("read onboarding handoff: %w", readErr)
	}
	if resp.StatusCode/100 != 2 {
		return Selection{}, fmt.Errorf("onboarding handoff returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var selection Selection
	if err := json.Unmarshal(body, &selection); err != nil {
		return Selection{}, fmt.Errorf("decode onboarding selection: %w", err)
	}
	return selection, nil
}

// Target is the minimum connection information needed by a bridge transport.
type Target struct {
	Host string
	Port int
	User string
	Key  string
}

type Result struct {
	ExitCode     int
	Stdout       string
	Stderr       string
	Dispositions []Disposition
	// Preserve the outcome of applying a change before merging the diagnostic
	// readiness response, which can name unrelated outstanding checks.
	applyFailed bool
}

type Disposition struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Disposition string `json:"disposition"`
	Reason      string `json:"error,omitempty"`
	Remediation string `json:"remediation,omitempty"`
}

// UnmarshalJSON accepts both the stable operator-facing disposition field and
// the onboarding runner's historical outcome field. The remote apply contract
// emits outcome for completed items on some versions, and dropping that value
// would turn a useful per-item report into an identity-only list.
func (d *Disposition) UnmarshalJSON(data []byte) error {
	type wire struct {
		ID          string `json:"id"`
		Kind        string `json:"kind"`
		Name        string `json:"name"`
		Disposition string `json:"disposition"`
		Outcome     string `json:"outcome"`
		Error       string `json:"error"`
		Reason      string `json:"reason"`
		Remediation string `json:"remediation"`
	}
	var value wire
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	d.ID, d.Kind, d.Name = value.ID, value.Kind, value.Name
	d.Disposition = value.Disposition
	if d.Disposition == "" {
		d.Disposition = value.Outcome
	}
	d.Reason = value.Error
	if d.Reason == "" {
		d.Reason = value.Reason
	}
	d.Remediation = value.Remediation
	return nil
}

// Runner is implemented by bridge's SSH transport. Keeping it here avoids
// importing SSH details into the selection contract and makes fake remotes
// straightforward to test.
type Runner interface {
	Run(ctx context.Context, target Target, command string) (Result, error)
}

// handoffApply is the command of vrooli-onboarding that makes a selection document
// so. Its own manifest lists it, and a test here reads that manifest.
const handoffApply = "handoff apply --selection"

// Apply sends the selection through the remote CLI without putting JSON in
// argv. The temporary file is private, removed on every exit path, and the
// selection contains no credential values.
func Apply(ctx context.Context, runner Runner, target Target, selection Selection) (Result, error) {
	data, err := json.Marshal(selection)
	if err != nil {
		return Result{}, fmt.Errorf("encode onboarding selection: %w", err)
	}
	payload := base64.StdEncoding.EncodeToString(data)
	// The CLI's --auto-start path owns service convergence. Restarting the
	// scenario here is unsafe: the restart can include the very onboarding API
	// that owns the durable apply, leaving this SSH request waiting before the
	// actual commit starts. Keep the transport to one bounded typed operation.
	command := "tmp=$(mktemp) || exit 1; trap 'rm -f \"$tmp\"' EXIT; printf '%s' " + shellQuote(payload) +
		" | base64 --decode > \"$tmp\" || exit 1; " +
		onboardingCLICommand(handoffApply+" \"$tmp\" --json", true)
	return runner.Run(ctx, target, command)
}

// Readiness reads the remote onboarding report after an apply. The report is
// intentionally produced by onboarding itself so Bridge never reimplements
// credential, host-tool, or safeguard readiness rules.
func Readiness(ctx context.Context, runner Runner, target Target) (Result, error) {
	return runner.Run(ctx, target, onboardingCLICommand("readiness --json", false))
}

// A fresh connected node can have the root CLI without any application
// commands. Only an apply with a staged selection may install the command
// and API. A readiness probe, including one after a failed apply, may only
// use an existing command. The CLI owns auto-start.
func onboardingCLICommand(args string, prepare bool) string {
	command := `PATH="$HOME/.vrooli/bin:$HOME/.local/bin:$PATH"
export PATH
cli="${VROOLI_ONBOARDING_BIN:-$HOME/.vrooli/bin/vrooli-onboarding}"
if [ ! -x "$cli" ]; then cli="$(command -v vrooli-onboarding || true)"; fi
`
	if prepare {
		command += `if [ -z "$cli" ] && [ -x "$HOME/.vrooli/bin/vrooli" ]; then
    VROOLI_SETUP_COMPONENTS=api "$HOME/.vrooli/bin/vrooli" scenario setup vrooli-onboarding >&2 || exit 1
    cli="$HOME/.vrooli/bin/vrooli-onboarding"
fi
`
	}
	return command + `[ -x "$cli" ] || { echo "vrooli-onboarding CLI not found in $HOME/.vrooli/bin or PATH" >&2; exit 127; }
"$cli" --auto-start ` + args
}

// ApplyAndReadiness is the complete remote contract exposed to Bridge: apply
// the capability-shaped selection, then return the authoritative readiness
// report and its exit code.
func ApplyAndReadiness(ctx context.Context, runner Runner, target Target, selection Selection) (Result, error) {
	result, err := Apply(ctx, runner, target, selection)
	if err != nil {
		return result, err
	}
	applyDispositions := parseDispositions(result.Stdout)
	if result.ExitCode != 0 {
		result.applyFailed = !result.ConfigurationIncomplete()
		for _, item := range applyDispositions {
			if item.Disposition == "failed" {
				result.applyFailed = true
				break
			}
		}
		if olderThanHandoff(result) {
			result.applyFailed = true
			result.Stderr = tooOld
			return result, nil
		}
		// The command says in stderr what was not done. Readiness names what is
		// still missing, so the record of a failure keeps both.
		readiness, readinessErr := Readiness(ctx, runner, target)
		result = mergeResults(result, readiness)
		result.Dispositions = append(applyDispositions, parseDispositions(readiness.Stdout)...)
		if readinessErr != nil {
			return result, readinessErr
		}
		return result, nil
	}
	readiness, readinessErr := Readiness(ctx, runner, target)
	readiness.Dispositions = append(applyDispositions, parseDispositions(readiness.Stdout)...)
	return readiness, readinessErr
}

// tooOld is what a person reads when the other computer cannot take a selection.
const tooOld = "nothing was changed there: the Vrooli on that computer is older than this one. Update Vrooli there first, then set it up again"

// olderThanHandoff reports a computer whose vrooli-onboarding does not know the
// command yet. Its other answers are about something else, so it is not asked more.
func olderThanHandoff(result Result) bool {
	said := strings.ToLower(result.Stderr + "\n" + result.Stdout)
	return strings.Contains(said, "unknown command") || strings.Contains(said, "unknown subcommand")
}

func parseDispositions(output string) []Disposition {
	var result []Disposition
	for _, line := range strings.Split(output, "\n") {
		var envelope struct {
			Items []Disposition `json:"items"`
		}
		if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &envelope); err != nil || len(envelope.Items) == 0 {
			continue
		}
		result = append(result, envelope.Items...)
	}
	return result
}

func mergeResults(first, second Result) Result {
	merged := first
	merged.Stdout = joinOutput(first.Stdout, second.Stdout)
	// Bridge retains a bounded tail. Keep the direct cause of an apply
	// failure after any supplemental diagnostics from the readiness check.
	if first.applyFailed {
		merged.Stderr = joinOutput(second.Stderr, first.Stderr)
	} else {
		merged.Stderr = joinOutput(first.Stderr, second.Stderr)
	}
	return merged
}

func joinOutput(first, second string) string {
	first = strings.TrimSpace(first)
	second = strings.TrimSpace(second)
	if first == "" {
		return second
	}
	if second == "" {
		return first
	}
	return first + "\n" + second
}

// ExitConfigurationIncomplete is vrooli-onboarding's exit code for a
// selection that was applied while configuration items still need an operator
// (a credential to provide) or are still being checked. The node itself is
// updated; it is not a failed apply.
const ExitConfigurationIncomplete = 2

// ConfigurationIncomplete reports a completed change that still needs
// operator input or checks. Older self-refreshing commands surfaced the same
// named blockers with a different exit code.
func (r Result) ConfigurationIncomplete() bool {
	return !r.applyFailed && r.ExitCode != 0 &&
		(r.ExitCode == ExitConfigurationIncomplete || len(IncompleteBlockers(r.Stderr+"\n"+r.Stdout)) != 0)
}

// IncompleteBlockers names the items behind an ExitConfigurationIncomplete
// result, from vrooli-onboarding's "configuration is not complete: …;
// blockers: A — why | B — why" message (or its "degraded:" form).
func IncompleteBlockers(output string) []string {
	var list string
	for _, marker := range []string{"blockers: ", "degraded: "} {
		if _, after, found := strings.Cut(output, marker); found {
			list = after
			break
		}
	}
	if list == "" {
		return nil
	}
	if line, _, found := strings.Cut(list, "\n"); found {
		list = line
	}
	var names []string
	for _, item := range strings.Split(list, " | ") {
		name, _, _ := strings.Cut(item, " — ")
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// ReadinessExitCode is the bridge-facing policy: onboarding's exit code is
// authoritative, while an unavailable remote process is a distinct failure.
func ReadinessExitCode(result Result, transportErr error) (int, error) {
	if transportErr != nil {
		return 75, transportErr
	}
	if result.ExitCode < 0 {
		return 70, fmt.Errorf("remote onboarding returned an invalid exit code %s", strconv.Itoa(result.ExitCode))
	}
	return result.ExitCode, nil
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}
