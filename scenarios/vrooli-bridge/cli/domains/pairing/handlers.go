package pairing

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	pairingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"

	"github.com/vrooli/cli-core/cliapp"
	nodestate "github.com/vrooli/platform-go/nodestate"
	nodejoin "github.com/vrooli/vrooli/packages/node-join"
	"vrooli-bridge/cli/internal/session"
)

// handlers bundles the Connect client closure over *cliapp.ScenarioApp.
type handlers struct {
	core   *cliapp.ScenarioApp
	client pairingconnect.PairingServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := session.NewConnectHTTPClient(core)
	return &handlers{
		core:   core,
		client: pairingconnect.NewPairingServiceClient(httpClient, baseURL),
	}
}

func (h *handlers) issue(ctx cliapp.RunContext) error {
	var ttl int64
	if raw := strings.TrimSpace(ctx.Flag("ttl")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return fmt.Errorf("--ttl must be a whole number of seconds: %w", err)
		}
		ttl = v
	}
	resp, err := h.client.IssuePairingCode(context.Background(), connect.NewRequest(&pairingv1.IssuePairingCodeRequest{
		Name:       ctx.Flag("name"),
		Scopes:     splitCSV(ctx.Flag("scopes")),
		TtlSeconds: ttl,
		Short:      ctx.BoolFlag("short"),
	}))
	if err != nil {
		return cliapp.WrapAPIErrorWithAuthHint("issue pairing code", "set a token via `configure token` or $VROOLI_BRIDGE_API_TOKEN if unauthenticated", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no response")
	}
	expires := ""
	if resp.Msg.ExpiresAt != nil {
		expires = resp.Msg.ExpiresAt.AsTime().Format("2006-01-02 15:04:05 MST")
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{
		Result: []string{"Pairing code issued (shown once — copy it now)."},
		Changes: []string{
			fmt.Sprintf("code:            %s", resp.Msg.Code),
			fmt.Sprintf("expires:         %s", expires),
			fmt.Sprintf("address:         %s", resp.Msg.ControlPlaneUrl),
			fmt.Sprintf("control-plane key: %s", resp.Msg.ControlPlanePublicKey),
		},
		NextCommand: []string{
			"On the node, run the bootstrap installer (it redeems this code and pins the control-plane key).",
		},
	})
}

func (h *handlers) redeem(ctx cliapp.RunContext) error {
	// Resolve where to pin the control-plane key BEFORE burning the single-use
	// code, so we never spend a code we cannot complete — the node-agent refuses
	// to start without a pinned control-plane key (SECURITY.md boundary 2), so a
	// redeem that could not pin would leave the node unstartable and the code
	// spent.
	pinDir, err := resolvePinDir(ctx)
	if err != nil {
		return err
	}

	// The pairing code is a single-use secret. Prefer it from $BRIDGE_PAIRING_CODE
	// so the bootstrap installer never passes it on argv (where `ps` would leak it
	// to any local user); the --code flag stays as an explicit override. Exactly
	// one of the two must be present.
	code, err := resolvePairingCode(ctx)
	if err != nil {
		return err
	}

	resp, err := h.client.RedeemPairingCode(context.Background(), connect.NewRequest(&pairingv1.RedeemPairingCodeRequest{
		Code:          code,
		NodePublicKey: ctx.Flag("public-key"),
		Name:          ctx.Flag("name"),
		Os:            ctx.Flag("os"),
		Arch:          ctx.Flag("arch"),
		Endpoint:      ctx.Flag("endpoint"),
		Capabilities:  splitCSV(ctx.Flag("capabilities")),
		MachineId:     nodestate.MachineID(),
	}))
	if err != nil {
		// Connect's Unauthenticated response is the pairing service's typed
		// "invalid, expired, or already-used code" contract. Preserve it as a
		// process disposition so bootstrap never guesses from human prose.
		if connect.CodeOf(err) == connect.CodeUnauthenticated {
			return pairingRejectedError{err: cliapp.WrapAPIError("redeem pairing code", err, nil)}
		}
		return cliapp.WrapAPIError("redeem pairing code", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no response")
	}

	pinPath, perr := writePinnedKey(pinDir, resp.Msg.ControlPlanePublicKey)
	if perr != nil {
		// The code is already burned; surface the key so the operator can pin it by
		// hand rather than having to re-pair.
		return fmt.Errorf("paired as node %s but could not pin the control-plane key (%w) — write this base64 key to %s (0600) before starting the agent: %s",
			resp.Msg.NodeId, perr, nodestate.ControlPlaneKeyPath(pinDir), resp.Msg.ControlPlanePublicKey)
	}

	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{
		Result: []string{fmt.Sprintf("Paired as node %s.", resp.Msg.NodeId)},
		Changes: []string{
			fmt.Sprintf("node id:           %s", resp.Msg.NodeId),
			fmt.Sprintf("control-plane key: %s", resp.Msg.ControlPlanePublicKey),
			fmt.Sprintf("pinned key file:   %s (0600)", pinPath),
		},
		NextCommand: []string{"Start the node-agent with this node id to hold the dial-out channel."},
	})
}

