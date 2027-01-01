package deployment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	deploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"
	identityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/identity"
	"google.golang.org/protobuf/encoding/protojson"

	"scenario-to-cloud/cli/internal/apierr"
	"scenario-to-cloud/cli/internal/protoout"
	"scenario-to-cloud/cli/internal/selector"
	"scenario-to-cloud/cli/operation"
)

type updateCandidateFlags struct {
	manifest          *string
	releaseDigest     *string
	sourceRevision    *string
	bundle            *string
	candidateID       *string
	dataCompatibility *string
}

func registerUpdateCandidateFlags(fs *flag.FlagSet) updateCandidateFlags {
	return updateCandidateFlags{
		manifest:          fs.String("manifest", "", "Path to the proposed cloud manifest; defaults to the deployment's current manifest"),
		releaseDigest:     fs.String("release-digest", "", "Immutable verified release digest to deploy instead of a local bundle"),
		sourceRevision:    fs.String("source-revision", "", "Pinned source commit for --release-digest"),
		bundle:            fs.String("bundle", "", "Path to a local release bundle (hashed and sized by the CLI)"),
		candidateID:       fs.String("candidate-id", "", "Candidate identity shown in the reviewed preview"),
		dataCompatibility: fs.String("data-compatibility", "unknown", "Caller-declared data compatibility (for example compatible); not independently verified"),
	}
}

func runUpdate(client *Client, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Println(`Usage: scenario-to-cloud deployment update <preview|apply> <selector> [options]

  preview <selector>  Compile a read-only candidate update preview bound to the existing deployment and target
  apply <selector>    Atomically admit the reviewed candidate update as a durable operation

Candidate options:
  --manifest FILE             Proposed cloud manifest (default: current deployment manifest)
  --release-digest DIGEST     Verified immutable release digest (requires --source-revision)
  --source-revision COMMIT    Pinned source commit for --release-digest
  --bundle PATH               Local release bundle (the CLI computes its SHA-256 and size)
  --candidate-id ID           Candidate label (default: generated)
  --data-compatibility VALUE  Explicit caller declaration (default: unknown)

Apply options:
  --plan-digest DIGEST        The exact plan digest reviewed from update preview (required)
  --request-key KEY           Stable idempotency key (default: generated; reuse on retry)
  --preflight                 Run target preflight checks before any effect
  --no-wait                   Return after admission
  --timeout DURATION          Observer bound for the wait (default: 5m)
  --json                      Emit proto JSON

The update path is required for an already-deployed target. Use 'deployment plan/apply' only for new installs.`)
		return nil
	}
	switch args[0] {
	case "preview":
		return runUpdatePreview(client, args[1:])
	case "apply":
		return runUpdateApply(client, args[1:])
	default:
		return fmt.Errorf("unknown update subcommand %q; use preview or apply", args[0])
	}
}

