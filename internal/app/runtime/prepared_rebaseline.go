package runtimeapp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/coreactivation"
	"github.com/vrooli/vrooli/internal/rebaselineprogress"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
)

// This file owns the durable root rebaseline lifecycle: state and lock paths,
// progress and watchdog locators, rollback qualification and retained prior
// images, pause/restore state, prepared bundle binding, and completion and
// retirement order. Keep command routing, candidate admission, metrics, and
// presentation outside this source contract.

func preparedRebaselineProgressPath(transitions string) string {
	return filepath.Join(transitions, "progress.json")
}

type preparedRebaselineStatePaths struct {
	transitions string
	progress    string
	lock        string
}

func preparedRebaselineStatePathsForHome(home string) (preparedRebaselineStatePaths, error) {
	stateDir, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState)
	if err != nil {
		return preparedRebaselineStatePaths{}, err
	}
	transitions := filepath.Join(stateDir, "root-rebaseline")
	return preparedRebaselineStatePaths{
		transitions: transitions,
		progress:    preparedRebaselineProgressPath(transitions),
		lock:        filepath.Join(transitions, "transition.lock"),
	}, nil
}

const rebaselineReceiptSchemaVersion = 1

// rebaselineReceipt is audit evidence retained beside the prior images. It is
// never read back as authority.
type rebaselineReceipt struct {
	SchemaVersion         int      `json:"schema_version"`
	ID                    string   `json:"id"`
	CreatedUnixNano       int64    `json:"created_unix_nano"`
	Source                string   `json:"source"`
	ServingSHA            string   `json:"serving_sha256"`
	ServingBuild          string   `json:"serving_build_identity"`
	ServingContract       string   `json:"serving_state_contract"`
	ServingHomeContract   string   `json:"serving_runtime_home_contract"`
	WatchdogSHA           string   `json:"watchdog_sha256,omitempty"`
	UnitSHA               string   `json:"supervisor_unit_sha256,omitempty"`
	CandidateSHA          string   `json:"candidate_sha256"`
	CandidateBuild        string   `json:"candidate_build_identity"`
	CandidateContract     string   `json:"candidate_state_contract"`
	CandidateHomeContract string   `json:"candidate_runtime_home_contract"`
	RuntimeHomeChanged    bool     `json:"runtime_home_changed"`
	Changes               []string `json:"changes"`
}

// pause atomically records the restore intent with the disabled enrollment.
// A concurrent operator decision supersedes the observed record.
func (e rebaselineEffects) pause(ctx context.Context, home string) error {
	enrollment, exists, err := e.enrollment(home)
	if err != nil {
		return err
	}
	if !exists || !enrollment.Enabled {
		return nil
	}
	return e.compareEnrollment(ctx, home, enrollment, false, true)
}

