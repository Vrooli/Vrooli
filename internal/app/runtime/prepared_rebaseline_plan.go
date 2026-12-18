package runtimeapp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/vrooli/vrooli/internal/coreactivation"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
)

// preparePreparedRebaselinePlan owns interpretation of durable progress and
// the decisions that select qualification, watchdog recovery and continuation.
// Refusal text, progress output and attempt telemetry are supplied by callers.
func preparePreparedRebaselinePlan(input preparedRebaselineRunInput) (preparedRebaselinePlan, error) {
	ctx, e, home := input.ctx, input.effects, input.home
	statePaths, err := preparedRebaselineStatePathsForHome(home)
	if err != nil {
		return preparedRebaselinePlan{}, input.refuse(err)
	}
	transitions, work := statePaths.transitions, input.paths.work
	originalCandidate := input.paths.originalCandidate
	progressPath := statePaths.progress
	layout, request, candidate := input.layout, input.request, input.candidate
	candidateSHA, servingSHA := input.candidateSHA, input.servingSHA
	attemptEvent := input.telemetry.attemptEvent
	progressMessage, retentionCompleted := input.telemetry.progressMessage, input.telemetry.retentionCompleted
	attempt, refuse := input.attempt, input.refuse
	plan := preparedRebaselinePlan{
		request: request, candidate: candidate, candidateSHA: candidateSHA, servingSHA: servingSHA,
		originalCandidate: originalCandidate, progressPath: progressPath,
		layout: layout, finishing: servingSHA == candidateSHA,
	}
	progressState, err := readPreparedRebaselineProgress(progressPath)
	if err != nil {
		return plan, refuse(err)
	}
	enrollment, exists, err := e.enrollment(home)
	if err != nil {
		return plan, refuse(fmt.Errorf("read root update enrollment: %w", err))
	}
	paused := exists && !enrollment.Enabled && enrollment.RebaselinePaused
	if request.BundleSHA != "" && request.AfterActivation == nil {
		return plan, refuse(fmt.Errorf("prepared rebaseline requires its companion publication; resume the prepared bundle"))
	}
	if err := validatePreparedRebaselineProgress(progressState, candidateSHA, request.BundleSHA, request.Source, request.AfterActivation != nil); err != nil {
		return plan, refuse(err)
	}
	if !paused && preparedProgressAllowsRollbackQualification(progressState) {
		serving, probeErr := e.probeIdentity(ctx, layout.Executable)
		if probeErr != nil {
			return plan, refuse(fmt.Errorf("serving root CLI identity: %w", probeErr))
		}
		// Same rule as the forced path: only identical manifests are provably
		// acceptable to the installed coordinator; a compatible but different
		// manifest takes the forced route.
		qualification := e.qualify(ctx, serving, candidate, layout.Executable, originalCandidate)
		if !request.Forced && qualification == nil &&
			serving.GetPersistentStateContractSha256() == candidate.GetPersistentStateContractSha256() {
			if exists && enrollment.Enabled {
				return plan, refuse(fmt.Errorf("%w; activate it with `make install`, which keeps automatic rollback", ErrRebaselineNotRequired))
			}
			return plan, refuse(fmt.Errorf("%w; `make install` installs it directly because automatic root updates are not enrolled", ErrRebaselineNotRequired))
		}
	}
	if request.RequireTransitionCaller != nil {
		if err := request.RequireTransitionCaller(); err != nil {
			return plan, refuse(err)
		}
	}
	plan.stagedWatchdog = filepath.Join(work, "vrooli-watchdog")
	plan.pendingWatchdog = preparedRebaselineWatchdogPath(transitions)
	selectedWatchdog, expectedWatchdog, err := e.selectWatchdog(filepath.Dir(originalCandidate), request.BundleSHA, progressState, plan.pendingWatchdog, request.WatchdogSnapshot)
	if err != nil {
		return plan, refuse(err)
	}
	request.WatchdogSnapshot = selectedWatchdog
	plan.request = request
	if err := restorePreparedRebaselineWatchdog(ctx, e, progressState, plan.pendingWatchdog, request.WatchdogSnapshot, plan.stagedWatchdog, request.Source); err != nil {
		return plan, refuse(err)
	}
	watchdogSHA, err := e.imageDigest(ctx, plan.stagedWatchdog)
	if err != nil {
		return plan, refuse(err)
	}
	if expectedWatchdog != "" && watchdogSHA != expectedWatchdog {
		return plan, refuse(fmt.Errorf("watchdog does not match the prepared bundle or unfinished rebaseline"))
	}
	if !preparedProgressMatchesWatchdog(progressState, watchdogSHA) {
		return plan, refuse(fmt.Errorf("watchdog differs from the unfinished rebaseline; restore the original qualified watchdog before resuming"))
	}
	if err := e.probeWorker(ctx, plan.stagedWatchdog, candidate, originalCandidate); err != nil {
		return plan, refuse(fmt.Errorf("the watchdog built from %s does not match the candidate's contract (rebuild the candidate from the same checkout): %w", request.Source, err))
	}
	if actual, err := e.imageDigest(ctx, plan.stagedWatchdog); err != nil || actual != watchdogSHA {
		return plan, refuse(fmt.Errorf("watchdog image changed during qualification: %w", errors.Join(err, errors.New("qualified bytes must match the staged image"))))
	}
	plan.watchdogSHA = watchdogSHA
	var retained string
	switch {
	case plan.finishing:
		attemptEvent("recovery", "resumed")
		progressMessage("The candidate already serves; finishing its rebaseline.")
	case e.pauseInEffect(home) || preparedProgressContinuesCandidate(progressState, candidateSHA):
		retained, err = e.qualifyAndRetain(ctx, home, layout, transitions, request, servingSHA, candidateSHA, watchdogSHA, candidate, true, attempt)
	default:
		retained, err = e.qualifyAndRetain(ctx, home, layout, transitions, request, servingSHA, candidateSHA, watchdogSHA, candidate, false, attempt)
	}
	if err != nil {
		return plan, refuse(err)
	}
	if retained != "" {
		retentionCompleted(retained)
	}
	if err := e.verifyPrivateCandidate(ctx, request.Candidate, candidateSHA); err != nil {
		return plan, refuse(err)
	}
	plan.retained = retained
	plan.admission = RebaselineAdmission{CandidateSHA: candidateSHA, WatchdogSHA: watchdogSHA}
	return plan, nil
}