type pairingRejectedError struct{ err error }

func (e pairingRejectedError) Error() string { return e.err.Error() }
func (e pairingRejectedError) Unwrap() error { return e.err }
func (e pairingRejectedError) ExitCode() int { return 4 }

// pairingCodeEnvVar is the environment variable the bootstrap installer sets so
// the single-use pairing code never appears in the redeem process's argv (which
// `ps` would expose to any local user). The --code flag remains an explicit
// override for interactive use.
const pairingCodeEnvVar = "BRIDGE_PAIRING_CODE"

// resolvePairingCode returns the pairing code from the --code flag, falling back
// to $BRIDGE_PAIRING_CODE. Exactly one source must supply it; an empty result is
// a hard error BEFORE any RPC so a missing code never burns anything.
func resolvePairingCode(ctx cliapp.RunContext) (string, error) {
	return pairingCodeFrom(ctx.Flag("code"), os.Getenv(pairingCodeEnvVar))
}

// pairingCodeFrom picks the pairing code from the flag value, falling back to the
// env value. It is the pure core of resolvePairingCode (kept separate so it is
// testable without a RunContext). Empty (from both) is a hard error.
func pairingCodeFrom(flagValue, envValue string) (string, error) {
	code := strings.TrimSpace(flagValue)
	if code == "" {
		code = strings.TrimSpace(envValue)
	}
	if code == "" {
		return "", fmt.Errorf("no pairing code: pass --code or set $%s (kept out of argv so it cannot leak via ps)", pairingCodeEnvVar)
	}
	return code, nil
}

// resolvePinDir determines the agent state directory the control-plane key is
// pinned into: the --state-dir flag wins, else $BRIDGE_AGENT_STATE_DIR (the same
// env the agent reads). Pinning is mandatory, so an unresolvable directory is a
// hard error BEFORE the code is redeemed.
func resolvePinDir(ctx cliapp.RunContext) (string, error) {
	dir := strings.TrimSpace(ctx.Flag("state-dir"))
	if dir == "" {
		dir = strings.TrimSpace(os.Getenv("BRIDGE_AGENT_STATE_DIR"))
	}
	if dir == "" {
		return "", fmt.Errorf("no agent state directory to pin the control-plane key into: pass --state-dir or set BRIDGE_AGENT_STATE_DIR (the node-agent will not start without a pinned key)")
	}
	return dir, nil
}

// writePinnedKey persists the base64 control-plane public key to
// <dir>/control_plane.pub at 0600 (creating dir at 0700), the exact path the
// node-agent reads at startup. It returns the written path.
func writePinnedKey(dir, keyB64 string) (string, error) {
	key := strings.TrimSpace(keyB64)
	if key == "" {
		return "", fmt.Errorf("server returned no control-plane public key")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create state dir %q: %w", dir, err)
	}
	path := nodestate.ControlPlaneKeyPath(dir)
	if err := os.WriteFile(path, []byte(key), 0o600); err != nil {
		return "", fmt.Errorf("write pinned key %q: %w", path, err)
	}
	return path, nil
}