// qualifyAndRetain qualifies the actual images, obtains the operator
// decision and retains the prior baseline. Nothing on the serving path
// changes before it returns.
func (e rebaselineEffects) qualifyAndRetain(ctx context.Context, home string, layout coreactivation.Layout, transitions string, request RebaselineRequest, servingSHA, candidateSHA, watchdogSHA string, candidate *cliv1.CliVersion, continuing bool, attempt *rootAttempt) (string, error) {
	serving, err := e.probeIdentity(ctx, layout.Executable)
	if err != nil {
		return "", fmt.Errorf("serving root CLI identity: %w", err)
	}
	qualification := e.qualify(ctx, serving, candidate, layout.Executable, request.Candidate)
	if qualification == nil {
		// Identical formats mean nothing changed, so every coordinator accepts
		// the record and a transition is unnecessary. A compatible but
		// *different* manifest is decided by the installed coordinator's own
		// rule, which this build cannot evaluate (an older coordinator may be
		// stricter, as when a rule itself changes). Delegating on our judgement
		// would install through a coordinator that refuses, so that case takes
		// the forced route, which replaces the coordinator.
		if !request.Forced {
			if continuing || serving.GetPersistentStateContractSha256() == candidate.GetPersistentStateContractSha256() {
				return "", nil
			}
			if enrollment, exists, err := e.enrollment(home); err == nil && exists && enrollment.Enabled {
				return "", fmt.Errorf("%w; activate it with `make install`, which keeps automatic rollback", ErrRebaselineNotRequired)
			}
			return "", fmt.Errorf("%w; `make install` installs it directly because automatic root updates are not enrolled", ErrRebaselineNotRequired)
		}
		// Forced: the caller already decided, so the transition proceeds.
	} else if errors.Is(qualification, coreactivation.ErrRuntimeHomeContractChanged) {
		// The operator-gated plan presents state-owner changes and runtime-home
		// authority digests before any host mutation.
	} else if !errors.Is(qualification, coreactivation.ErrStateContractChanged) {
		return "", fmt.Errorf("root rebaseline cannot review this compatibility blocker: %w", coreactivation.ExplainRollbackRefusal(ctx, qualification, layout.Executable, request.Candidate))
	}
	attempt.identities(serving.GetPersistentStateContractSha256(), candidate.GetPersistentStateContractSha256())
	attempt.attributeLater(layout.Executable, request.Candidate)
	qualificationKind := "state_contract_changed"
	if errors.Is(qualification, coreactivation.ErrRuntimeHomeContractChanged) {
		qualificationKind = "runtime_home_contract_changed"
	}
	attempt.event("qualification", qualificationKind)
	var token [8]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", err
	}
	now := e.now()
	receipt := rebaselineReceipt{
		SchemaVersion: rebaselineReceiptSchemaVersion, ID: now.UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(token[:]),
		CreatedUnixNano: now.UnixNano(), Source: request.Source,
		ServingSHA: servingSHA, ServingBuild: serving.GetBuildIdentity(), ServingContract: serving.GetPersistentStateContractSha256(),
		CandidateSHA: candidateSHA, CandidateBuild: candidate.GetBuildIdentity(), CandidateContract: candidate.GetPersistentStateContractSha256(),
		ServingHomeContract: serving.GetRuntimeHomeContractSha256(), CandidateHomeContract: candidate.GetRuntimeHomeContractSha256(),
		RuntimeHomeChanged: errors.Is(qualification, coreactivation.ErrRuntimeHomeContractChanged),
		Changes:            e.explain(ctx, layout.Executable, request.Candidate),
	}
	if err := e.verifyPrivateCandidate(ctx, request.Candidate, candidateSHA); err != nil {
		return "", err
	}
	dir := filepath.Join(transitions, receipt.ID)
	confirmed, err := request.Confirm(RebaselinePlan{RuntimeHomeChanged: errors.Is(qualification, coreactivation.ErrRuntimeHomeContractChanged), ServingSHA: servingSHA, CandidateSHA: candidateSHA, WatchdogSHA: watchdogSHA, ServingBuild: receipt.ServingBuild, ServingContract: receipt.ServingContract, ServingRuntimeHomeContract: serving.GetRuntimeHomeContractSha256(), CandidateBuild: receipt.CandidateBuild, CandidateContract: receipt.CandidateContract, CandidateRuntimeHomeContract: candidate.GetRuntimeHomeContractSha256(), Changes: receipt.Changes, RetainedDir: dir})
	if err != nil {
		return "", err
	}
	if !confirmed {
		return "", fmt.Errorf("root rebaseline cancelled; nothing was changed")
	}
	if err := e.verifyPrivateCandidate(ctx, request.Candidate, candidateSHA); err != nil {
		return "", err
	}
	if _, err := config.EnsureOwnedDir(dir); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	retained, err := retainRebaselineFile(layout.Executable, filepath.Join(dir, "vrooli"))
	if err != nil || retained != servingSHA {
		return "", fmt.Errorf("retain serving root CLI: %w", errors.Join(err, errors.New("retained bytes must match the observed serving image")))
	}
	if worker, err := coreactivation.InstalledWatchdogPath(home); err == nil {
		if receipt.WatchdogSHA, err = retainRebaselineFile(worker, filepath.Join(dir, "vrooli-watchdog")); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("retain serving watchdog: %w", err)
		}
	}
	if receipt.UnitSHA, err = retainRebaselineFile(layout.UnitPath, filepath.Join(dir, layout.UnitName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("retain supervisor unit: %w", err)
	}
	data, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return "", err
	}
	return dir, config.WriteOwnedFileDurable(filepath.Join(dir, "receipt.json"), append(data, '\n'), 0o600)
}

func retainRebaselineFile(source, destination string) (string, error) {
	const limit = 1 << 30
	info, err := os.Lstat(source)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return "", fmt.Errorf("%s is not a bounded regular file", source)
	}
	in, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer in.Close()
	opened, err := in.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return "", fmt.Errorf("%s changed while opening", source)
	}
	var digest string
	err = config.WriteOwnedFileDurableStream(destination, 0o700, func(out io.Writer) error {
		hash := sha256.New()
		n, err := io.Copy(io.MultiWriter(out, hash), io.LimitReader(in, limit+1))
		if err != nil {
			return err
		}
		if n > limit {
			return fmt.Errorf("%s exceeded the copy bound", source)
		}
		digest = hex.EncodeToString(hash.Sum(nil))
		return nil
	})
	return digest, err
}

