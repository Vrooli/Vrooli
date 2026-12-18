package commands

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"reflect"
	"strings"
	"time"

	sharedpolicy "github.com/vrooli/ai-provider-go/policy"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/resources/ollaya/cli/internal/policy"
	"github.com/vrooli/vrooli/resources/ollaya/cli/internal/upstream"
)

// maxRequestBytes mirrors the daemon's 8 MiB body ceiling.
const maxRequestBytes = 8 << 20

func GatewayCommands(h *Handlers) cliapp.SubcommandGroup {
	if h == nil {
		h = Default()
	}
	return cliapp.SubcommandGroup{
		Name:        "gateway",
		Description: "Answer typed decision questions (the surface ai-gateway calls)",
		Subcommands: []cliapp.Command{
			{
				Name:        "decide",
				Description: "Answer a System One request ({state, questions}) read from stdin on the role's upstream",
				Usage:       "resource-ollaya gateway decide --role <id> --input-stdin [--timeout 90s] [--json]",
				Run:         h.Decide,
			},
			{
				Name:        "decide-batch",
				Description: "Answer one question set about many states ({questions, states}) read from stdin, admitting the role's model once",
				Usage:       "resource-ollaya gateway decide-batch --role <id> --input-stdin [--timeout 90s] [--concurrency 4] [--json]",
				Run:         h.DecideBatch,
			},
			{
				Name:        "lease-acquire",
				Description: "Acquire a bounded lease for a policy-resolved local decision model",
				Usage:       "resource-ollaya gateway lease-acquire --input-stdin --json",
				Run:         h.AcquireResidencyLease,
			},
			{
				Name:        "lease-renew",
				Description: "Renew an owner-checked bounded model residency lease",
				Usage:       "resource-ollaya gateway lease-renew --input-stdin --json",
				Run:         h.RenewResidencyLease,
			},
			{
				Name:        "lease-release",
				Description: "Release an owner-checked model residency lease",
				Usage:       "resource-ollaya gateway lease-release --input-stdin --json",
				Run:         h.ReleaseResidencyLease,
			},
			{
				Name:        "health",
				Description: "Probe the local daemon (GET /api/version)",
				Usage:       "resource-ollaya gateway health [--json]",
				Run:         h.Health,
			},
		},
	}
}

func (h *Handlers) Decide(args []string) error {
	flags, err := h.parseDecisionFlags("gateway decide", args)
	if err != nil {
		return err
	}
	raw, err := readDecisionInput(h.Stdin, maxRequestBytes)
	if err != nil {
		return err
	}
	var request upstream.Request
	if err := json.Unmarshal(raw, &request); err != nil {
		return fmt.Errorf("decode decision request: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), flags.timeout)
	defer cancel()
	resolution, release, err := h.prepareDecision(ctx, flags)
	if err != nil {
		return h.fail(err)
	}
	defer release()
	if leaseSeconds, leaseErr := h.residencyLeaseKeepAlive(ctx, flags, resolution); leaseErr != nil {
		return h.fail(leaseErr)
	} else if leaseSeconds > 0 {
		request.ResidencyKeepAliveSeconds = leaseSeconds
	}
	result, err := h.client().Decide(ctx, resolution, request)
	if err != nil {
		return h.fail(err)
	}
	if flags.json {
		return writeJSON(h.Stdout, result)
	}
	fmt.Fprintf(h.Stdout, "upstream=%s model=%s latency_ms=%d\n%s\n", result.Upstream, result.Model, result.LatencyMS, string(result.Answers))
	return nil
}

// decisionFlags are the flags every decision command shares: the role, the
// rights-admission identity the gateway proved, and the per-decision deadline.
type decisionFlags struct {
	role, expectedModel, expectedDigest, expectedRightsSHA   string
	expectedRightsEvaluatedAt, expectedReceiptSHA, policySHA string
	residencyLeaseID, residencyLeaseOwner                    string
	timeout                                                  time.Duration
	json                                                     bool
	concurrency                                              int
}

func (h *Handlers) parseDecisionFlags(name string, args []string, extra ...func(*flag.FlagSet, *decisionFlags)) (decisionFlags, error) {
	var out decisionFlags
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	fs.StringVar(&out.role, "role", "", "Decision role")
	fs.StringVar(&out.expectedModel, "expected-model", "", "Expected local model identity from rights admission")
	fs.StringVar(&out.expectedDigest, "expected-artifact-digest", "", "Expected local manifest digest from rights admission")
	fs.StringVar(&out.expectedRightsSHA, "expected-rights-decision-sha256", "", "Expected canonical rights decision digest")
	fs.StringVar(&out.expectedRightsEvaluatedAt, "expected-rights-evaluated-at", "", "Expected canonical rights evaluation timestamp")
	fs.StringVar(&out.expectedReceiptSHA, "expected-rights-receipt-sha256", "", "Expected canonical persisted rights receipt digest")
	fs.StringVar(&out.policySHA, "expected-policy-file-sha256", "", "Expected exact resource model-policy file digest")
	fs.StringVar(&out.residencyLeaseID, "residency-lease-id", "", "Owner-validated local residency lease")
	fs.StringVar(&out.residencyLeaseOwner, "residency-lease-owner", "", "Gateway-observed scenario owner bound to the lease")
	inputStdin := fs.Bool("input-stdin", false, "Read the request body from stdin")
	fs.DurationVar(&out.timeout, "timeout", 90*time.Second, "Deadline of one decision, model load included")
	fs.BoolVar(&out.json, "json", false, "Emit the normalized result as JSON")
	for _, register := range extra {
		register(fs, &out)
	}
	if err := fs.Parse(args); err != nil {
		return decisionFlags{}, err
	}
	if strings.TrimSpace(out.role) == "" || !*inputStdin {
		return decisionFlags{}, fmt.Errorf("%s requires --role and --input-stdin", name)
	}
	for _, value := range []*string{&out.role, &out.expectedModel, &out.expectedDigest, &out.expectedRightsSHA, &out.expectedRightsEvaluatedAt, &out.expectedReceiptSHA, &out.policySHA, &out.residencyLeaseID, &out.residencyLeaseOwner} {
		*value = strings.TrimSpace(*value)
	}
	if (out.residencyLeaseID == "") != (out.residencyLeaseOwner == "") {
		return decisionFlags{}, fmt.Errorf("%s requires both residency lease id and owner", name)
	}
	return out, nil
}

func readDecisionInput(in io.Reader, limit int64) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read decision request: %w", err)
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("decision request exceeds %d bytes", limit)
	}
	return raw, nil
}

