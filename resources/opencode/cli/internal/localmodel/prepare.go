// Package localmodel prepares an Ollama policy role for OpenCode by composing
// the Ollama and OpenCode resource owners' supported operations.
package localmodel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/cli-core/harnesscontract"
	"github.com/vrooli/vrooli/resources/opencode/cli/internal/configcli"
)

const defaultTimeout = 45 * time.Minute
const reservationTTLGrace = 15 * time.Minute
const maxTimeout = 24 * time.Hour

type CommandRunner interface {
	Run(context.Context, string, []string, io.Writer) ([]byte, error)
}

type execRunner struct{}

func (execRunner) Run(ctx context.Context, name string, args []string, progress io.Writer) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout bytes.Buffer
	if progress != nil {
		cmd.Stdout = io.MultiWriter(&stdout, progress)
	} else {
		cmd.Stdout = &stdout
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			return stdout.Bytes(), fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, detail)
		}
		return stdout.Bytes(), fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return stdout.Bytes(), nil
}

type Hooks struct {
	Runner               CommandRunner
	CommitSelection      func(context.Context, string) error
	CommitLlamaSelection func(context.Context, string, string, int) error
	Runtime              string
	// RuntimeIdentity, when set by a managed runtime adapter, supplies the
	// owner identity receipt and exact pins OpenCode checks before tool probes
	// or model selection.
	RuntimeIdentity func(context.Context, string, string) (RuntimeIdentity, RuntimeIdentityExpectation, error)
	// EvidencePath is where the tool probe's verdict is kept, and Admitted reads
	// it: whether this model may do an agent's work.
	EvidencePath string
	Admitted     func(model string) bool
	Progress     io.Writer
}

// ollamaSessionURL is the managed activity edge in the form that OpenCode's
// OpenAI-compatible provider speaks. It checks the model's rights on every call.
const ollamaSessionURL = "http://127.0.0.1:11434/v1"

type Receipt struct {
	Status                 string                `json:"status"`
	Role                   string                `json:"role"`
	Runtime                string                `json:"runtime,omitempty"`
	Model                  string                `json:"model"`
	SelectedModel          string                `json:"selected_model"`
	ReservationID          string                `json:"reservation_id,omitempty"`
	ReservationExpiresAt   string                `json:"reservation_expires_at,omitempty"`
	CapacityClaimID        string                `json:"capacity_claim_id,omitempty"`
	CapacityLeaseExpiresAt string                `json:"capacity_lease_expires_at,omitempty"`
	RequestedBytes         int64                 `json:"requested_bytes,omitempty"`
	AdmissionBytes         int64                 `json:"admission_bytes,omitempty"`
	Identity               *RuntimeIdentity      `json:"runtime_identity,omitempty"`
	ToolReadiness          *ToolReadinessReceipt `json:"tool_readiness,omitempty"`
	// Source is set by PrepareSession: how one session uses the model.
	Source *cliutil.ModelSource `json:"model_source,omitempty"`
	Stage  string               `json:"stage,omitempty"`
	Error  string               `json:"error,omitempty"`
}

type ToolReadinessReceipt struct {
	Runtime               string   `json:"runtime"`
	Model                 string   `json:"model"`
	Endpoint              string   `json:"endpoint,omitempty"`
	ArtifactSHA256        string   `json:"artifact_sha256,omitempty"`
	ProcessIncarnation    string   `json:"process_incarnation,omitempty"`
	RuntimeIdentitySHA256 string   `json:"runtime_identity_sha256,omitempty"`
	ToolCalls             []string `json:"tool_calls"`
	ToolArguments         string   `json:"tool_arguments,omitempty"`
	SupportsMultiTurn     bool     `json:"supports_multi_turn"`
	FollowupToken         string   `json:"followup_token"`
}

type roleResolution struct {
	Model         string `json:"model"`
	ContextTokens int    `json:"context_window_tokens"`
	MaxTokens     int    `json:"max_tokens"`
}

