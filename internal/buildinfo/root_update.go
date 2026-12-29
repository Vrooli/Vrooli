package buildinfo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/coreactivation"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/shell"
)

// EnrolledRootUpdate applies only to the canonical installed root executable,
// including an equivalent physical parent alias. Other CLI installs retain
// their existing atomic path. Missing/corrupt enrolled state is never disabled.
func EnrolledRootUpdate(destination string) (bool, error) {
	if runtime.GOOS != "linux" {
		return false, nil
	}
	home, canonical, err := canonicalRootTarget(destination)
	if err != nil || !canonical {
		return false, err
	}
	store, err := coreactivation.NewStore(home)
	if err != nil {
		return false, err
	}
	policy, exists, err := store.Enrollment()
	if err != nil {
		return false, err
	}
	return exists && policy.Enabled, nil
}

// RetainSuppressedRootBuild keeps a failed source build from causing repeated
// automatic compilation/activation, while leaving the prior CLI usable.
func RetainSuppressedRootBuild(destination, build string) (bool, error) {
	enrolled, err := EnrolledRootUpdate(destination)
	if err != nil || !enrolled {
		return false, err
	}
	home, _, err := canonicalRootTarget(destination)
	if err != nil {
		return false, err
	}
	store, err := coreactivation.NewStore(home)
	if err != nil {
		return false, err
	}
	r, exists, err := store.Current()
	if err != nil || !exists {
		return false, err
	}
	for _, failed := range r.FailedBuilds {
		if failed == build {
			_, _ = fmt.Fprintf(os.Stderr, "Root update build %s is suppressed after a failed trial; retaining the prior CLI.\n", build)
			return true, nil
		}
	}
	return false, nil
}

type rootUpdateOutput struct {
	data     bytes.Buffer
	overflow bool
}

var requestRootUpdateDetailedFn = RequestRootUpdateDetailed
var requestVerifiedRootRollbackFn = RequestVerifiedRootRollback

func (o *rootUpdateOutput) Write(p []byte) (int, error) {
	n := len(p)
	remaining := 8192 - o.data.Len()
	if len(p) > remaining {
		o.overflow = true
		p = p[:remaining]
	}
	_, _ = o.data.Write(p)
	return n, nil
}

// rootUpdateReceipt is the coordinator's bounded answer. A request refused
// before admission has no ID; newer coordinators then state their reason.
type rootUpdateReceipt struct {
	ID           string               `json:"id"`
	Phase        coreactivation.Phase `json:"phase"`
	FailureClass string               `json:"failure_class"`
	CandidateSHA string               `json:"candidate_sha256,omitempty"`
	Reason       string               `json:"reason,omitempty"`
}

// RootUpdateResult is the verified identity needed to request coordinator-owned
// recovery if publishing the matching executable receipts later fails.
type RootUpdateResult struct {
	ID           string
	CandidateSHA string
}

// RequestRootUpdate hands off to the independent installed coordinator. Its
// caller must release the root install lock first: admission uses operation ->
// install order and requalifies the frozen prior. The native worker survives a
// cancelled caller; this function neither resubmits nor reports acceptance as
// verification. A request that never reached admission is explained from the
// coordinator's stated reason and a local comparison of the two images.
func RequestRootUpdate(ctx context.Context, candidate, source string) error {
	_, err := RequestRootUpdateDetailed(ctx, candidate, source)
	return err
}