// prepareDecision resolves the role and, for a local model, proves its rights
// and manifest identity and admits its placement. The returned release ends the
// model-load critical section; call it once the model has answered (or failed)
// its first decision.
func (h *Handlers) prepareDecision(ctx context.Context, flags decisionFlags) (policy.Resolution, func(), error) {
	noop := func() {}
	p, err := h.policy()
	if err != nil {
		return policy.Resolution{}, noop, err
	}
	resolution, err := p.Resolve(flags.role, h.GetEnv)
	if err != nil {
		return policy.Resolution{}, noop, err
	}
	if resolution.Locality != policy.LocalityLocal {
		return resolution, noop, nil
	}
	resolution, err = h.authorizeLocalDecision(ctx, p, flags.role, resolution, flags.expectedModel, flags.expectedDigest, flags.expectedRightsSHA, flags.expectedRightsEvaluatedAt, flags.expectedReceiptSHA, flags.policySHA)
	if err != nil {
		return policy.Resolution{}, noop, err
	}
	if flags.residencyLeaseID != "" {
		if _, err := h.residencyLeaseKeepAlive(ctx, flags, resolution); err != nil {
			return policy.Resolution{}, noop, err
		}
	}
	release, err := h.requireModelPlacement(ctx, p, resolution)
	if err != nil {
		return policy.Resolution{}, noop, err
	}
	return resolution, release, nil
}