type reservationReceipt struct {
	ID             string `json:"id"`
	ClaimID        string `json:"claim_id"`
	Role           string `json:"role"`
	Model          string `json:"model"`
	RequestedBytes int64  `json:"requested_bytes"`
	CapacityBytes  int64  `json:"capacity_bytes"`
	AdmissionBytes int64  `json:"admission_bytes"`
	ExpiresAt      string `json:"expires_at"`
}

type doctorResult struct {
	Pass   bool `json:"pass"`
	Models []struct {
		Role             string   `json:"role"`
		Model            string   `json:"model"`
		Pass             bool     `json:"pass"`
		Installed        bool     `json:"installed"`
		LiveCapabilities []string `json:"live_capabilities"`
	} `json:"models"`
}

type chatResult struct {
	Response  string `json:"response"`
	EvalCount int    `json:"eval_count"`
}

type toolProbeResult struct {
	Model                  string   `json:"model"`
	SupportsTools          bool     `json:"supports_tools"`
	SupportsMultiTurnTools bool     `json:"supports_multi_turn_tools"`
	FollowupToken          string   `json:"followup_token"`
	ToolCalls              []string `json:"tool_calls"`
	ToolArguments          string   `json:"tool_arguments"`
}

// Prepare resolves a policy role, obtains a model-sized Ollama-owned capacity
// reservation through the shared companion, acquires the model through Ollama's
// disk-admitted ensure path, checks chat and tool readiness, and selects it.
func Prepare(ctx context.Context, role string, hooks Hooks) (receipt Receipt, returnErr error) {
	switch strings.TrimSpace(hooks.Runtime) {
	case "", "ollama":
		return prepareOllama(ctx, role, hooks)
	case "llama-cpp":
		return prepareLlamaCPP(ctx, role, hooks)
	default:
		return failed(Receipt{Role: strings.TrimSpace(role), Runtime: strings.TrimSpace(hooks.Runtime)}, "validate", errors.New("unsupported local runtime; choose ollama or llama-cpp"))
	}
}

// SelectInstalled projects and selects a local model that is already installed
// and locally authorized. It performs no capacity reservation, daemon start, or
// acquisition: switching between models the host already serves is a config
// projection, not a provisioning transaction. The full `--role` path remains the
// owner of anything that must be admitted, started, or downloaded.
func SelectInstalled(ctx context.Context, model string, hooks Hooks) (Receipt, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	model = strings.TrimSpace(model)
	receipt := Receipt{Status: "selecting", Role: "installed", Runtime: "ollama", Model: model}
	if model == "" {
		return failed(receipt, "validate", errors.New("--model is required"))
	}
	if hooks.CommitSelection == nil {
		return failed(receipt, "select", errors.New("OpenCode local model projection and selection are unavailable"))
	}
	if hooks.Runner == nil {
		hooks.Runner = execRunner{}
	}
	if stage, err := installedAndAllowed(ctx, hooks.Runner, model); err != nil {
		return failed(receipt, stage, err)
	}
	if err := hooks.CommitSelection(ctx, model); err != nil {
		return failed(receipt, "select", err)
	}
	receipt.Status = "ready"
	receipt.Stage = "ready"
	receipt.SelectedModel = "ollama/" + model
	return receipt, nil
}