// pauseInEffect reads only the enrollment owner's atomic intent.
func (e rebaselineEffects) pauseInEffect(home string) bool {
	enrollment, exists, err := e.enrollment(home)
	return err == nil && exists && !enrollment.Enabled && enrollment.RebaselinePaused
}

// restore re-enables automatic updates when this transition disabled them.
// Enrollment is the only owner of pause intent, so there is no marker to clear.
func (e rebaselineEffects) restore(ctx context.Context, home string, progress io.Writer) error {
	enrollment, exists, err := e.enrollment(home)
	if err != nil {
		return err
	}
	if !exists || !e.pauseInEffect(home) {
		return nil
	}
	if err := e.compareEnrollment(ctx, home, enrollment, true, false); err != nil {
		if errors.Is(err, errEnrollmentSuperseded) {
			_, _ = fmt.Fprintln(progress, "   enrollment was changed after the rebaseline paused it; leaving it as the operator set it")
			return nil
		}
		return err
	}
	return nil
}

func preparedRebaselineWatchdogPath(transitions string) string {
	return filepath.Join(transitions, "watchdog-pending")
}

func preparedBundleRecoveryOperations() (func(string, string, string) (string, error), func(string, string) error) {
	return cliinstall.RetainRebaselineBundle, cliinstall.RemoveRebaselineBundle
}

func readPreparedRebaselineProgress(path string) (*rebaselineprogress.Progress, error) {
	return rebaselineprogress.Read(path)
}

func validatePreparedRebaselineProgress(progress *rebaselineprogress.Progress, candidateSHA, bundleSHA, source string, hasRecoveryCallback bool) error {
	if progress == nil || progress.Complete {
		return nil
	}
	if progress.Candidate != candidateSHA || progress.Bundle != bundleSHA || (progress.SourceRoot != "" && progress.SourceRoot != source) || (progress.Bundle != "" && !hasRecoveryCallback) {
		return fmt.Errorf("an unfinished rebaseline belongs to another candidate or bundle; resume the original prepared bundle before starting another transition")
	}
	return nil
}

func preparedProgressIncomplete(progress *rebaselineprogress.Progress) bool {
	return progress != nil && !progress.Complete
}

func preparedProgressAllowsRollbackQualification(progress *rebaselineprogress.Progress) bool {
	return progress == nil || progress.Complete
}

func preparedProgressContinuesCandidate(progress *rebaselineprogress.Progress, candidateSHA string) bool {
	return preparedProgressIncomplete(progress) && progress.Candidate == candidateSHA
}

func preparedProgressMatchesWatchdog(progress *rebaselineprogress.Progress, watchdogSHA string) bool {
	return !preparedProgressIncomplete(progress) || progress.Watchdog == watchdogSHA
}

func preparedProgressWatchdog(progress *rebaselineprogress.Progress) string {
	if progress == nil {
		return ""
	}
	return progress.Watchdog
}

func newPreparedRebaselineProgress(candidateSHA, watchdogSHA, bundleSHA, source string) rebaselineprogress.Progress {
	return rebaselineprogress.Progress{Version: rebaselineprogress.Version, Candidate: candidateSHA, Watchdog: watchdogSHA, Bundle: bundleSHA, SourceRoot: source}
}

func restorePreparedRebaselineWatchdog(
	ctx context.Context,
	e rebaselineEffects,
	progress *rebaselineprogress.Progress,
	pending, snapshot, staged, source string,
) error {
	_, pendingErr := os.Lstat(pending)
	if preparedProgressIncomplete(progress) && pendingErr == nil {
		if snapshot != "" {
			snapshotSHA, err := e.imageDigest(ctx, snapshot)
			if err != nil || snapshotSHA != preparedProgressWatchdog(progress) {
				return fmt.Errorf("watchdog changed from the prepared snapshot: %w", errors.Join(err, errors.New("qualified digest differs")))
			}
		}
		if _, err := retainRebaselineFile(pending, staged); err != nil {
			return fmt.Errorf("restore pending watchdog: %w", err)
		}
		return nil
	}
	if pendingErr != nil && !errors.Is(pendingErr, os.ErrNotExist) {
		return fmt.Errorf("inspect pending watchdog: %w", pendingErr)
	}
	if snapshot != "" {
		if _, err := os.Lstat(snapshot); err == nil {
			if _, err := retainRebaselineFile(snapshot, staged); err != nil {
				return fmt.Errorf("restore qualified watchdog snapshot: %w", err)
			}
			return nil
		} else if errors.Is(err, os.ErrNotExist) {
			if err := e.buildWatchdog(source, staged); err != nil {
				return fmt.Errorf("build the watchdog for this candidate: %w", err)
			}
			if _, err := retainRebaselineFile(staged, snapshot); err != nil {
				return fmt.Errorf("retain qualified watchdog snapshot: %w", err)
			}
			return nil
		} else {
			return err
		}
	}
	if err := e.buildWatchdog(source, staged); err != nil {
		return fmt.Errorf("build the watchdog for this candidate: %w", err)
	}
	return nil
}