// RequestRootUpdateDetailed returns the verified coordinator identity while
// retaining RequestRootUpdate's error-only compatibility for existing callers.
func RequestRootUpdateDetailed(ctx context.Context, candidate, source string) (RootUpdateResult, error) {
	if ctx == nil {
		return RootUpdateResult{}, fmt.Errorf("root update context is required")
	}
	home, err := homeDirFn()
	if err != nil {
		return RootUpdateResult{}, err
	}
	worker, err := coreactivation.InstalledWatchdogPath(home)
	if err != nil {
		return RootUpdateResult{}, err
	}
	candidate, err = filepath.Abs(candidate)
	if err != nil {
		return RootUpdateResult{}, err
	}
	// The coordinator waits up to eight minutes for its admitted worker; give
	// it longer so this caller never kills it between admission and receipt.
	ctx, cancel := context.WithTimeout(ctx, 12*time.Minute)
	defer cancel()
	name, args := hostreqkit.InvokingUserCommand(worker, "--submit-enrolled-core-update", candidate, source)
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second
	var output rootUpdateOutput
	diagnostics := &shell.Tail{Limit: rootUpdateDiagnostics}
	cmd.Stdout = &output
	cmd.Stderr = diagnostics
	runErr := cmd.Run()
	if output.overflow {
		return RootUpdateResult{}, fmt.Errorf("root update receipt exceeded its bound; inspect `vrooli runtime update status --json`%s", coordinatorSaid(diagnostics))
	}
	if len(bytes.TrimSpace(output.data.Bytes())) == 0 {
		return RootUpdateResult{}, diagnoseRootRefusalFn(home, candidate, source, "", coordinatorSaid(diagnostics))
	}
	var receipt rootUpdateReceipt
	decoder := json.NewDecoder(bytes.NewReader(output.data.Bytes()))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&receipt); err != nil {
		return RootUpdateResult{}, fmt.Errorf("root update outcome is unresolved: the coordinator receipt is malformed; inspect `vrooli runtime update status --json`%s", coordinatorSaid(diagnostics))
	}
	if decoder.Decode(new(any)) != io.EOF {
		return RootUpdateResult{}, fmt.Errorf("root update returned an ambiguous receipt; inspect `vrooli runtime update status --json`%s", coordinatorSaid(diagnostics))
	}
	if receipt.ID == "" {
		reason := strings.TrimSpace(receipt.Reason)
		if reason == "" {
			reason = "the installed coordinator refused the request before admission"
		}
		return RootUpdateResult{}, diagnoseRootRefusalFn(home, candidate, source, reason, "")
	}
	if runErr != nil || receipt.Phase != coreactivation.Verified {
		return RootUpdateResult{}, fmt.Errorf("root update %s did not verify (phase=%s, failure=%s); inspect `vrooli runtime update status --json`%s", receipt.ID, receipt.Phase, receipt.FailureClass, coordinatorSaid(diagnostics))
	}
	if receipt.CandidateSHA != "" && !isSHA256(receipt.CandidateSHA) {
		return RootUpdateResult{}, fmt.Errorf("root update %s verified but did not return its candidate image identity; inspect `vrooli runtime update status --json`%s", receipt.ID, coordinatorSaid(diagnostics))
	}
	// Verified is recorded by the worker before its native unit and cgroup
	// retire. Wait outside publication locks so companion publication does
	// not race that final process exit.
	store, err := coreactivation.NewStore(home)
	if err != nil {
		return RootUpdateResult{}, err
	}
	retirement, cancelRetirement := context.WithTimeout(ctx, 90*time.Second)
	defer cancelRetirement()
	if err := waitRootUpdateRetirement(retirement, receipt.ID, func() (bool, error) {
		return store.ObserveVerifiedRetirement(retirement, receipt.ID)
	}, func() error {
		release, err := AcquireRebaselineTransition(retirement, home)
		if err != nil {
			return err
		}
		defer release()
		current, exists, err := store.Current()
		if err != nil {
			return err
		}
		if !exists || current.ID != receipt.ID || current.Phase != coreactivation.Verified {
			return fmt.Errorf("root update changed before native reconciliation")
		}
		name, args := hostreqkit.InvokingUserCommand(worker, "--reconcile-core-updates")
		cmd := exec.CommandContext(retirement, name, args...)
		cmd.WaitDelay = time.Second
		reconciliationDiagnostics := &shell.Tail{Limit: rootUpdateDiagnostics}
		cmd.Stderr = reconciliationDiagnostics
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("root update %s verified but native reconciliation failed: %w; resume the retained bundle%s", receipt.ID, err, coordinatorSaid(reconciliationDiagnostics))
		}
		return nil
	}); err != nil {
		return RootUpdateResult{}, err
	}
	// The installed watchdog's v1 submission receipt carries only the
	// operation ID, phase and failure class. Resolve the image from the
	// verified operation, never from the currently installed path alone.
	current, exists, err := store.Current()
	if err != nil {
		return RootUpdateResult{}, err
	}
	return verifiedRootUpdateResult(candidate, receipt, current, exists)
}