// installedAndAllowed checks that Ollama has the model and that it may be used
// here. It names the stage that failed.
func installedAndAllowed(ctx context.Context, runner CommandRunner, model string) (string, error) {
	installedBytes, err := runner.Run(ctx, "resource-ollama", []string{"models", "list", "--json"}, nil)
	if err != nil {
		return "installed-check", (err)
	}
	var installed struct {
		Models []string `json:"models"`
	}
	if err := json.Unmarshal(installedBytes, &installed); err != nil {
		return "installed-check", (fmt.Errorf("decode installed Ollama models: %w", err))
	}
	if !containsInstalledModel(installed.Models, model) {
		return "installed-check", (fmt.Errorf("Ollama model %q is not installed; run `resource-opencode local-model select --role <role>` to provision it", model))
	}
	rightsBytes, err := runner.Run(ctx, "resource-ollama", []string{"policy", "models", "--require-local-inference", "--json"}, nil)
	if err != nil {
		return "rights-check", (err)
	}
	var rights struct {
		Models []struct {
			Model          string `json:"model"`
			RightsDecision *struct {
				Status string `json:"status"`
				Use    string `json:"use"`
			} `json:"rights_decision"`
		} `json:"models"`
	}
	if err := json.Unmarshal(rightsBytes, &rights); err != nil {
		return "rights-check", (fmt.Errorf("decode Ollama local-inference decisions: %w", err))
	}
	allowed := false
	for _, entry := range rights.Models {
		if strings.TrimSpace(entry.Model) != model {
			continue
		}
		if entry.RightsDecision == nil {
			return "rights-check", (fmt.Errorf("Ollama model %q has no local-inference rights decision", model))
		}
		allowed = strings.EqualFold(strings.TrimSpace(entry.RightsDecision.Status), "allowed") &&
			strings.EqualFold(strings.TrimSpace(entry.RightsDecision.Use), "local_inference")
		break
	}
	if !allowed {
		return "rights-check", (fmt.Errorf("Ollama model %q is not authorized for local inference", model))
	}
	return "", nil
}

// PrepareSession makes a role's model ready for one session and says how that
// session reaches it. Nothing is written into the user's own OpenCode settings.
// A model that is here and has passed the tool probe is used as it is; any other
// goes through the whole preparation, which may download it.
func PrepareSession(ctx context.Context, role string, hooks Hooks) (Receipt, error) {
	if hooks.Runner == nil {
		hooks.Runner = execRunner{}
	}
	receipt := Receipt{Status: "preparing", Role: strings.TrimSpace(role), Runtime: "ollama"}
	if receipt.Role == "" {
		return failed(receipt, "validate", errors.New("--role is required"))
	}
	resolved, err := resolveRole(ctx, hooks.Runner, receipt.Role)
	if err != nil {
		return failed(receipt, "resolve", err)
	}
	receipt.Model, receipt.Status, receipt.Stage = resolved.Model, "ready", "ready"
	ready := hooks.Admitted != nil && hooks.Admitted(resolved.Model)
	if ready {
		_, err := installedAndAllowed(ctx, hooks.Runner, resolved.Model)
		ready = err == nil
	}
	if !ready {
		hooks.CommitSelection = func(context.Context, string) error { return nil }
		if receipt, err = prepareOllama(ctx, receipt.Role, hooks); err != nil {
			return receipt, err
		}
		receipt.SelectedModel = ""
	}
	receipt.Source = &cliutil.ModelSource{
		ID: "Ollama", Kind: "local", Model: resolved.Model, BaseURL: ollamaSessionURL,
		ContextTokens: resolved.ContextTokens, MaxOutputTokens: resolved.MaxTokens,
	}
	return receipt, nil
}

func resolveRole(ctx context.Context, runner CommandRunner, role string) (roleResolution, error) {
	var resolved roleResolution
	raw, err := runner.Run(ctx, "resource-ollama", []string{"policy", "resolve", "--role", role, "--json"}, nil)
	if err != nil {
		return resolved, err
	}
	if err := json.Unmarshal(raw, &resolved); err != nil {
		return resolved, fmt.Errorf("decode Ollama role resolution: %w", err)
	}
	if resolved.Model = strings.TrimSpace(resolved.Model); resolved.Model == "" {
		return resolved, errors.New("Ollama policy returned an empty model")
	}
	return resolved, nil
}

func containsInstalledModel(values []string, target string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) == target {
			return true
		}
	}
	return false
}