type preparedRebaselineRunInput struct {
	ctx          context.Context
	effects      rebaselineEffects
	home         string
	paths        preparedRebaselinePaths
	layout       coreactivation.Layout
	request      RebaselineRequest
	candidate    *cliv1.CliVersion
	candidateSHA string
	servingSHA   string
	attempt      *rootAttempt
	progress     io.Writer
	telemetry    preparedRebaselineTelemetry
	refuse       func(error) error
	fail         func(step string, cause error, recoveryBundle, retained string, recoveryProgressWritten bool) error
}

type preparedRebaselinePaths struct {
	work              string
	originalCandidate string
}

type preparedRebaselineTelemetry struct {
	attemptEvent       func(string, string)
	progressMessage    func(string)
	stepMessage        func(string)
	retirementWarn     func(error)
	retentionCompleted func(string)
}

func runPreparedRebaseline(input preparedRebaselineRunInput) (RebaselineResult, error) {
	plan, err := preparePreparedRebaselinePlan(input)
	if err != nil {
		return RebaselineResult{}, err
	}
	return (preparedRebaselineTransaction{
		preparedRebaselinePlan: plan,
		ctx:                    input.ctx, e: input.effects, home: input.home, progress: input.progress,
		attemptEvent: input.telemetry.attemptEvent, stepMessage: input.telemetry.stepMessage,
		retirementWarn: input.telemetry.retirementWarn, refuse: input.refuse, fail: input.fail,
	}).run()
}