func verifiedRootUpdateResult(candidate string, receipt rootUpdateReceipt, current coreactivation.Record, exists bool) (RootUpdateResult, error) {
	if !exists || receipt.ID == "" || current.ID != receipt.ID || current.Phase != coreactivation.Verified || receipt.Phase != coreactivation.Verified || !isSHA256(current.CandidateSHA) {
		return RootUpdateResult{}, fmt.Errorf("root update %s identity or verified state changed", receipt.ID)
	}
	if receipt.CandidateSHA != "" && receipt.CandidateSHA != current.CandidateSHA {
		return RootUpdateResult{}, fmt.Errorf("root update %s receipt conflicts with the verified image", receipt.ID)
	}
	digest, err := fileSHA256(candidate)
	if err != nil {
		return RootUpdateResult{}, fmt.Errorf("verify root update %s candidate: %w", receipt.ID, err)
	}
	if digest != current.CandidateSHA {
		return RootUpdateResult{}, fmt.Errorf("root update %s verified a different candidate image", receipt.ID)
	}
	return RootUpdateResult{ID: current.ID, CandidateSHA: current.CandidateSHA}, nil
}

// RequestVerifiedRootRollback asks the installed coordinator to restore the
// exact prior image after post-verification receipt publication failed. The
// coordinator owns both the durable activation transition and native restore.
func RequestVerifiedRootRollback(ctx context.Context, update RootUpdateResult) error {
	if ctx == nil {
		return fmt.Errorf("verified root rollback context is required")
	}
	if strings.TrimSpace(update.ID) == "" || !isSHA256(update.CandidateSHA) {
		return fmt.Errorf("verified root rollback requires a coordinator ID and candidate image identity")
	}
	home, err := homeDirFn()
	if err != nil {
		return err
	}
	worker, err := coreactivation.InstalledWatchdogPath(home)
	if err != nil {
		return err
	}
	rollbackContext, cancel := context.WithTimeout(ctx, 12*time.Minute)
	defer cancel()
	name, args := hostreqkit.InvokingUserCommand(worker, "--rollback-verified-core-update", update.ID, update.CandidateSHA)
	cmd := exec.CommandContext(rollbackContext, name, args...)
	cmd.WaitDelay = time.Second
	var output rootUpdateOutput
	diagnostics := &shell.Tail{Limit: rootUpdateDiagnostics}
	cmd.Stdout = &output
	cmd.Stderr = diagnostics
	runErr := cmd.Run()
	if output.overflow || len(bytes.TrimSpace(output.data.Bytes())) == 0 {
		return fmt.Errorf("verified root rollback outcome is unresolved; inspect `vrooli runtime update status --json`%s", coordinatorSaid(diagnostics))
	}
	var receipt rootUpdateReceipt
	decoder := json.NewDecoder(bytes.NewReader(output.data.Bytes()))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&receipt); err != nil || decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("verified root rollback returned a malformed or ambiguous receipt; inspect `vrooli runtime update status --json`%s", coordinatorSaid(diagnostics))
	}
	if runErr != nil || receipt.ID != update.ID || receipt.Phase != coreactivation.FailedRestored || receipt.FailureClass != coreactivation.FailurePostVerificationPublication {
		return fmt.Errorf("root update %s prior-image rollback is not verified (phase=%s, failure=%s); inspect `vrooli runtime update status --json`%s", update.ID, receipt.Phase, receipt.FailureClass, coordinatorSaid(diagnostics))
	}
	store, err := coreactivation.NewStore(home)
	if err != nil {
		return err
	}
	current, exists, err := store.Current()
	if err != nil {
		return err
	}
	if !exists || current.ID != update.ID || current.CandidateSHA != update.CandidateSHA || current.Phase != coreactivation.FailedRestored || current.FailureClass != coreactivation.FailurePostVerificationPublication {
		return fmt.Errorf("root update %s rollback receipt does not match durable coordinator state; inspect `vrooli runtime update status --json`", update.ID)
	}
	return nil
}