func prepareOllama(ctx context.Context, role string, hooks Hooks) (receipt Receipt, returnErr error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultTimeout)
		defer cancel()
	}
	role = strings.TrimSpace(role)
	receipt = Receipt{Status: "preparing", Role: role}
	if role == "" {
		return failed(receipt, "validate", errors.New("--role is required"))
	}
	if hooks.CommitSelection == nil {
		return failed(receipt, "select", errors.New("OpenCode local model projection and selection are unavailable"))
	}
	if hooks.Runner == nil {
		hooks.Runner = execRunner{}
	}
	if hooks.Progress == nil {
		hooks.Progress = io.Discard
	}
	run := func(stage, name string, args ...string) ([]byte, error) {
		receipt.Stage = stage
		fmt.Fprintf(hooks.Progress, "[%s] running %s\n", stage, name)
		return hooks.Runner.Run(ctx, name, args, nil)
	}
	runWithProgress := func(stage, name string, args ...string) ([]byte, error) {
		receipt.Stage = stage
		fmt.Fprintf(hooks.Progress, "[%s] running %s\n", stage, name)
		return hooks.Runner.Run(ctx, name, args, hooks.Progress)
	}
	resolved, err := resolveRole(ctx, hooks.Runner, role)
	if err != nil {
		return failed(receipt, "resolve", err)
	}
	receipt.Model = resolved.Model
	receipt.Runtime = "ollama"

	reservationBytes, err := run("capacity-reserve", "resource-ollama", "capacity", "reserve-model", "--role", role, "--ttl-seconds", strconv.Itoa(reservationTTLSeconds(ctx)), "--json")
	if err != nil {
		return failed(receipt, "capacity-reserve", err)
	}
	var reservation reservationReceipt
	if err := json.Unmarshal(reservationBytes, &reservation); err != nil {
		return failed(receipt, "capacity-reserve", fmt.Errorf("decode Ollama model capacity reservation: %w", err))
	}
	reservationSettled := false
	defer func() {
		if reservationSettled {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		_, cleanupErr := hooks.Runner.Run(cleanupCtx, "resource-ollama", []string{"capacity", "release-model-reservation", "--id", reservation.ID, "--json"}, nil)
		if cleanupErr != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("release Ollama model capacity reservation %s: %w", reservation.ID, cleanupErr))
			receipt.Status = "failed"
			receipt.Error = returnErr.Error()
		}
	}()
	receipt.ReservationID = reservation.ID
	receipt.ReservationExpiresAt = reservation.ExpiresAt
	receipt.RequestedBytes = reservation.RequestedBytes
	leaseMustOutlive := deadline(ctx).Add(30 * time.Second)
	if reservation.ID == "" || reservation.Role != role || reservation.Model != receipt.Model || reservation.RequestedBytes <= 0 {
		return failed(receipt, "capacity-reserve", errors.New("Ollama returned an incomplete or mismatched model capacity reservation"))
	}
	if !leaseIsFresh(reservation.ExpiresAt, time.Now(), leaseMustOutlive) {
		return failed(receipt, "capacity-reserve", errors.New("Ollama model capacity reservation expires before the operation deadline and safety margin"))
	}

	confirmedBytes, err := run("capacity-admission", "resource-ollama", "capacity", "confirm-model-reservation", "--id", reservation.ID, "--wait-seconds", "30", "--json")
	if err != nil {
		return failed(receipt, "capacity-admission", fmt.Errorf("Ollama model-sized capacity admission failed: %w", err))
	}
	var confirmed reservationReceipt
	if err := json.Unmarshal(confirmedBytes, &confirmed); err != nil {
		return failed(receipt, "capacity-admission", fmt.Errorf("decode admitted Ollama model capacity: %w", err))
	}
	receipt.CapacityClaimID = confirmed.ClaimID
	receipt.CapacityLeaseExpiresAt = confirmed.ExpiresAt
	receipt.AdmissionBytes = confirmed.AdmissionBytes
	if confirmed.ID != reservation.ID || confirmed.ClaimID == "" || confirmed.Role != reservation.Role || confirmed.Model != reservation.Model || confirmed.RequestedBytes != reservation.RequestedBytes || confirmed.CapacityBytes < reservation.RequestedBytes || confirmed.AdmissionBytes < 0 || confirmed.AdmissionBytes > confirmed.CapacityBytes {
		return failed(receipt, "capacity-admission", errors.New("Ollama returned an incomplete model-sized capacity admission"))
	}
	if !leaseIsFresh(confirmed.ExpiresAt, time.Now(), leaseMustOutlive) {
		return failed(receipt, "capacity-admission", errors.New("Ollama confirmed a model capacity lease that expires before the operation deadline and safety margin"))
	}
	if _, err := run("runtime-start", "vrooli", "resource", "start", "ollama", "--no-reclaim", "--capacity-claim-id", confirmed.ClaimID, "--capacity-claim-min-bytes", strconv.FormatInt(confirmed.CapacityBytes, 10)); err != nil {
		return failed(receipt, "runtime-start", fmt.Errorf("start Ollama under its admitted model-sized capacity claim: %w", err))
	}
	ensureConfig, _ := json.Marshal(map[string]any{"model_roles": []map[string]string{{"role": role}}})
	ensureTimeout := defaultTimeout
	if deadline, ok := ctx.Deadline(); ok {
		ensureTimeout = time.Until(deadline).Truncate(time.Second)
		if ensureTimeout < time.Second {
			return failed(receipt, "acquire", context.DeadlineExceeded)
		}
	}
	if _, err := runWithProgress("acquire", "resource-ollama", "ensure", "--config-base64", base64.StdEncoding.EncodeToString(ensureConfig), "--timeout-seconds", strconv.Itoa(int(ensureTimeout.Seconds()))); err != nil {
		return failed(receipt, "acquire", err)
	}

	doctorBytes, err := run("model-check", "resource-ollama", "models", "doctor", "--role", role, "--json")
	if err != nil {
		return failed(receipt, "model-check", err)
	}
	var doctor doctorResult
	if err := json.Unmarshal(doctorBytes, &doctor); err != nil {
		return failed(receipt, "model-check", fmt.Errorf("decode Ollama model doctor: %w", err))
	}
	if !doctor.Pass || len(doctor.Models) != 1 {
		return failed(receipt, "model-check", errors.New("Ollama model doctor did not return one passing model"))
	}
	checked := doctor.Models[0]
	if checked.Role != role || checked.Model != receipt.Model || !checked.Installed || !checked.Pass || len(checked.LiveCapabilities) == 0 {
		return failed(receipt, "model-check", fmt.Errorf("Ollama model doctor did not prove installed live capabilities for %q", receipt.Model))
	}
	if hooks.RuntimeIdentity != nil {
		identity, expected, identityErr := hooks.RuntimeIdentity(ctx, role, receipt.Model)
		if identityErr != nil {
			return failed(receipt, "readiness-identity", identityErr)
		}
		expected.CapacityClaimID = confirmed.ClaimID
		if err := identity.Validate(expected); err != nil {
			return failed(receipt, "readiness-identity", err)
		}
		receipt.Identity = &identity
	}

	probe := []string{"models", "probe-tools", "--role", role, "--json"}
	if hooks.EvidencePath != "" {
		probe = append(probe, "--write-evidence", hooks.EvidencePath)
	}
	toolBytes, err := run("tool-check", "resource-ollama", probe...)
	if err != nil {
		return failed(receipt, "tool-check", err)
	}
	var tools toolProbeResult
	if err := json.Unmarshal(toolBytes, &tools); err != nil {
		return failed(receipt, "tool-check", fmt.Errorf("decode Ollama tool probe: %w", err))
	}
	if tools.Model != receipt.Model || !tools.SupportsTools || !tools.SupportsMultiTurnTools || strings.TrimSpace(tools.FollowupToken) == "" {
		return failed(receipt, "tool-check", fmt.Errorf("Ollama model %q did not prove exact multi-turn structured tool calling", receipt.Model))
	}
	toolReadiness, err := newToolReadinessReceipt("ollama", tools.Model, receipt.Identity, tools.ToolCalls, tools.ToolArguments, true, tools.FollowupToken)
	if err != nil {
		return failed(receipt, "tool-check", err)
	}
	receipt.ToolReadiness = &toolReadiness

	chatBytes, err := run("chat-smoke", "resource-ollama", "gateway", "chat", "--role", role, "--prompt", "Reply with a short greeting.", "--max-tokens", "16", "--json")
	if err != nil {
		return failed(receipt, "chat-smoke", err)
	}
	var chat chatResult
	if err := json.Unmarshal(chatBytes, &chat); err != nil {
		return failed(receipt, "chat-smoke", fmt.Errorf("decode Ollama chat smoke: %w", err))
	}
	if strings.TrimSpace(chat.Response) == "" || chat.EvalCount == 0 {
		return failed(receipt, "chat-smoke", errors.New("Ollama chat smoke returned no generated text"))
	}
	if hooks.RuntimeIdentity != nil {
		latest, expected, identityErr := hooks.RuntimeIdentity(ctx, role, receipt.Model)
		if identityErr != nil {
			return failed(receipt, "readiness-identity-recheck", identityErr)
		}
		expected.CapacityClaimID = confirmed.ClaimID
		if err := latest.Validate(expected); err != nil {
			return failed(receipt, "readiness-identity-recheck", err)
		}
		same, compareErr := sameRuntimeIdentity(receipt.Identity, latest)
		if compareErr != nil || !same {
			if compareErr == nil {
				compareErr = errors.New("runtime identity changed during the tool-readiness probe")
			}
			return failed(receipt, "readiness-identity-recheck", compareErr)
		}
		receipt.Identity = &latest
	}
	releaseBytes, err := run("capacity-handoff", "resource-ollama", "capacity", "release-model-reservation", "--id", reservation.ID, "--json")
	if err != nil {
		return failed(receipt, "capacity-handoff", err)
	}
	var released struct {
		Released bool `json:"released"`
	}
	if err := json.Unmarshal(releaseBytes, &released); err != nil || !released.Released {
		if err == nil {
			err = errors.New("Ollama did not confirm model reservation handoff")
		}
		return failed(receipt, "capacity-handoff", err)
	}
	reservationSettled = true

	receipt.Stage = "select"
	fmt.Fprintln(hooks.Progress, "[select] projecting and selecting the prepared model in OpenCode")
	if err := hooks.CommitSelection(ctx, receipt.Model); err != nil {
		return failed(receipt, "select", err)
	}
	receipt.Status = "ready"
	receipt.Stage = "ready"
	receipt.SelectedModel = "ollama/" + receipt.Model
	return receipt, nil
}