func (tx preparedRebaselineTransaction) run() (RebaselineResult, error) {
	e, request, ctx := tx.e, tx.request, tx.ctx
	record := newPreparedRebaselineProgress(tx.candidateSHA, tx.watchdogSHA, request.BundleSHA, request.Source)
	if request.BeforeEffects != nil {
		if err := request.BeforeEffects(ctx, tx.admission); err != nil {
			return RebaselineResult{}, tx.refuse(fmt.Errorf("rebaseline authority for qualified images: %w", err))
		}
	}
	prepared, err := preparePreparedRebaselineRecovery(ctx, e, request, tx.home, tx.admission, tx.originalCandidate, request.BundleSHA, tx.stagedWatchdog, tx.pendingWatchdog, tx.progressPath, tx.watchdogSHA, record)
	recoveryBundle, recoveryProgressWritten := prepared.BundleDir, prepared.RecoveryProgressWritten
	if err != nil {
		return RebaselineResult{}, tx.fail("record rebaseline intent", err, recoveryBundle, tx.retained, recoveryProgressWritten)
	}
	var releaseRoot, releaseWatchdog func()
	defer func() {
		if releaseRoot != nil {
			releaseRoot()
		}
		if releaseWatchdog != nil {
			releaseWatchdog()
		}
	}()
	steps := []struct {
		name  string
		stage string
		run   func() error
	}{
		{"pause automatic root updates", "pause", func() error {
			if tx.finishing {
				return nil
			}
			return e.pause(ctx, tx.home)
		}},
		{"fence concurrent root changes", "fence", func() error {
			var err error
			releaseWatchdog, err = e.lockWatchdog(ctx, tx.home)
			if err != nil {
				return err
			}
			releaseRoot, err = e.lockRoot(ctx, tx.layout.Executable)
			if err != nil {
				return err
			}
			if err := e.guardLocked(ctx, tx.home); err != nil {
				return err
			}
			actual, err := e.imageDigest(ctx, tx.layout.Executable)
			if err != nil {
				return err
			}
			if actual != tx.servingSHA {
				return fmt.Errorf("installed image differs from expected serving image: expected %s, observed %s", tx.servingSHA, actual)
			}
			return nil
		}},
		{"install the candidate root CLI", "install", func() error {
			if tx.finishing {
				return nil
			}
			if err := e.verifyPrivateCandidate(ctx, request.Candidate, tx.candidateSHA); err != nil {
				return err
			}
			if err := e.installRoot(request.Candidate, tx.layout.Executable, tx.servingSHA); err != nil {
				return err
			}
			installed, err := e.imageDigest(ctx, tx.layout.Executable)
			if err != nil {
				return fmt.Errorf("verify installed root CLI digest: %w", err)
			}
			if installed != tx.candidateSHA {
				return fmt.Errorf("installed root CLI is not the qualified candidate image: expected SHA-256 %s, observed %s", tx.candidateSHA, installed)
			}
			return nil
		}},
		{"publish the watchdog built for this candidate", "watchdog", func() error {
			return e.publishWatchdog(ctx, tx.home, tx.stagedWatchdog, tx.watchdogSHA)
		}},
		{"restart the runtime supervisor on the new image", "supervisor", func() error {
			quick, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			if e.waitServing(quick, tx.home, tx.candidateSHA, tx.candidate.GetBuildIdentity()) == nil {
				return nil // already serving the candidate with a fresh lease
			}
			return e.converge(ctx, tx.home, request.Source, tx.layout.Executable)
		}},
		{"verify the serving image and a fresh supervisor lease", "verify", func() error {
			verify, cancel := context.WithTimeout(ctx, 3*time.Minute)
			defer cancel()
			return e.waitServing(verify, tx.home, tx.candidateSHA, tx.candidate.GetBuildIdentity())
		}},
		{"publish companions for the serving root", "companions", func() error {
			if request.AfterActivation == nil {
				return nil
			}
			actual, err := e.imageDigest(ctx, tx.layout.Executable)
			if err != nil {
				return err
			}
			if actual != tx.candidateSHA {
				return fmt.Errorf("installed root changed before companion publication")
			}
			return request.AfterActivation(ctx, RebaselineRecovery{Admission: tx.admission, BundleDir: recoveryBundle})
		}},
		{"restore automatic root updates", "restore", func() error {
			releaseRoot()
			releaseRoot = nil
			releaseWatchdog()
			releaseWatchdog = nil
			return e.restore(ctx, tx.home, tx.progress)
		}},
	}
	for _, step := range steps {
		tx.attemptEvent(step.stage, "started")
		tx.stepMessage(step.name)
		if err := ctx.Err(); err != nil {
			tx.attemptEvent(step.stage, "failed")
			return RebaselineResult{}, tx.fail(step.name, err, recoveryBundle, tx.retained, recoveryProgressWritten)
		}
		if err := step.run(); err != nil {
			tx.attemptEvent(step.stage, "failed")
			return RebaselineResult{}, tx.fail(step.name, err, recoveryBundle, tx.retained, recoveryProgressWritten)
		}
		tx.attemptEvent(step.stage, "completed")
	}
	enrollment, exists, err := e.enrollment(tx.home)
	if err != nil {
		return RebaselineResult{}, tx.fail("read final enrollment", err, recoveryBundle, tx.retained, recoveryProgressWritten)
	}
	completed, err := completePreparedRebaselineRecovery(e, tx.home, request.BundleSHA, tx.progressPath, record)
	if err != nil && !completed {
		return RebaselineResult{}, tx.fail("record completed transition", err, recoveryBundle, tx.retained, recoveryProgressWritten)
	}
	if err != nil {
		tx.retirementWarn(err)
	}
	return RebaselineResult{
		Build: tx.candidate.GetBuildIdentity(), Contract: tx.candidate.GetPersistentStateContractSha256(),
		RetainedDir: tx.retained, Enrolled: exists && enrollment.Enabled, Finished: tx.finishing,
	}, nil
}