func waitRootUpdateRetirement(ctx context.Context, id string, observe func() (bool, error), reconcile func() error) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	reconciled := false
	for {
		released, err := observe()
		if err != nil {
			return err
		}
		if released {
			return nil
		}
		if !reconciled {
			if err := reconcile(); err != nil {
				return err
			}
			reconciled = true
			continue
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("root update %s verified but its native worker has not retired: %w; resume the retained bundle", id, ctx.Err())
		case <-ticker.C:
		}
	}
}

const rootUpdateDiagnostics = 2 << 10

// coordinatorSaid adds the coordinator's own error text to a report that has no
// structured reason.
func coordinatorSaid(diagnostics *shell.Tail) string {
	text := strings.TrimSpace(diagnostics.String())
	if text == "" {
		return ""
	}
	return "\ncoordinator: " + text
}

var diagnoseRootRefusalFn = diagnoseRootRefusal

// rootRebaselineRemedy is addressed to whoever ran the install, which is
// often an agent: crossing a stored-format change is the operator's decision.
func rootRebaselineRemedy(source string) string {
	return "The serving CLI cannot be relied on to read state this candidate writes, so it cannot activate with automatic rollback.\n" +
		"Operator decision required: review the changes above, then run `make rebaseline` in " + source + " from your own terminal. " +
		"Agents must not run the terminal confirmation. Run `make rebaseline-dry-run`, fix failures and rerun before asking the operator. Report the rehearsal result and any remaining blockers."
}

// diagnoseRootRefusal explains a request that produced no verified
// operation. It compares the two images itself, so a state-contract refusal
// names its owners even when an older coordinator states no reason. Without
// a stated reason and without a contract difference the outcome is reported
// as unresolved, never as a refusal: the coordinator may have been
// interrupted after admission.
func diagnoseRootRefusal(home, candidate, source, reason, diagnostics string) error {
	probe, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	unresolved := fmt.Errorf("root update outcome is unresolved: the installed coordinator returned no receipt; inspect `vrooli runtime update status --json`%s", diagnostics)
	refused := func() error {
		if reason == "" {
			return unresolved
		}
		return fmt.Errorf("root update refused: %s", reason)
	}
	bin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		return refused()
	}
	serving := filepath.Join(bin, "vrooli")
	servingIdentity, servingErr := coreactivation.ProbeRootIdentity(probe, serving)
	candidateIdentity, candidateErr := coreactivation.ProbeRootIdentity(probe, candidate)
	if servingErr != nil || candidateErr != nil {
		return refused()
	}
	qualification := coreactivation.QualifyRollbackImages(probe, servingIdentity, candidateIdentity, serving, candidate)
	if qualification == nil {
		return refused()
	}
	if !errors.Is(qualification, coreactivation.ErrStateContractChanged) {
		// Admission cannot accept this pair, so the coordinator refused it.
		return fmt.Errorf("root update refused: %w", coreactivation.ExplainRollbackRefusal(probe, qualification, serving, candidate))
	}
	changes := reason
	if !strings.Contains(reason, "\n  - ") {
		changes = coreactivation.ExplainRollbackRefusal(probe, qualification, serving, candidate).Error()
	}
	return fmt.Errorf("root update refused: %s\n%s", changes, rootRebaselineRemedy(source))
}