// leaseIsFresh rejects an absent, malformed, or expiring reservation before
// the runtime can start. Confirmation may wait behind another capacity owner;
// checking only the reservation ID would let a stale lease cross that boundary.
func leaseIsFresh(raw string, now, requiredUntil time.Time) bool {
	expires, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(raw))
	return err == nil && expires.After(now) && expires.After(requiredUntil)
}

func newToolReadinessReceipt(runtimeName, model string, identity *RuntimeIdentity, calls []string, arguments string, multiTurn bool, followupToken string) (ToolReadinessReceipt, error) {
	proof := ToolReadinessReceipt{
		Runtime: runtimeName, Model: model, ToolCalls: append([]string(nil), calls...),
		ToolArguments: arguments, SupportsMultiTurn: multiTurn, FollowupToken: followupToken,
	}
	if identity == nil {
		return proof, nil
	}
	if identity.Model != model || !identity.Ready {
		return ToolReadinessReceipt{}, errors.New("tool readiness does not match the validated runtime identity")
	}
	digest, err := runtimeIdentityDigest(*identity)
	if err != nil {
		return ToolReadinessReceipt{}, err
	}
	proof.Endpoint = identity.Endpoint
	proof.ArtifactSHA256 = identity.ArtifactSHA256
	proof.ProcessIncarnation = identity.ProcessIncarnation
	proof.RuntimeIdentitySHA256 = digest
	return proof, nil
}