func selectPreparedRebaselineWatchdog(bundleDir, manifest string, progress *rebaselineprogress.Progress, pending, snapshot string) (string, string, error) {
	if progress != nil && !progress.Complete {
		if _, err := os.Stat(pending); err == nil {
			return snapshot, progress.Watchdog, nil
		} else if !os.IsNotExist(err) {
			return "", "", err
		}
	}
	if manifest == "" {
		return "", "", fmt.Errorf("rebaseline requires a prepared bundle with its watchdog; run make rebaseline")
	}
	digest, err := cliinstall.PreparedBundleWatchdogSHA(bundleDir, manifest)
	if err != nil {
		return "", "", fmt.Errorf("inspect prepared watchdog: %w", err)
	}
	if digest == "" {
		return "", "", fmt.Errorf("this older prepared bundle does not bind its watchdog; prepare a new bundle with make rebaseline")
	}
	if progress != nil && !progress.Complete && progress.Watchdog != digest {
		return "", "", fmt.Errorf("prepared watchdog differs from the unfinished rebaseline")
	}
	return filepath.Join(bundleDir, "vrooli-watchdog"), digest, nil
}

// preparePreparedRebaselineRecovery records authority and intent only after
// retaining the exact prepared bundle and watchdog. The progress record is
// the recovery point, so it is written last.
type preparedRebaselineRecoveryPreparation struct {
	BundleDir               string
	RecoveryProgressWritten bool
}

func preparePreparedRebaselineRecovery(
	ctx context.Context,
	e rebaselineEffects,
	request RebaselineRequest,
	home string,
	admission RebaselineAdmission,
	originalCandidate, bundleSHA, stagedWatchdog, pendingWatchdog, progressPath string,
	watchdogSHA string,
	record rebaselineprogress.Progress,
) (preparedRebaselineRecoveryPreparation, error) {
	prepared := preparedRebaselineRecoveryPreparation{}
	var err error
	if bundleSHA != "" {
		prepared.BundleDir, err = e.retainBundle(home, filepath.Dir(originalCandidate), bundleSHA)
		if err != nil {
			return prepared, fmt.Errorf("retain prepared recovery bundle: %w", err)
		}
	}
	retainedWatchdogSHA, err := retainRebaselineFile(stagedWatchdog, pendingWatchdog)
	if err != nil || retainedWatchdogSHA != watchdogSHA {
		return prepared, fmt.Errorf("retain pending watchdog: %w", errors.Join(err, errors.New("qualified watchdog snapshot must match")))
	}
	if err := rebaselineprogress.Write(progressPath, record); err != nil {
		return prepared, fmt.Errorf("record rebaseline progress: %w", err)
	}
	prepared.RecoveryProgressWritten = true
	return prepared, nil
}

// completePreparedRebaselineRecovery makes completion durable before removing
// the retained bundle. A failed progress write leaves the bundle available to
// resume; failed cleanup leaves a completed record for safe later retirement.
func completePreparedRebaselineRecovery(e rebaselineEffects, home, bundleSHA, progressPath string, record rebaselineprogress.Progress) (bool, error) {
	record.Complete = true
	if err := rebaselineprogress.Write(progressPath, record); err != nil {
		return false, fmt.Errorf("record completed transition: %w", err)
	}
	if bundleSHA == "" {
		return true, nil
	}
	return true, e.removeBundle(home, bundleSHA)
}

// preparedRebaselineTransaction contains the compatibility-sensitive effect
// order for a prepared root transition. Presentation and telemetry are
// callbacks so their implementations remain outside the persisted-state
// source owner.
type preparedRebaselineTransaction struct {
	preparedRebaselinePlan
	ctx            context.Context
	e              rebaselineEffects
	home           string
	progress       io.Writer
	attemptEvent   func(string, string)
	stepMessage    func(string)
	retirementWarn func(error)
	refuse         func(error) error
	fail           func(step string, cause error, recoveryBundle, retained string, recoveryProgressWritten bool) error
}

type preparedRebaselinePlan struct {
	request           RebaselineRequest
	candidate         *cliv1.CliVersion
	candidateSHA      string
	servingSHA        string
	watchdogSHA       string
	originalCandidate string
	stagedWatchdog    string
	pendingWatchdog   string
	progressPath      string
	layout            coreactivation.Layout
	admission         RebaselineAdmission
	finishing         bool
	retained          string
}