func (h *Handlers) authorizeLocalDecision(ctx context.Context, initialPolicy policy.Policy, role string, initial policy.Resolution, expectedModel, expectedDigest, expectedRightsSHA, expectedRightsEvaluatedAt, expectedReceiptSHA, expectedPolicySHA string) (policy.Resolution, error) {
	refuse := func(reason string) (policy.Resolution, error) {
		return policy.Resolution{}, &upstream.ProviderError{Code: upstream.CodeUnconfigured, Message: reason}
	}
	if initial.Rights == nil {
		return refuse("local decision rights are unknown: the model catalog has no artifact rights evidence")
	}
	if expectedModel == "" || expectedDigest == "" || expectedRightsSHA == "" || expectedRightsEvaluatedAt == "" || expectedReceiptSHA == "" || expectedPolicySHA == "" {
		return refuse("local decision requires expected model, manifest digest, policy digest, and current rights receipt proof")
	}
	if expectedModel != initial.Model || initialPolicy.LoadedSHA256 != expectedPolicySHA {
		return refuse("local decision model differs from the rights-admitted model")
	}
	evaluatedAt, err := time.Parse(time.RFC3339Nano, expectedRightsEvaluatedAt)
	if err != nil {
		return refuse("local decision rights evaluation timestamp is invalid")
	}
	currentContext, decision, err := h.rightsEvaluator().EvaluateWithContext(ctx, initial.Rights, sharedpolicy.RightsUseLocalInference, evaluatedAt)
	if err != nil {
		return refuse("trusted local decision rights context is unavailable: " + err.Error())
	}
	if strings.TrimSpace(currentContext.EntityScope) == "" {
		return refuse("local decision rights are not currently allowed (unknown: trusted context has no entity scope)")
	}
	if decision.Status != sharedpolicy.RightsAllowed {
		return refuse(fmt.Sprintf("local decision rights are not currently allowed (%s: %s)", decision.Status, decision.Reason))
	}
	if decision.DecisionSHA256 != expectedRightsSHA {
		return refuse(fmt.Sprintf("local decision rights receipt does not match the current trusted context (expected %s, got %s)", expectedRightsSHA, decision.DecisionSHA256))
	}
	initialIdentity, initialDigest, err := h.localModelIdentity(ctx, initialPolicy, initial.Model)
	if err != nil {
		return refuse("local decision manifest identity is unavailable: " + err.Error())
	}
	expectation := sharedpolicy.RightsDecisionReceiptExpectation{
		Role: role, Provider: sharedpolicy.RuntimeProviderOllaya, Model: initial.Model,
		Use: sharedpolicy.RightsUseLocalInference, PolicySchemaVersion: initialPolicy.SchemaVersion,
		ArtifactRights: initial.Rights, RuntimeIdentity: initialIdentity, Context: currentContext,
	}
	receipt := sharedpolicy.NewRightsDecisionReceipt(expectation, evaluatedAt)
	if receipt.Decision.DecisionSHA256 != expectedRightsSHA {
		return refuse("local decision rights receipt decision does not match the admitted decision")
	}
	if receipt.Decision.EvaluatedAt != expectedRightsEvaluatedAt {
		return refuse("local decision rights receipt timestamp does not match the admitted decision")
	}
	if receipt.ReceiptSHA256 != expectedReceiptSHA {
		return refuse(fmt.Sprintf("local decision rights receipt does not match the admitted receipt (expected %s, got %s)", expectedReceiptSHA, receipt.ReceiptSHA256))
	}
	if initialDigest != expectedDigest {
		return refuse("local decision manifest digest does not match the admitted artifact")
	}
	if err := sharedpolicy.RequireAllowedRightsDecisionReceipt(receipt); err != nil ||
		!sharedpolicy.RuntimeArtifactIdentityMatches(initialIdentity, initial.Rights, sharedpolicy.RuntimeProviderOllaya, initial.Model, initialDigest) {
		return refuse("local decision manifest identity differs from the rights-admitted artifact")
	}

	// Re-read the owner policy, current context, and actual installed manifest
	// immediately before invoking the local provider. This is the resource-side
	// boundary for direct CLI calls and the final Gateway check.
	freshPolicy, err := h.policy()
	if err != nil {
		return refuse("reload local decision policy before execution: " + err.Error())
	}
	fresh, err := freshPolicy.Resolve(role, h.GetEnv)
	if err != nil || freshPolicy.LoadedSHA256 != expectedPolicySHA || fresh.Locality != policy.LocalityLocal || fresh.Model != initial.Model || fresh.Rights == nil {
		return refuse("local decision policy changed or lost artifact rights before execution")
	}
	freshContext, err := h.rightsContext(ctx)
	if err != nil {
		return refuse("trusted local decision rights context is unavailable before execution: " + err.Error())
	}
	if err := h.rightsEvaluator().RequireCurrentWithContext(ctx, decision, fresh.Rights, sharedpolicy.RightsUseLocalInference, freshContext); err != nil {
		return refuse("local decision rights receipt changed before execution: " + err.Error())
	}
	freshIdentity, freshDigest, err := h.localModelIdentity(ctx, freshPolicy, fresh.Model)
	if err != nil || freshDigest != expectedDigest || !reflect.DeepEqual(freshIdentity, initialIdentity) ||
		!sharedpolicy.RuntimeArtifactIdentityMatches(freshIdentity, fresh.Rights, sharedpolicy.RuntimeProviderOllaya, fresh.Model, freshDigest) {
		return refuse("local decision manifest identity changed before execution")
	}
	freshExpectation := sharedpolicy.RightsDecisionReceiptExpectation{
		Role: role, Provider: sharedpolicy.RuntimeProviderOllaya, Model: fresh.Model,
		Use: sharedpolicy.RightsUseLocalInference, PolicySchemaVersion: freshPolicy.SchemaVersion,
		ArtifactRights: fresh.Rights, RuntimeIdentity: freshIdentity, Context: freshContext,
	}
	if err := sharedpolicy.VerifyRightsDecisionReceipt(receipt, freshExpectation); err != nil {
		return refuse("local decision rights receipt changed before execution: " + err.Error())
	}
	if err := sharedpolicy.RequireAllowedRightsDecisionReceipt(receipt); err != nil {
		return refuse("local decision rights are not allowed: " + err.Error())
	}
	fresh.RuntimeIdentity = freshIdentity
	fresh.ObservedRuntimeDigest = freshDigest
	fresh.ExpectedArtifactDigest = freshDigest
	return fresh, nil
}

func (h *Handlers) Health(args []string) error {
	fs := flag.NewFlagSet("gateway health", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	jsonOutput := fs.Bool("json", false, "Emit {healthy, version}")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	version, err := h.client().Version(ctx)
	if *jsonOutput {
		payload := map[string]any{"healthy": err == nil, "version": version}
		if err != nil {
			payload["error"] = err.Error()
		}
		if encodeErr := writeJSON(h.Stdout, payload); encodeErr != nil {
			return encodeErr
		}
		return err
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(h.Stdout, "healthy (ollaya %s)\n", version)
	return err
}