func sameRuntimeIdentity(previous *RuntimeIdentity, latest RuntimeIdentity) (bool, error) {
	if previous == nil {
		return false, errors.New("preparation has no runtime identity to bind its tool probe")
	}
	before, err := runtimeIdentityDigest(*previous)
	if err != nil {
		return false, err
	}
	after, err := runtimeIdentityDigest(latest)
	if err != nil {
		return false, err
	}
	return before == after, nil
}

func runtimeIdentityDigest(identity RuntimeIdentity) (string, error) {
	body, err := json.Marshal(identity)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(body)
	return hex.EncodeToString(digest[:]), nil
}

func failed(receipt Receipt, stage string, err error) (Receipt, error) {
	receipt.Status = "failed"
	receipt.Stage = stage
	receipt.Error = err.Error()
	return receipt, err
}

type Handlers struct {
	Hooks  Hooks
	Stdout io.Writer
	Stderr io.Writer
}

func Default() *Handlers {
	return &Handlers{Hooks: Hooks{Runner: execRunner{}}, Stdout: os.Stdout, Stderr: os.Stderr}
}

func Commands(h *Handlers) cliapp.SubcommandGroup {
	if h == nil {
		h = Default()
	}
	return cliapp.SubcommandGroup{
		Name:        "local-model",
		Description: "Prepare and select managed local models for OpenCode",
		Subcommands: []cliapp.Command{{
			Name:        "select",
			Description: "Admit capacity, prepare, verify, and select one managed local runtime role, or select an already-installed model",
			Usage:       "resource-opencode local-model select --role <policy-role> [--runtime ollama|llama-cpp] | --model <ollama-model> [--timeout-seconds <seconds>] [--json]",
			Run:         h.Select,
		}, {
			Name:        "prepare",
			Description: "Make one managed local role ready for a session, downloading its model if needed, without changing the user's OpenCode settings",
			Usage:       "resource-opencode local-model prepare --role <policy-role> [--timeout-seconds <seconds>] [--json]",
			Run:         h.Prepare,
		}},
	}
}