func runUpdatePreview(client *Client, args []string) error {
	fs := flag.NewFlagSet("deployment update preview", flag.ContinueOnError)
	sel := selector.Register(fs)
	uf := registerUpdateCandidateFlags(fs)
	jsonOutput := fs.Bool("json", false, "Output proto JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	ref, err := resolveArgs(client, fs, sel)
	if err != nil {
		return err
	}
	candidate, err := buildCandidate(ctxBackground(), client, ref, uf)
	if err != nil {
		return err
	}
	preview, err := client.PreviewDeploymentUpdate(ctxBackground(), candidate)
	if err != nil {
		return err
	}
	if *jsonOutput {
		return protoout.Print(preview)
	}
	printUpdatePreview(ref, preview)
	return nil
}

func runUpdateApply(client *Client, args []string) error {
	fs := flag.NewFlagSet("deployment update apply", flag.ContinueOnError)
	sel := selector.Register(fs)
	uf := registerUpdateCandidateFlags(fs)
	planDigest := fs.String("plan-digest", "", "The exact plan digest reviewed from deployment update preview (required)")
	requestKey := fs.String("request-key", "", "Stable idempotency key (reuse on retry)")
	preflight := fs.Bool("preflight", false, "Run target preflight checks before any effect")
	noWait := fs.Bool("no-wait", false, "Return after admission")
	timeout := fs.Duration("timeout", operation.DefaultWaitTimeout, "Observer bound for the wait")
	jsonOutput := fs.Bool("json", false, "Output proto JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*planDigest) == "" {
		return apierr.Refused("--plan-digest is required: run 'scenario-to-cloud deployment update preview' and pass the digest it printed")
	}
	ref, err := resolveArgs(client, fs, sel)
	if err != nil {
		return err
	}
	candidate, err := buildCandidate(ctxBackground(), client, ref, uf)
	if err != nil {
		return err
	}
	// Resolve the exact current baseline and candidate bundle identity. This is
	// read-only; ApplyDeploymentUpdate performs the same checks again under its
	// durable admission boundary before staging any effect.
	preview, err := client.PreviewDeploymentUpdate(ctxBackground(), candidate)
	if err != nil {
		return err
	}
	if preview.GetPlanDigest() != strings.TrimSpace(*planDigest) {
		return apierr.Refused("%s", planDigestRefusal(strings.TrimSpace(*planDigest), preview.GetPlanDigest(), candidate.GetCandidateId()))
	}
	if candidate.CandidateBundleSha256 == "" {
		candidate.CandidateBundleSha256 = preview.GetCandidateBundleSha256()
	}
	if candidate.CandidateBundleSizeBytes == 0 {
		candidate.CandidateBundleSizeBytes = preview.GetCandidateBundleSizeBytes()
	}
	if strings.TrimSpace(*requestKey) == "" {
		*requestKey = newRequestKey()
	}
	admission, err := client.ApplyDeploymentUpdate(ctxBackground(), &deploymentsv1.ApplyDeploymentUpdateRequest{
		Candidate:                    candidate,
		ReviewedPlanDigest:           strings.TrimSpace(*planDigest),
		RequestKey:                   strings.TrimSpace(*requestKey),
		RunPreflight:                 *preflight,
		ExpectedTargetFingerprint:    preview.GetTargetFingerprint(),
		ExpectedDeploymentFence:      preview.GetDeploymentFence(),
		ExpectedCurrentBundleSha256:  preview.GetCurrentBundleSha256(),
		ExpectedCurrentReleaseDigest: preview.GetCurrentReleaseDigest(),
	})
	if err != nil {
		return err
	}
	if *jsonOutput {
		if err := protoout.Print(admission); err != nil {
			return err
		}
	} else {
		fmt.Println(selector.Identity(ref))
		fmt.Printf("operation: %s  state: %s  replayed: %t\n", admission.GetOperationId(), admission.GetState(), admission.GetReplayed())
		fmt.Printf("plan digest: %s\n", admission.GetPlanDigest())
		fmt.Printf("request key: %s\n", admission.GetRequestKey())
	}
	if *noWait || admission.GetOperationId() == "" {
		if !*noWait {
			return nil
		}
		return apierr.Pending("operation %s admitted; reattach: scenario-to-cloud operation wait %s", admission.GetOperationId(), admission.GetOperationId())
	}
	return operation.WaitAndReport(context.Background(), client.Operations, admission.GetOperationId(), *timeout, *jsonOutput)
}

func printUpdatePreview(ref *identityv1.DeploymentRef, preview *deploymentsv1.DeploymentUpdatePreview) {
	fmt.Println(selector.Identity(ref))
	fmt.Printf("plan digest: %s\n", preview.GetPlanDigest())
	fmt.Printf("candidate: %s  target fingerprint: %s  deployment fence: %d\n", preview.GetCandidateId(), preview.GetTargetFingerprint(), preview.GetDeploymentFence())
	fmt.Printf("current release: %s  current bundle: %s\n", preview.GetCurrentReleaseDigest(), preview.GetCurrentBundleSha256())
	fmt.Printf("candidate release: %s  candidate bundle: %s (%d bytes)\n", preview.GetCandidateReleaseDigest(), preview.GetCandidateBundleSha256(), preview.GetCandidateBundleSizeBytes())
	fmt.Printf("data compatibility: %s (%s)\n", preview.GetDataCompatibility(), preview.GetDataCompatibilityEvidence())
	fmt.Printf("changes:\n%s\n", preview.GetChangeSummary())
	if len(preview.GetDataEffects()) > 0 {
		fmt.Println("data effects:")
		for _, effect := range preview.GetDataEffects() {
			fmt.Printf("  %s\n", effect)
		}
	}
	fmt.Printf("downtime: %s\n", preview.GetDowntimeSummary())
	fmt.Printf("recovery: %s\n", preview.GetRecoverySummary())
	// The plan digest binds the candidate identity as well as the plan, so the
	// apply must repeat the reviewed candidate id exactly. Printing it is the
	// difference between a working two-command flow and a refusal that looks
	// like the plan changed when only the generated candidate id did.
	fmt.Printf("apply with the same candidate flags (--candidate-id %s) and --plan-digest %s\n", preview.GetCandidateId(), preview.GetPlanDigest())
}

// planDigestRefusal explains a reviewed-plan mismatch. The plan digest covers
// the candidate identity, so a re-run that omits --candidate-id generates a
// fresh one and the refusal reads as a changed plan. Name the identity so the
// operator reuses the reviewed candidate instead of re-reviewing an unchanged
// plan.
func planDigestRefusal(reviewed, current, candidateID string) string {
	return fmt.Sprintf("reviewed plan digest %s no longer matches current preview %s; the plan digest binds the candidate identity, so reuse the --candidate-id printed by the reviewed preview (this run's candidate id: %s), or review this preview and apply its digest", reviewed, current, candidateID)
}

func ctxBackground() context.Context { return context.Background() }

func buildCandidate(ctx context.Context, client *Client, ref *identityv1.DeploymentRef, uf updateCandidateFlags) (*deploymentsv1.PreviewDeploymentUpdateRequest, error) {
	releaseDigest := strings.TrimSpace(*uf.releaseDigest)
	bundlePath := strings.TrimSpace(*uf.bundle)
	if releaseDigest != "" && bundlePath != "" {
		return nil, apierr.Refused("use either --release-digest or --bundle, not both")
	}
	if bundlePath == "" && releaseDigest == "" {
		return nil, apierr.Refused("a candidate is required: pass --release-digest DIGEST (with --source-revision) or --bundle PATH")
	}
	if releaseDigest != "" && strings.TrimSpace(*uf.sourceRevision) == "" {
		return nil, apierr.Refused("--source-revision is required with --release-digest")
	}
	manifestJSON := ""
	if path := strings.TrimSpace(*uf.manifest); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read candidate manifest: %w", err)
		}
		manifestJSON = string(raw)
	} else if releaseDigest == "" {
		current, err := client.Get(ctx, ref.GetId())
		if err != nil {
			return nil, err
		}
		if current.GetDeployment() == nil || current.GetDeployment().GetManifest() == nil {
			return nil, fmt.Errorf("deployment has no stored manifest; pass --manifest FILE")
		}
		raw, err := protojson.Marshal(current.GetDeployment().GetManifest())
		if err != nil {
			return nil, fmt.Errorf("encode current deployment manifest: %w", err)
		}
		manifestJSON = string(raw)
	}
	candidateID := strings.TrimSpace(*uf.candidateID)
	if candidateID == "" {
		candidateID = "cli-" + time.Now().UTC().Format("20060102T150405Z")
	}
	req := &deploymentsv1.PreviewDeploymentUpdateRequest{
		DeploymentId:            ref.GetId(),
		TargetId:                selector.TargetKey(ref),
		CandidateId:             candidateID,
		ManifestJson:            manifestJSON,
		CandidateReleaseDigest:  releaseDigest,
		CandidateSourceRevision: strings.TrimSpace(*uf.sourceRevision),
		DataCompatibility:       strings.TrimSpace(*uf.dataCompatibility),
	}
	if bundlePath != "" {
		sha, size, err := hashFile(bundlePath)
		if err != nil {
			return nil, fmt.Errorf("hash candidate bundle: %w", err)
		}
		req.CandidateBundlePath = bundlePath
		req.CandidateBundleSha256 = sha
		req.CandidateBundleSizeBytes = size
	}
	if req.DataCompatibility == "" {
		req.DataCompatibility = "unknown"
	}
	return req, nil
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