func (h *handlers) request(ctx cliapp.RunContext) error {
	resp, err := h.client.RequestPairing(context.Background(), connect.NewRequest(&pairingv1.RequestPairingRequest{
		NodePublicKey: ctx.Flag("public-key"),
		Name:          ctx.Flag("name"),
		Os:            ctx.Flag("os"),
		Arch:          ctx.Flag("arch"),
		Endpoint:      ctx.Flag("endpoint"),
		Capabilities:  splitCSV(ctx.Flag("capabilities")),
	}))
	if err != nil {
		return cliapp.WrapAPIError("request pairing", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no response")
	}
	changes := make([]string, 0, 2)
	if resp.Msg.KeyFingerprint != "" {
		changes = append(changes, fmt.Sprintf("key fingerprint: %s", resp.Msg.KeyFingerprint))
	}
	if len(resp.Msg.ConfirmationWords) > 0 {
		changes = append(changes, fmt.Sprintf("confirmation words: %s", strings.Join(resp.Msg.ConfirmationWords, " ")))
	}
	next := []string{"The request ID or words are incomplete. Start a new pairing request."}
	if command := nodejoin.ApprovalCommand(resp.Msg.RequestId, resp.Msg.ConfirmationWords); command != "" {
		next = []string{"Ask the owner to compare the request ID and all three words before approving.", command}
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{
		Result:      []string{fmt.Sprintf("Pairing request %s submitted (%s).", resp.Msg.RequestId, statusLabel(resp.Msg.Status))},
		Changes:     changes,
		NextCommand: next,
	})
}

func (h *handlers) approve(ctx cliapp.RunContext) error {
	id := ctx.Positional("request-id")
	approve := !ctx.BoolFlag("reject")
	explicitScopes := splitCSV(ctx.Flag("scopes"))
	requestedPreset := strings.TrimSpace(ctx.Flag("preset"))
	// An older controller can interpret omitted scopes as full control.
	if approve && requestedPreset == "" && len(explicitScopes) == 0 {
		return fmt.Errorf("choose --preset %s for Vrooli and Bridge reads, another --preset, or explicit --scopes", nodejoin.InventoryPreset)
	}
	scopes, resolvedPreset := explicitScopes, ""
	if approve && requestedPreset != "" {
		if len(explicitScopes) > 0 {
			return errors.New("--preset and --scopes are mutually exclusive")
		}
		list, err := h.client.ListPairingRequests(context.Background(), connect.NewRequest(&pairingv1.ListPairingRequestsRequest{}))
		if err != nil {
			return cliapp.WrapAPIError("load permission presets for approval", err, nil)
		}
		if scopes, err = presetScopes(list.Msg.GetPresets(), requestedPreset); err != nil {
			return err
		}
		resolvedPreset = requestedPreset
	}
	resp, err := h.client.ApprovePairing(context.Background(), connect.NewRequest(&pairingv1.ApprovePairingRequest{
		RequestId:         id,
		Approve:           approve,
		Scopes:            scopes,
		ConfirmationWords: append([]string(nil), ctx.FlagValues("confirm")...),

		SameComputerAsNodeId: ctx.Flag("same-computer-as"),
	}))
	if err != nil {
		return cliapp.WrapAPIError(fmt.Sprintf("decide pairing request %q", id), err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no response")
	}
	result := fmt.Sprintf("Request %s rejected.", id)
	if resp.Msg.NodeId != "" {
		result = fmt.Sprintf("Request %s approved — minted node %s.", id, resp.Msg.NodeId)
	}
	changes := make([]string, 0, 2)
	if resolvedPreset != "" {
		changes = append(changes, fmt.Sprintf("preset: %s", resolvedPreset))
		changes = append(changes, fmt.Sprintf("granted scopes: %s", strings.Join(scopes, ", ")))
	} else if len(scopes) > 0 {
		changes = append(changes, fmt.Sprintf("granted scopes: %s", strings.Join(scopes, ", ")))
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{
		Result:      []string{result},
		Changes:     changes,
		NextCommand: []string{"`pair list --all` — review requests", "`nodes list` — see the fleet"},
	})
}

func (h *handlers) list(ctx cliapp.RunContext) error {
	resp, err := h.client.ListPairingRequests(context.Background(), connect.NewRequest(&pairingv1.ListPairingRequestsRequest{
		IncludeDecided: ctx.BoolFlag("all"),
	}))
	if err != nil {
		return cliapp.WrapAPIError("list pairing requests", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no response")
	}
	results := make([]string, 0, len(resp.Msg.Requests))
	for _, r := range resp.Msg.Requests {
		results = append(results, formatRequest(r))
	}
	summary := []string{fmt.Sprintf("%d pairing request(s).", len(resp.Msg.Requests))}
	for _, preset := range resp.Msg.GetPresets() {
		if preset == nil {
			continue
		}
		line := fmt.Sprintf("Preset %s — %s (scopes: %s", preset.GetName(), preset.GetDescription(), strings.Join(preset.GetScopes(), ", "))
		if len(preset.GetWithholds()) > 0 {
			line += "; withholds: " + strings.Join(preset.GetWithholds(), ", ")
		}
		summary = append(summary, line+")")
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{
		Summary:        summary,
		ResultsHeading: "Requests",
		Results:        results,
		RetrievalHints: []string{
			"`pair approve <request-id> --preset inventory --confirm <word> --confirm <word> --confirm <word>` — approve a request",
			"`pair list --all` — include already-decided requests",
		},
	})
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func presetScopes(presets []*pairingv1.PermissionPreset, name string) ([]string, error) {
	names := make([]string, 0, len(presets))
	for _, preset := range presets {
		if strings.EqualFold(preset.GetName(), name) {
			if len(preset.GetScopes()) == 0 || (strings.EqualFold(name, nodejoin.InventoryPreset) && !nodejoin.IsInventory(preset.GetScopes())) {
				return nil, fmt.Errorf("Bridge returned an invalid %q preset. Check the permissions before approving", name)
			}
			return preset.GetScopes(), nil
		}
		names = append(names, preset.GetName())
	}
	return nil, fmt.Errorf("unknown permission preset %q (available: %s)", name, strings.Join(names, ", "))
}

func formatRequest(r *pairingv1.PairingRequest) string {
	if r == nil {
		return "(nil)"
	}
	name := strings.TrimSpace(r.GetName())
	if name == "" {
		name = "(unnamed)"
	}
	platform := strings.TrimSpace(r.GetOs()) + "/" + strings.TrimSpace(r.GetArch())
	if platform == "/" {
		platform = "unknown/unknown"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s — %s [%s status=%s]", r.GetId(), name, platform, statusLabel(r.GetStatus()))
	if fp := strings.TrimSpace(r.GetKeyFingerprint()); fp != "" {
		fmt.Fprintf(&b, "\n  key fingerprint: %s", fp)
	}
	if words := r.GetConfirmationWords(); len(words) > 0 {
		fmt.Fprintf(&b, "\n  confirmation words: %s", strings.Join(words, " "))
	}
	if endpoint := strings.TrimSpace(r.GetEndpoint()); endpoint != "" {
		fmt.Fprintf(&b, "\n  endpoint: %s", endpoint)
	}
	if caps := r.GetCapabilities(); len(caps) > 0 {
		fmt.Fprintf(&b, "\n  capabilities: %s", strings.Join(caps, ", "))
	}
	if r.GetStatus() == pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_PENDING {
		if until := r.GetExpiresAt(); until.IsValid() {
			fmt.Fprintf(&b, "\n  approve before: %s", until.AsTime().UTC().Format(time.RFC3339))
		}
		if command := nodejoin.ApprovalCommand(r.GetId(), r.GetConfirmationWords()); command != "" {
			fmt.Fprintf(&b, "\n  approve: %s", command)
		}
	}
	return b.String()
}

func statusLabel(s pairingv1.PairingRequestStatus) string {
	switch s {
	case pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_PENDING:
		return "pending"
	case pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_APPROVED:
		return "approved"
	case pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_REJECTED:
		return "rejected"
	case pairingv1.PairingRequestStatus_PAIRING_REQUEST_STATUS_EXPIRED:
		return "expired"
	default:
		return "unknown"
	}
}