// Prepare is the command for a launcher that owns its session.
func (h *Handlers) Prepare(args []string) error {
	fs := flag.NewFlagSet("local-model prepare", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	role := fs.String("role", "", "resource policy role to prepare")
	timeoutSeconds := fs.Int("timeout-seconds", int(defaultTimeout.Seconds()), "Total operation timeout")
	asJSON := fs.Bool("json", false, "Emit a machine-readable final receipt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	if *timeoutSeconds <= 0 || *timeoutSeconds > int(maxTimeout.Seconds()) {
		return fmt.Errorf("--timeout-seconds must be between 1 and %d", int(maxTimeout.Seconds()))
	}
	hooks := h.Hooks
	hooks.EvidencePath = harnesscontract.EvidencePath(nil)
	if hooks.Admitted == nil {
		admit := configcli.LocalModelAdmitter()
		hooks.Admitted = func(model string) bool { admitted, _ := admit(model); return admitted }
	}
	if hooks.Progress = h.Stdout; *asJSON {
		hooks.Progress = h.Stderr
	}
	signalCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	ctx, cancel := context.WithTimeout(signalCtx, time.Duration(*timeoutSeconds)*time.Second)
	defer cancel()
	receipt, err := PrepareSession(ctx, *role, hooks)
	if *asJSON {
		if encodeErr := json.NewEncoder(h.Stdout).Encode(receipt); encodeErr != nil {
			return encodeErr
		}
	} else if err == nil {
		fmt.Fprintf(h.Stdout, "Ready: %s\n", receipt.Model)
	}
	return err
}

func (h *Handlers) Select(args []string) error {
	fs := flag.NewFlagSet("local-model select", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	role := fs.String("role", "", "resource policy role to prepare")
	model := fs.String("model", "", "already-installed model to select without provisioning")
	runtimeName := fs.String("runtime", "ollama", "managed runtime: ollama or llama-cpp")
	timeoutSeconds := fs.Int("timeout-seconds", int(defaultTimeout.Seconds()), "Total operation timeout")
	asJSON := fs.Bool("json", false, "Emit a machine-readable final receipt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	if strings.TrimSpace(*role) != "" && strings.TrimSpace(*model) != "" {
		return errors.New("--role and --model are mutually exclusive")
	}
	if strings.TrimSpace(*role) == "" && strings.TrimSpace(*model) == "" {
		return errors.New("--role or --model is required")
	}
	if *runtimeName != "ollama" && *runtimeName != "llama-cpp" {
		return errors.New("--runtime must be ollama or llama-cpp")
	}
	if strings.TrimSpace(*model) != "" && *runtimeName != "ollama" {
		return errors.New("--model selects an installed Ollama model; use --role for llama-cpp")
	}
	if *timeoutSeconds <= 0 {
		return errors.New("--timeout-seconds must be positive")
	}
	if *timeoutSeconds > int(maxTimeout.Seconds()) {
		return fmt.Errorf("--timeout-seconds must not exceed %d", int(maxTimeout.Seconds()))
	}
	if h.Hooks.Runner == nil {
		h.Hooks.Runner = execRunner{}
	}
	h.Hooks.Runtime = *runtimeName
	h.Hooks.EvidencePath = harnesscontract.EvidencePath(nil)
	progress := h.Stdout
	if *asJSON {
		progress = h.Stderr
	}
	h.Hooks.Progress = progress
	if h.Hooks.CommitSelection == nil && *runtimeName == "ollama" {
		configOut := h.Stdout
		if *asJSON {
			configOut = io.Discard
		}
		h.Hooks.CommitSelection = func(ctx context.Context, model string) error {
			config := configcli.Default()
			config.Stdout, config.Stderr = configOut, h.Stderr
			return config.PrepareLocalModelContext(ctx, model)
		}
	}
	if h.Hooks.CommitLlamaSelection == nil && *runtimeName == "llama-cpp" {
		configOut := h.Stdout
		if *asJSON {
			configOut = io.Discard
		}
		h.Hooks.CommitLlamaSelection = func(ctx context.Context, model, endpoint string, numCtx int) error {
			config := configcli.Default()
			config.Stdout, config.Stderr = configOut, h.Stderr
			return config.PrepareLocalLlamaCPPContext(ctx, model, endpoint, numCtx)
		}
	}
	signalCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	ctx, cancel := context.WithTimeout(signalCtx, time.Duration(*timeoutSeconds)*time.Second)
	defer cancel()
	var receipt Receipt
	var err error
	if selected := strings.TrimSpace(*model); selected != "" {
		receipt, err = SelectInstalled(ctx, selected, h.Hooks)
	} else {
		receipt, err = Prepare(ctx, *role, h.Hooks)
	}
	if *asJSON {
		if encodeErr := json.NewEncoder(h.Stdout).Encode(receipt); encodeErr != nil {
			return encodeErr
		}
	} else if err == nil {
		fmt.Fprintf(h.Stdout, "Ready: %s is selected in OpenCode\n", receipt.SelectedModel)
	}
	return err
}
func deadline(ctx context.Context) time.Time {
	deadline, ok := ctx.Deadline()
	if !ok {
		return time.Now().Add(defaultTimeout)
	}
	return deadline
}

func reservationTTLSeconds(ctx context.Context) int {
	return int(math.Ceil((time.Until(deadline(ctx)) + reservationTTLGrace).Seconds()))
}
