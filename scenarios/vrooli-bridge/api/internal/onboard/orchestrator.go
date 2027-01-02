package onboard

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
	"vrooli-bridge/internal/onboarding"
)

// runOnboarding is the server-owned orchestration for one op, driven on a
// detached, op-scoped context so it survives client disconnect. It is the SOLE
// writer of the op's state after Start, so every transition is a plain
// read-modify-write with no locking beyond the repository. Cancel cancels this
// context; the goroutine observes it at each phase boundary and drives the op to
// CANCELLED. Every phase and every bootstrap marker is persisted as an
// append-only step event, so a re-attaching client reads the exact progress.
//
// SECRETS: in.Password rides into ssh.FirstTouch (which zeroes it); the pairing
// code is issued here, injected over stdin by the driver, and zeroed the instant
// RunBootstrap returns. Neither is ever written to the op row, an event, or a
// log.
func (s *service) runOnboarding(ctx context.Context, opID string, in StartInput) {
	defer s.coord.releaseOp(opID)

	var seq uint64

	// ---- Phase: SSH_SETUP ----
	s.transition(ctx, opID, StateSSHSetup)
	s.emit(ctx, opID, &seq, StepSSHSetup, StepStatusStarted, "establishing passwordless SSH")
	conn, err := s.driver.FirstTouch(ctx, FirstTouchParams{
		Host: in.Host, Port: in.Port, User: in.User, Password: in.Password, KeyName: in.SSHKeyName,
		ProvisionSudo: in.ProvisionSudo,
	})
	if err != nil {
		if s.cancelled(ctx) {
			s.finishCancelled(ctx, opID, &seq)
			return
		}
		s.emit(ctx, opID, &seq, StepSSHSetup, StepStatusFailed, err.Error())
		s.finishFailed(ctx, opID, &seq, FailureSSHSetup, 0, err.Error(), "")
		return
	}
	if s.linker != nil {
		if err := s.linker.RecordCorrelatedTrust(ctx, correlationForOp(ctx, s.repo, opID), conn); err != nil {
			s.finishFailed(ctx, opID, &seq, FailureSSHSetup, 0, "could not persist machine trust: "+err.Error(), "")
			return
		}
	}
	s.emit(ctx, opID, &seq, StepSSHSetup, StepStatusOK, sshSetupDetail(conn.SudoState))
	if s.cancelled(ctx) {
		s.finishCancelled(ctx, opID, &seq)
		return
	}

	if strings.EqualFold(trimField(in.SetupPreset), presetRentalApps) {
		s.sendOnlyPackagedApps(ctx, opID, &seq, conn, in)
		return
	}

	// A server that cannot reach Bridge is given the way back first: the
	// admission probe below already travels it.
	if in.ReachabilityMode == string(ReachabilitySSH) {
		release, err := s.returnPath.Carry(ctx, in.MachineID, conn)
		if err != nil {
			detail := "could not open the way back to Bridge over SSH: " + err.Error()
			s.emit(ctx, opID, &seq, StepAdmission, StepStatusFailed, detail)
			s.finishFailed(ctx, opID, &seq, FailureControlPlaneUnreachable, 0, detail, "")
			return
		}
		defer release()
	}

	// ---- Phase: CANDIDATE_ADMISSION ----
	// This must remain before every expensive or security-sensitive action: no
	// tree/script transfer, setup, pairing-code issue, or redeem is allowed until
	// the target itself proves it can reach the selected Bridge endpoint.
	s.emit(ctx, opID, &seq, StepAdmission, StepStatusStarted, "probing Bridge endpoint from candidate node")
	admission := s.admitCandidate(ctx, conn, in.ControlPlaneURL)
	if candidateIP := automaticFirewallCandidate(in.ReachabilityMode, admission); candidateIP != "" && s.firewallAdmitter != nil {
		s.emit(ctx, opID, &seq, StepAdmission, StepStatusStarted, "candidate source "+candidateIP+" is blocked; ensuring scoped Bridge firewall admission")
		firewall, firewallErr := s.firewallAdmitter.AllowCandidate(ctx, candidateIP)
		if firewallErr != nil || (firewall.Status != "changed" && firewall.Status != "already_present") || !firewall.Managed {
			detail := "automatic scoped firewall admission failed"
			if firewallErr != nil {
				detail += ": " + firewallErr.Error()
			} else if firewall.Code != "" {
				detail += ": " + firewall.Code
			} else if firewall.Status != "" {
				detail += ": " + firewall.Status
			}
			s.emit(ctx, opID, &seq, StepAdmission, StepStatusFailed, detail)
			s.finishFailed(ctx, opID, &seq, FailureControlPlaneUnreachable, 0, detail, "")
			return
		}
		s.emit(ctx, opID, &seq, StepAdmission, StepStatusStarted, "scoped Bridge firewall admission ready; retrying candidate probe")
		admission = s.admitCandidate(ctx, conn, in.ControlPlaneURL)
	}
	if admission.Category != AdmissionPassed {
		detail := admissionDetail(admission)
		s.emit(ctx, opID, &seq, StepAdmission, StepStatusFailed, detail)
		s.finishFailed(ctx, opID, &seq, admissionFailureReason(admission.Category), 0, detail, "")
		return
	}
	s.emit(ctx, opID, &seq, StepAdmission, StepStatusOK, admissionDetail(admission))

	// Resolve the target platform before staging bootstrap so the driver can
	// select a native script and remote path. Working-tree mode reuses this
	// result for its control-plane cross-build; pinned mode still needs it for
	// the Windows PowerShell bootstrap selection.
	platform, platformErr := s.driver.DetectPlatform(ctx, conn)
	if platformErr != nil {
		detail := "node platform detection failed: " + platformErr.Error()
		s.emit(ctx, opID, &seq, StepPushScript, StepStatusFailed, detail)
		s.finishFailed(ctx, opID, &seq, FailurePrebuiltArtifacts, 0, detail, "")
		return
	}

	if in.DesktopLink && (platform.OS != "darwin" || !in.DesktopCompanion || in.MachineID == "" || conn.User == "root" || s.desktopLink == nil || s.linker == nil) {
		s.finishFailed(ctx, opID, &seq, FailureUnsupportedPlatform, 0, "desktop link requires an enrolled Mac user and a desktop companion", "")
		return
	}

	// ---- Phase: PUSHING_SCRIPT ----
	s.transition(ctx, opID, StatePushingScript)
	s.emit(ctx, opID, &seq, StepPushScript, StepStatusStarted, "copying bootstrap script to node")
	remotePath, err := s.driver.PushScript(ctx, conn, platform)
	if err != nil {
		if s.cancelled(ctx) {
			s.finishCancelled(ctx, opID, &seq)
			return
		}
		s.emit(ctx, opID, &seq, StepPushScript, StepStatusFailed, err.Error())
		s.finishFailed(ctx, opID, &seq, FailureScriptPush, 0, err.Error(), "")
		return
	}
	s.emit(ctx, opID, &seq, StepPushScript, StepStatusOK, "bootstrap script staged on node")

	// ---- Phase: PREBUILT_ARTIFACTS ----
	// Both source modes can transfer exact prebuilt binaries so the node needs no
	// local Go toolchain. Working-tree mode ships its live tree first; pinned mode
	// materializes a clean worktree of the resolved target commit. If pinned
	// prebuilding is unavailable, non-minimal profiles fall back to a node-side
	// source build, while low-resource profiles require the prebuilt bundle.
	var wtDigest, wtSourceDir string
	var remoteArtifacts RemoteArtifacts
	setupProfile, _ := profileForSetupPreset(trimField(in.SetupPreset))
	requiresPrebuilt := setupProfile == setupcontract.ProfileMinimal
	if in.WorkingTree() {
		var desktop *NodePlatform
		if in.DesktopCompanion && in.SkipSetup && requiresPrebuilt {
			desktop = &platform
		}
		shipped, failure, shipErr := s.shipWorkingTree(ctx, opID, &seq, conn, platform, desktop, trimField(in.CheckoutDir))
		if shipErr != nil {
			if s.cancelled(ctx) {
				s.finishCancelled(ctx, opID, &seq)
				return
			}
			s.finishFailed(ctx, opID, &seq, failure, 0, shipErr.Error(), "")
			return
		}
		wtDigest, wtSourceDir, remoteArtifacts = shipped.digest, shipped.dir, shipped.artifacts
		in.GitBaseBranch = shipped.branch
	} else if pinnedTree, ok := s.worktree.(PinnedTreeSource); ok && s.artifacts != nil {
		dir, cleanup, materializeErr := pinnedTree.Materialize(ctx, in.TargetRevision)
		if materializeErr != nil {
			detail := "prebuilt artifacts unavailable for pinned revision: " + materializeErr.Error()
			if requiresPrebuilt {
				s.emit(ctx, opID, &seq, StepPrebuiltArtifacts, StepStatusFailed, detail)
				s.finishFailed(ctx, opID, &seq, FailurePrebuiltArtifacts, 0, detail, "")
				return
			}
			s.emit(ctx, opID, &seq, StepPrebuiltArtifacts, StepStatusSkipped, detail+" — node will build from source")
		} else {
			remoteArtifacts, err = func() (RemoteArtifacts, error) {
				defer cleanup()
				return s.buildAndPushPrebuiltArtifacts(ctx, opID, &seq, conn, platform, ArtifactBuildParams{RepoDir: dir, CacheKey: in.TargetRevision},
					"cross-building prebuilt binaries for pinned revision "+shortDigest(in.TargetRevision), requiresPrebuilt)
			}()
			if err != nil {
				s.finishFailed(ctx, opID, &seq, FailurePrebuiltArtifacts, 0, err.Error(), "")
				return
			}
		}
	} else if requiresPrebuilt {
		detail := "prebuilt node artifacts are required by the selected low-resource setup profile, but this control plane has no artifact builder or pinned-tree source configured"
		s.emit(ctx, opID, &seq, StepPrebuiltArtifacts, StepStatusFailed, detail)
		s.finishFailed(ctx, opID, &seq, FailurePrebuiltArtifacts, 0, detail, "")
		return
	}

	// ---- Issue the server-side pairing code (operator never handles one) ----
	correlationID := opID
	if op, getErr := s.repo.Get(ctx, opID); getErr == nil && op.CorrelationID != "" {
		correlationID = op.CorrelationID
	}
	code, err := s.issuer.Issue(ctx, IssueParams{
		NodeName:      in.NodeName,
		Scopes:        slices.Clone(in.PairingScopes),
		CorrelationID: correlationID,
	})
	if err != nil {
		s.finishFailed(ctx, opID, &seq, FailurePairingIssue, 0, "could not issue pairing code", "")
		return
	}
	if s.cancelled(ctx) {
		zeroBytes(code)
		s.finishCancelled(ctx, opID, &seq)
		return
	}

	// ---- Phase: BOOTSTRAPPING ----
	s.transition(ctx, opID, StateBootstrapping)
	var nodeID string
	failedStep := ""
	// The agent waits for a live channel inside verify-online. Establish the
	// optional transport before that wait ends, using only the pairing record.
	var linkAttempted bool
	var linkErr error
	startLink := func() {
		if in.DesktopLink && !linkAttempted && ctx.Err() == nil {
			linkAttempted = true
			linkErr = s.connectPairedDesktop(ctx, in.MachineID, correlationID)
			if linkErr == nil {
				s.emit(ctx, opID, &seq, StepVerifyOnline, StepStatusStarted, "verified SSH fallback is enabled for this Mac pairing")
			} else {
				s.emit(ctx, opID, &seq, StepVerifyOnline, StepStatusFailed, "could not bind desktop link to this pairing")
			}
		}
	}
	onMarker := func(m Marker) {
		if m.Event == eventStepStart && m.Step == "verify-online" {
			startLink()
		}
		if m.Event == eventStepFail && m.Step != "" {
			failedStep = m.Step
		}
		s.handleMarker(ctx, opID, &seq, m)
	}
	res, runErr := s.driver.RunBootstrap(ctx, RunParams{
		Conn: conn, RemotePath: remotePath, Platform: platform, Args: buildBootstrapArgs(in, wtSourceDir, wtDigest, remoteArtifacts), PairingCode: code, SetupPassphrase: in.SetupPassphrase,
	}, onMarker)
	// The code has served its one purpose — destroy our copy immediately.
	zeroBytes(code)
	zeroBytes(in.SetupPassphrase)

	if runErr != nil {
		if s.cancelled(ctx) {
			s.finishCancelled(ctx, opID, &seq)
			return
		}
		s.finishFailed(ctx, opID, &seq, FailureBootstrap, int32(res.ExitCode), "bootstrap transport error: "+runErr.Error(), res.Diagnostics)
		return
	}
	if reason, ok := failureForExitWithStep(res.ExitCode, res.Diagnostics, failedStep); ok {
		// A bootstrap/service-install failure is still a bootstrap failure even
		// when the pairing row is absent. Pairing resolution is only required for
		// successful convergence (or an explicit pairing failure); otherwise an
		// unrelated host/setup error would be mislabeled as FailurePairing.
		if reason != FailurePairing {
			// Preserve lineage when pairing completed before the later failure, but
			// never turn a missing pairing row into a different terminal reason.
			if s.resolver != nil {
				resolved, paired, resolveErr := s.resolver.ResolveEnrollment(ctx, correlationID)
				if resolveErr == nil && paired {
					nodeID = resolved
				} else if errors.Is(resolveErr, sql.ErrNoRows) && res.NodeID != "" {
					nodeID, paired = res.NodeID, true
				}
				if paired {
					s.recordNodeID(ctx, opID, nodeID)
					if s.linker != nil {
						if err := s.linker.LinkCorrelatedNode(ctx, correlationID, nodeID); err != nil {
							s.finishFailed(ctx, opID, &seq, FailurePairing, int32(res.ExitCode), "could not persist machine node lineage: "+err.Error(), res.Diagnostics)
							return
						}
					}
					// The node is paired whatever failed after it: keep it reachable.
					if err := s.keepWayBack(ctx, in, correlationID); err != nil {
						s.finishFailed(ctx, opID, &seq, FailurePairing, int32(res.ExitCode), err.Error(), res.Diagnostics)
						return
					}
				}
			}
			// A node can already be paired from an earlier enrollment attempt;
			// in that case the resolver has no row for this attempt, but the
			// bootstrap result still carries the authoritative node identity.
			if nodeID == "" {
				nodeID = res.NodeID
			}
			s.finishFailedForNode(ctx, opID, &seq, reason, int32(res.ExitCode), nodeID, fmt.Sprintf("bootstrap exited %d", res.ExitCode), res.Diagnostics)
			return
		}
	}

	// Resolve the durable enrollment only after transport and bootstrap result
	// classification. A re-run after an interrupted install may find the node
	// already paired, so bootstrap can legitimately emit its identity without a
	// new enrollment row; accept that typed no-row case only with that identity.
	if s.resolver == nil {
		s.finishFailed(ctx, opID, &seq, FailurePairing, int32(res.ExitCode), "durable pairing result resolver is not configured", res.Diagnostics)
		return
	}
	resolved, paired, resolveErr := s.resolver.ResolveEnrollment(ctx, correlationID)
	if resolveErr != nil {
		if errors.Is(resolveErr, sql.ErrNoRows) && res.NodeID != "" {
			resolved, paired, resolveErr = res.NodeID, true, nil
		}
	}
	if resolveErr != nil {
		s.finishFailed(ctx, opID, &seq, FailurePairing, int32(res.ExitCode), "could not resolve durable pairing result: "+resolveErr.Error(), res.Diagnostics)
		return
	}
	if paired {
		nodeID = resolved
		s.recordNodeID(ctx, opID, nodeID)
		if s.linker != nil {
			if err := s.linker.LinkCorrelatedNode(ctx, correlationID, nodeID); err != nil {
				s.finishFailed(ctx, opID, &seq, FailurePairing, int32(res.ExitCode), "could not persist machine node lineage: "+err.Error(), res.Diagnostics)
				return
			}
		}
		if err := s.keepWayBack(ctx, in, correlationID); err != nil {
			s.finishFailed(ctx, opID, &seq, FailurePairing, int32(res.ExitCode), err.Error(), res.Diagnostics)
			return
		}
	}
	if reason, ok := failureForExitWithStep(res.ExitCode, res.Diagnostics, failedStep); ok {
		s.finishFailed(ctx, opID, &seq, reason, int32(res.ExitCode), fmt.Sprintf("bootstrap exited %d", res.ExitCode), res.Diagnostics)
		return
	}
	if s.cancelled(ctx) {
		s.finishCancelled(ctx, opID, &seq)
		return
	}

	// ---- Phase: VERIFYING ----
	if nodeID == "" {
		s.finishFailed(ctx, opID, &seq, FailureVerifyOnline, int32(res.ExitCode), "bootstrap succeeded without a durable pairing result", res.Diagnostics)
		return
	}
	s.recordNodeID(ctx, opID, nodeID)
	s.transition(ctx, opID, StateVerifying)
	s.emit(ctx, opID, &seq, StepVerifyOnline, StepStatusStarted, "verifying Bridge key after bootstrap and pairing")
	verifiedConn, keyErr := s.driver.VerifyKey(ctx, conn)
	if keyErr != nil {
		detail := "final key-only SSH verification failed: " + keyErr.Error()
		s.emit(ctx, opID, &seq, StepVerifyOnline, StepStatusFailed, detail)
		s.finishFailed(ctx, opID, &seq, FailureVerifyOnline, int32(res.ExitCode), detail, res.Diagnostics)
		return
	}
	conn = verifiedConn
	startLink()
	if linkErr != nil {
		s.finishFailedForNode(ctx, opID, &seq, FailureVerifyOnline, int32(res.ExitCode), nodeID, "desktop link unavailable for this pairing", res.Diagnostics)
		return
	}
	s.emit(ctx, opID, &seq, StepVerifyOnline, StepStatusStarted, "confirming node is online in the fleet")
	online, cErr := s.confirmer.ConfirmOnline(ctx, nodeID, verifyTimeout(in))
	if cErr != nil || !online {
		detail := "node did not come online within the verification budget"
		if cErr != nil {
			detail = "online confirmation failed: " + cErr.Error()
		}
		s.emit(ctx, opID, &seq, StepVerifyOnline, StepStatusFailed, detail)
		s.finishFailed(ctx, opID, &seq, FailureVerifyOnline, int32(res.ExitCode), detail, res.Diagnostics)
		return
	}
	s.emit(ctx, opID, &seq, StepVerifyOnline, StepStatusOK, "node is online with control-plane key pinned and final SSH trust verified")
	s.recordNodeRevision(ctx, opID, &seq, nodeID, in)
	// The node's own credential store is set up from here, before its
	// selection is applied: scenarios in that selection read credentials, and
	// nothing may require a person at the node.
	s.provisionCredentialStore(ctx, opID, &seq, conn, platform, in.MachineID, nodeID)
	selection := onboarding.Selection{}
	requested := false
	if in.Selection != nil {
		selection = *in.Selection
		requested = selection.Apply
	}
	if requested && s.handoff == nil {
		// The handoff is this control plane's dependency, not the target's.
		detail := "onboarding handoff is not wired on this control plane; start vrooli-onboarding on the control plane, restart vrooli-bridge, and retry configuration"
		s.emit(ctx, opID, &seq, StepApplySelection, StepStatusFailed, detail)
		s.finishFailed(ctx, opID, &seq, FailureOnboarding, int32(res.ExitCode), detail, res.Diagnostics)
		return
	}
	// A join-only setup has no tool over there that could apply a selection, so
	// unless somebody asked for one, none is fetched.
	joinOnly := setupProfile == setupcontract.ProfileMinimal && !requested
	if s.handoff != nil && !joinOnly {
		handoffRequest := onboarding.HandoffRequest{Target: nodeID, MachineID: in.MachineID, NodeID: nodeID, NodeKind: in.NodeKind}
		if requested {
			desired := selection
			// The operator's selection names the durable machine; the handoff
			// names the node that machine now runs as. They are one machine, so
			// the selection is re-targeted to the node before onboarding's
			// target fence compares them. A selection for any other machine is
			// left as-is and still refused (2026-09-15: every onboarding with a
			// selection failed "selection target … does not match handoff
			// target …").
			if target := strings.TrimSpace(desired.Target); target == "" || target == strings.TrimSpace(in.MachineID) {
				desired.Target = nodeID
			}
			handoffRequest.DesiredSelection = &desired
		}
		resolved, handoffErr := s.handoff.Resolve(ctx, handoffRequest)
		if handoffErr != nil && !requested {
			// Nothing was asked of the handoff, so its absence must not undo a
			// node that is already paired and online: record why configuration
			// was skipped and finish as pairing-only.
			s.emit(ctx, opID, &seq, StepApplySelection, StepStatusSkipped, "configuration handoff unavailable; node onboarded pairing-only: "+handoffErr.Error())
			resolved, handoffErr = selection, nil
		}
		if handoffErr != nil {
			detail := "onboarding handoff failed: " + handoffErr.Error()
			s.emit(ctx, opID, &seq, StepApplySelection, StepStatusFailed, detail)
			s.finishFailed(ctx, opID, &seq, FailureOnboarding, int32(res.ExitCode), detail, res.Diagnostics)
			return
		}
		selection = resolved
		requested = selection.Apply
	}
	if requested {
		runner, supported := s.driver.(onboarding.Runner)
		if !supported {
			detail := "declarative onboarding requested but the connected transport does not support it"
			s.emit(ctx, opID, &seq, StepApplySelection, StepStatusFailed, detail)
			s.finishFailed(ctx, opID, &seq, FailureOnboarding, int32(res.ExitCode), detail, res.Diagnostics)
			return
		}
		s.emit(ctx, opID, &seq, StepApplySelection, StepStatusStarted, "applying the committed onboarding selection")
		remote, applyErr := onboarding.ApplyAndReadiness(ctx, runner, onboarding.Target{Host: conn.Host, Port: conn.Port, User: conn.User, Key: conn.KeyPath}, selection)
		s.recordConfigurationDispositions(ctx, opID, remote.Dispositions)
		// The readiness report can include checks unrelated to this change.
		// Only a completed apply can finish with pending configuration.
		if applyErr == nil && remote.ConfigurationIncomplete() {
			blockers := onboarding.IncompleteBlockers(remote.Stderr + "\n" + remote.Stdout)
			detail := "selection applied; configuration is incomplete"
			if len(blockers) > 0 {
				detail += fmt.Sprintf(": %d item(s) need operator input or are still being checked: %s", len(blockers), strings.Join(blockers, "; "))
			}
			s.emit(ctx, opID, &seq, StepApplySelection, StepStatusOK, detail)
			s.finishOutcome(ctx, opID, StateSucceeded, "", int32(res.ExitCode), nodeID, "", ConfigurationIncomplete, blockers)
			return
		}
		if applyErr != nil || remote.ExitCode != 0 {
			// Stdout is a structured report, often thousands of lines. Keep the
			// step readable and put only the bounded diagnostic tail on the op.
			detail := fmt.Sprintf("The computer joined, but configuration failed (exit %d). Check the diagnostics before retrying.", remote.ExitCode)
			diagnostics := remote.Stderr
			if applyErr != nil {
				detail = "The computer joined, but Bridge could not confirm its configuration. Check the connection and retry."
				diagnostics = strings.TrimSpace(diagnostics + "\n" + applyErr.Error())
			}
			s.emit(ctx, opID, &seq, StepApplySelection, StepStatusFailed, detail)
			s.finishFailedForNode(ctx, opID, &seq, FailureOnboarding, int32(remote.ExitCode), nodeID, detail, diagnosticsTail(diagnostics))
			return
		}
		s.emit(ctx, opID, &seq, StepApplySelection, StepStatusOK, "remote onboarding selection applied and readiness verified")
	}
	s.sendPackagedApps(ctx, opID, &seq, conn, platform, wtSourceDir, in)
	if requested {
		s.finishSucceeded(ctx, opID, nodeID, int32(res.ExitCode))
	} else {
		s.finishPaired(ctx, opID, nodeID, int32(res.ExitCode))
	}
}

func (s *service) recordConfigurationDispositions(ctx context.Context, opID string, dispositions []onboarding.Disposition) {
	if len(dispositions) == 0 {
		return
	}
	op, err := s.repo.Get(ctx, opID)
	if err != nil {
		return
	}
	op.ConfigurationDispositions = append([]onboarding.Disposition(nil), dispositions...)
	_, _ = s.repo.Update(ctx, op)
}

func correlationForOp(ctx context.Context, repo Repository, opID string) string {
	op, err := repo.Get(ctx, opID)
	if err == nil && op.CorrelationID != "" {
		return op.CorrelationID
	}
	return opID
}

// recordNodeRevision stamps the node record with the provenance the op brought it
// to — the pinned commit, or a "<base>+dirty" marker for a working-tree node — so
// `nodes list`, node detail, and the fleet UI show a dirty node as visibly not a
// pinned one. Best-effort: the node is already paired and ONLINE, so a recording
// failure is surfaced as a non-fatal note, never a failed op.
func (s *service) recordNodeRevision(ctx context.Context, opID string, seq *uint64, nodeID string, in StartInput) {
	if s.nodeRev == nil || nodeID == "" {
		return
	}
	rev := trimField(in.TargetRevision)
	if in.WorkingTree() {
		rev = workingTreeRevision(in.BaseRevision)
	}
	if rev == "" {
		return
	}
	if err := s.nodeRev.RecordRevision(ctx, nodeID, rev); err != nil {
		s.emit(ctx, opID, seq, StepVerifyOnline, StepStatusOK, "node online; could not stamp provenance revision ("+err.Error()+")")
	}
}

// sshSetupDetail renders the ssh-setup OK step detail, naming the passwordless-
// sudo provisioning outcome when one was reported (never the password). An empty
// state (sudo not requested for this driver) collapses to the plain message.
func sshSetupDetail(sudoState string) string {
	if sudoState == "" {
		return "passwordless SSH established"
	}
	return "passwordless SSH established; sudo: " + sudoState
}

// keepWayBack makes the ssh way back last beyond this onboarding.
func (s *service) keepWayBack(ctx context.Context, in StartInput, correlationID string) error {
	if in.ReachabilityMode != string(ReachabilitySSH) {
		return nil
	}
	if err := s.returnPath.Keep(ctx, in.MachineID, correlationID); err != nil {
		return fmt.Errorf("could not keep the way back to Bridge over SSH: %w", err)
	}
	return nil
}

func (s *service) connectPairedDesktop(ctx context.Context, machineID, correlationID string) error {
	node, paired, err := s.resolver.ResolveEnrollment(ctx, correlationID)
	if err != nil || !paired || node == "" {
		return errors.New("missing confirmed pairing")
	}
	if err := s.linker.LinkCorrelatedNode(ctx, correlationID, node); err != nil {
		return err
	}
	return s.desktopLink(ctx, machineID, correlationID)
}

// handleMarker persists human/bootstrap diagnostics only. Pairing identity is
// resolved through the durable correlation, never parsed from marker text.
func (s *service) handleMarker(ctx context.Context, opID string, seq *uint64, m Marker) {
	switch m.Event {
	case eventRunStart:
		s.emit(ctx, opID, seq, StepRun, StepStatusStarted, m.Detail)
	case eventRunOK:
		s.emit(ctx, opID, seq, StepRun, StepStatusOK, m.Detail)
	case eventRunFail:
		s.emit(ctx, opID, seq, StepRun, StepStatusFailed, m.Detail)
	default:
		if st := stepStatusForEvent(m.Event); st != StepStatusUnspecified {
			s.emit(ctx, opID, seq, m.Step, st, m.Detail)
		}
	}
}

// shippedTree is what a working-tree ship put on the node.
type shippedTree struct {
	digest, branch, dir string
	artifacts           RemoteArtifacts
}

// shipWorkingTree sends the files together with the programs built from them, or
// changes nothing over there: a computer without Go runs what it was given and
// can't mend a mismatch itself. So both come from one copy of the checkout, the
// programs are built and staged before the first file goes, and the staged
// vrooli confirms at the end that it was built from exactly the files that
// arrived — those and no others, so a node that already held generated or local
// work of its own is not judged on it. Only the bootstrap puts it in place; if
// the line breaks before that, vrooli status over there names the mismatch and
// the next ship ends it.
func (s *service) shipWorkingTree(ctx context.Context, opID string, seq *uint64, conn Conn, platform NodePlatform, desktop *NodePlatform, destDir string) (shippedTree, FailureReason, error) {
	snap, release, staged, failure, err := s.buildWorkingTree(ctx, opID, seq, conn, platform, desktop)
	if err != nil {
		return shippedTree{}, failure, err
	}
	defer release()
	s.emit(ctx, opID, seq, StepSyncTree, StepStatusStarted, "shipping control-plane working tree to node")
	res, err := s.driver.SyncTree(ctx, SyncParams{
		Conn: conn, Platform: platform, RepoDir: snap.RepoDir, Files: snap.Files, DestDir: destDir, Entries: snap.Entries,
	})
	if err == nil && desktop == nil { // a companion's sources are not a whole checkout
		var together bool
		// The programs were built from the files this ship delivers, so it asks
		// the staged vrooli about exactly those. What the node already had of
		// its own beside them is not what these programs were built from.
		together, err = s.driver.BuiltFrom(ctx, conn, platform, staged.Vrooli, res.ResolvedDestDir, snap.Files)
		if err == nil && !together {
			err = errors.New("the files that arrived are not the ones its programs were built from")
		}
	}
	if err != nil {
		_ = s.driver.DiscardArtifacts(ctx, conn, platform, staged)
		err = fmt.Errorf("working-tree ship failed: %w", err)
		s.emit(ctx, opID, seq, StepSyncTree, StepStatusFailed, err.Error())
		return shippedTree{}, FailureWorkingTreeSync, err
	}
	s.recordDigest(ctx, opID, snap.Digest)
	s.emit(ctx, opID, seq, StepSyncTree, StepStatusOK, fmt.Sprintf(
		"%s, digest %s → %s", shipSummary(res, len(snap.Files), snap.Held), shortDigest(snap.Digest), res.ResolvedDestDir))
	return shippedTree{digest: snap.Digest, branch: snap.BaseBranch, dir: res.ResolvedDestDir, artifacts: staged}, "", nil
}

// buildAttempts bounds how often a copy that doesn't build is taken anew.
const buildAttempts = 3

// buildWorkingTree copies the checkout and stages the programs built from the
// copy. A copy taken halfway through somebody's change may not build. It is
// taken again if the files are different by then; the same files would only fail
// the same way. The caller releases the snapshot.
func (s *service) buildWorkingTree(ctx context.Context, opID string, seq *uint64, conn Conn, platform NodePlatform, desktop *NodePlatform) (WorkingTreeSnapshot, func(), RemoteArtifacts, FailureReason, error) {
	refused, refusal := "", error(nil)
	for attempt := 1; ; attempt++ {
		snap, release, err := s.worktree.Snapshot(ctx, desktop)
		if err != nil {
			err = fmt.Errorf("working-tree snapshot failed: %w", err)
			s.emit(ctx, opID, seq, StepSyncTree, StepStatusFailed, err.Error())
			return WorkingTreeSnapshot{}, nil, RemoteArtifacts{}, FailureWorkingTreeSync, err
		}
		if refusal != nil && snap.Digest == refused {
			release()
			return WorkingTreeSnapshot{}, nil, RemoteArtifacts{}, FailurePrebuiltArtifacts, refusal
		}
		staged, err := s.buildAndPushPrebuiltArtifacts(ctx, opID, seq, conn, platform, ArtifactBuildParams{
			RepoDir: snap.RepoDir, GitDir: snap.GitDir, CacheKey: snap.Digest,
		}, "cross-building prebuilt binaries for node", true)
		if err == nil {
			return snap, release, staged, "", nil
		}
		release()
		if !errors.Is(err, errCrossBuild) || attempt == buildAttempts || ctx.Err() != nil {
			return WorkingTreeSnapshot{}, nil, RemoteArtifacts{}, FailurePrebuiltArtifacts, err
		}
		refused, refusal = snap.Digest, err
	}
}

// errCrossBuild says that the programs could not be built from these sources.
var errCrossBuild = errors.New("control-plane cross-build failed")

// buildAndPushPrebuiltArtifacts cross-builds one target from its sources and ships
// the bundle to the node. Required mode (working-tree, or low-resource pinned
// setup) fails the op; optional pinned mode skips artifacts so the node builds
// from source instead.
func (s *service) buildAndPushPrebuiltArtifacts(ctx context.Context, opID string, seq *uint64, conn Conn, platform NodePlatform, build ArtifactBuildParams, startDetail string, required bool) (RemoteArtifacts, error) {
	s.emit(ctx, opID, seq, StepPrebuiltArtifacts, StepStatusStarted, startDetail)
	build.Target = platform
	built, buildErr := s.artifacts.Build(ctx, build)
	if built.Directory != "" {
		defer os.RemoveAll(built.Directory)
	}
	if buildErr != nil {
		if !required {
			s.emit(ctx, opID, seq, StepPrebuiltArtifacts, StepStatusSkipped, "prebuilt artifacts unavailable: "+buildErr.Error()+" — node will build from source")
			return RemoteArtifacts{}, nil
		}
		wrapped := fmt.Errorf("%w: %w", errCrossBuild, buildErr)
		s.emit(ctx, opID, seq, StepPrebuiltArtifacts, StepStatusFailed, wrapped.Error())
		return RemoteArtifacts{}, wrapped
	}
	remote, pushErr := s.driver.PushArtifacts(ctx, ArtifactPushParams{Conn: conn, Artifacts: built})
	if pushErr != nil {
		if !required {
			s.emit(ctx, opID, seq, StepPrebuiltArtifacts, StepStatusSkipped, "prebuilt artifact transfer unavailable: "+pushErr.Error()+" — node will build from source")
			return RemoteArtifacts{}, nil
		}
		wrapped := fmt.Errorf("prebuilt artifact transfer failed: %w", pushErr)
		s.emit(ctx, opID, seq, StepPrebuiltArtifacts, StepStatusFailed, wrapped.Error())
		return RemoteArtifacts{}, wrapped
	}
	s.emit(ctx, opID, seq, StepPrebuiltArtifacts, StepStatusOK, fmt.Sprintf(
		"received prebuilt binaries for %s/%s (fingerprint %s)", platform.OS, platform.Arch, shortDigest(built.Fingerprint)))
	return remote, nil
}

// buildBootstrapArgs assembles the bootstrap flags from a validated input. The
// pairing code is deliberately NOT among them — it rides stdin (env-only). In
// working-tree mode wtSourceDir/wtDigest are set (the node-side tree the
// orchestrator pre-shipped and its content digest); the script then verifies that
// tree instead of cloning, and keys its setup sentinel on the digest.
func buildBootstrapArgs(in StartInput, wtSourceDir, wtDigest string, artifacts RemoteArtifacts) []string {
	// Bridge-owned onboarding always reconciles pairing. The node may contain a
	// partial install from an earlier control-plane database or interrupted run;
	// the pairing service makes same-key redemption idempotent while the explicit
	// flag keeps direct/manual bootstrap conservative by default.
	args := []string{"--control-plane-url", in.ControlPlaneURL, "--revision", in.TargetRevision, "--reconcile-pairing", "--ignore-config"}
	if wtSourceDir != "" {
		// Working-tree mode: point the script at the pre-synced tree and give it the
		// content digest so a re-ship of changed work re-runs node-side setup.
		args = append(args, "--source-dir", wtSourceDir)
		// The bootstrap process may inherit BRIDGE_WORK_DIR from a host profile or
		// an older installation.  That environment value must never be allowed to
		// replace the exact tree this operation just shipped: the agent's runner
		// and cleanup CLI both need a repository-contract root.  Carry the resolved
		// destination explicitly so working-tree onboarding is deterministic.
		args = append(args, "--work-dir", wtSourceDir)
		if wtDigest != "" {
			args = append(args, "--source-digest", wtDigest)
		}
		if branch := trimField(in.GitBaseBranch); branch != "" && !strings.HasPrefix(branch, "-") {
			args = append(args, "--git-base-branch", branch)
		}
	}
	if artifacts.Vrooli != "" {
		args = append(args, "--vrooli-bin", artifacts.Vrooli)
	}
	if artifacts.BridgeCLI != "" {
		args = append(args, "--bridge-cli", artifacts.BridgeCLI)
	}
	if artifacts.Agent != "" {
		args = append(args, "--agent-bin", artifacts.Agent)
	}
	if nn := trimField(in.NodeName); nn != "" {
		args = append(args, "--node-name", nn)
	}
	if ru := trimField(in.RepoURL); ru != "" {
		args = append(args, "--repo-url", ru)
	}
	if cd := trimField(in.CheckoutDir); cd != "" {
		args = append(args, "--checkout-dir", cd)
		// An explicit checkout is also the only safe default runner root.  Passing
		// it as a flag prevents a stale BRIDGE_WORK_DIR environment variable on a
		// reused node from pointing the helper at a runtime binary directory.
		args = append(args, "--work-dir", cd)
	}
	if in.VerifyTimeoutSeconds > 0 {
		args = append(args, "--verify-timeout", strconv.Itoa(int(in.VerifyTimeoutSeconds)))
	}
	if caps := joinCapabilities(in.Capabilities); caps != "" {
		args = append(args, "--capabilities", caps)
	}
	if in.SkipSetup {
		args = append(args, "--skip-setup")
	}
	if in.DesktopCompanion {
		args = append(args, "--desktop-companion")
	}
	if in.DesktopLink {
		args = append(args, "--desktop-link")
	}
	if in.SkipPrereqs {
		args = append(args, "--skip-prereqs")
	}
	// Setup profile — presets are validated at Start and resolved through the
	// shared setup profile registry; `vrooli node join` forwards the canonical
	// profile as argv to `vrooli setup` without shell interpolation.
	if preset := trimField(in.SetupPreset); preset != "" {
		if profile, ok := profileForSetupPreset(preset); ok && profile != "" {
			args = append(args, "--setup-profile", profile)
		}
	}
	if helper := trimField(in.ProvisionServiceUser); helper != "" {
		args = append(args, "--provision-service-user", helper)
	}
	return args
}

func joinCapabilities(caps []string) string {
	out := make([]string, 0, len(caps))
	for _, c := range caps {
		if v := trimField(c); v != "" {
			out = append(out, v)
		}
	}
	return strings.Join(out, ",")
}

// failureForExitWithStep refines the exit-code taxonomy with the failing
// bootstrap step when the node emitted a typed step-fail marker. The node's
// control-plane preflight failure is a reachability fault (it happens before
// mutation) and must not be reported as a generic bootstrap failure.
func failureForExitWithStep(code int, diagnostics, failedStep string) (FailureReason, bool) {
	if code == 0 {
		return "", false
	}
	if failedStep == "control-plane" {
		return FailureControlPlaneUnreachable, true
	}
	return failureForExit(code, diagnostics)
}

// failureForExit maps a bootstrap exit code to a terminal failure reason. ok is
// false for exit 0 (success — no failure).
func failureForExit(code int, diagnostics string) (FailureReason, bool) {
	switch code {
	case 0:
		return "", false
	case 2:
		// CLI startup and argument parsing both return 2. A root recovery or
		// source freshness failure happens before bootstrap parses arguments.
		if strings.Contains(diagnostics, "vrooli: pending root CLI bundle recovery failed") ||
			strings.Contains(diagnostics, "vrooli: source receipt unavailable") ||
			strings.Contains(diagnostics, "because freshness failed") {
			return FailureBootstrap, true
		}
		return FailureBootstrapUsage, true
	case 3:
		return FailureUnsupportedPlatform, true
	case 4:
		return FailurePairing, true
	default:
		return FailureBootstrap, true
	}
}

func verifyTimeout(in StartInput) time.Duration {
	if in.VerifyTimeoutSeconds > 0 {
		return time.Duration(in.VerifyTimeoutSeconds) * time.Second
	}
	return DefaultVerifyTimeout
}

// cancelled reports whether the op-scoped context has been cancelled (operator
// CancelOnboarding).
func (s *service) cancelled(ctx context.Context) bool { return ctx.Err() != nil }

// ---- persistence helpers (single-writer, plain read-modify-write) ----

// transition sets the op's state, stamping StartedAt on the first move off
// PENDING. It never regresses a terminal op.
func (s *service) transition(ctx context.Context, opID string, state State) {
	op, err := s.repo.Get(ctx, opID)
	if err != nil {
		return
	}
	if op.State.Terminal() {
		return
	}
	if op.StartedAt.IsZero() {
		op.StartedAt = s.clock.Now().UTC()
	}
	op.State = state
	_, _ = s.repo.Update(ctx, op)
}

// recordNodeID persists the learned fleet node id on the op.
func (s *service) recordNodeID(ctx context.Context, opID, nodeID string) {
	op, err := s.repo.Get(ctx, opID)
	if err != nil {
		return
	}
	op.NodeID = nodeID
	_, _ = s.repo.Update(ctx, op)
}

// recordDigest persists the working-tree content digest on the op (working-tree
// mode) so the op's provenance is complete before the bootstrap runs.
func (s *service) recordDigest(ctx context.Context, opID, digest string) {
	op, err := s.repo.Get(ctx, opID)
	if err != nil {
		return
	}
	op.WorkingTreeDigest = digest
	_, _ = s.repo.Update(ctx, op)
}

// shortDigest renders the first 12 hex chars of a content digest for a step
// detail (the full digest lives on the op record).
func shortDigest(d string) string {
	if len(d) <= 12 {
		return d
	}
	return d[:12]
}

// humanBytes renders a transfer size in the largest sensible unit for a step
// detail, e.g. "4.2 MiB". It is display-only.
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

// emit appends one step event (assigning the next per-op sequence) and fans it
// out to live subscribers.
func (s *service) emit(ctx context.Context, opID string, seq *uint64, stepID string, status StepStatus, detail string) {
	*seq++
	ev := StepEvent{
		OpID:      opID,
		Sequence:  *seq,
		StepID:    stepID,
		Status:    status,
		Detail:    detail,
		EmittedAt: s.clock.Now().UTC(),
	}
	_ = s.repo.AppendEvent(ctx, ev)
	s.coord.publish(ev)
}

// appendEvent appends one step event computing the next sequence from the
// persisted history. Used off the orchestration path (ResumeInterrupted), where
// no in-memory sequence counter exists.
func (s *service) appendEvent(ctx context.Context, opID, stepID string, status StepStatus, detail string) {
	var next uint64 = 1
	if existing, err := s.repo.ListEvents(ctx, opID); err == nil {
		for _, ev := range existing {
			if ev.Sequence >= next {
				next = ev.Sequence + 1
			}
		}
	}
	ev := StepEvent{
		OpID:      opID,
		Sequence:  next,
		StepID:    stepID,
		Status:    status,
		Detail:    detail,
		EmittedAt: s.clock.Now().UTC(),
	}
	_ = s.repo.AppendEvent(ctx, ev)
	s.coord.publish(ev)
}

func (s *service) finishSucceeded(ctx context.Context, opID, nodeID string, exitCode int32) {
	s.finish(ctx, opID, StateSucceeded, "", exitCode, nodeID, "")
}

func (s *service) finishPaired(ctx context.Context, opID, nodeID string, exitCode int32) {
	s.finish(ctx, opID, StatePaired, "", exitCode, nodeID, "")
}

// finishFailed drives an op to FAILED. detail is a single-line step-event note
// (the taxonomy in human words); diagnostics is the bounded, multi-line node-side
// output tail (empty for control-plane-side failures that never ran the remote
// script) persisted on the op so the operator sees the concrete cause, not just
// the reason code.
func (s *service) finishFailed(ctx context.Context, opID string, seq *uint64, reason FailureReason, exitCode int32, detail, diagnostics string) {
	s.finishFailedForNode(ctx, opID, seq, reason, exitCode, "", detail, diagnostics)
}

func (s *service) finishFailedForNode(ctx context.Context, opID string, seq *uint64, reason FailureReason, exitCode int32, nodeID, detail, diagnostics string) {
	if detail != "" {
		s.emit(ctx, opID, seq, StepRun, StepStatusFailed, detail)
	}
	s.finish(ctx, opID, StateFailed, reason, exitCode, nodeID, diagnostics)
}

func (s *service) finishCancelled(ctx context.Context, opID string, seq *uint64) {
	s.emit(ctx, opID, seq, StepRun, StepStatusFailed, "onboarding cancelled by operator")
	s.finish(ctx, opID, StateCancelled, "", 0, "", "")
}

// finish drives an op to a terminal state and wakes block-once waiters. It never
// re-terminalises an already-terminal op.
// ConfigurationIncomplete is the node configuration outcome for an update
// whose selection applied while operator input is still outstanding.
const ConfigurationIncomplete = "configuration_incomplete"

func (s *service) finish(ctx context.Context, opID string, state State, reason FailureReason, exitCode int32, nodeID, diagnostics string) {
	var unmet []string
	if reason != "" {
		unmet = []string{string(reason)}
	}
	s.finishOutcome(ctx, opID, state, reason, exitCode, nodeID, diagnostics, state.String(), unmet)
}

// finishOutcome drives an op to its terminal state and records the node's
// configuration outcome (configState, with the unmet items behind it).
func (s *service) finishOutcome(ctx context.Context, opID string, state State, reason FailureReason, exitCode int32, nodeID, diagnostics, configState string, unmet []string) {
	op, err := s.repo.Get(ctx, opID)
	if err != nil {
		return
	}
	if op.State.Terminal() {
		return
	}
	now := s.clock.Now().UTC()
	if op.StartedAt.IsZero() {
		op.StartedAt = now
	}
	op.State = state
	op.FailureReason = reason
	if exitCode != 0 {
		op.ExitCode = exitCode
	}
	if nodeID != "" {
		op.NodeID = nodeID
	}
	op.FinishedAt = now
	// Only a FAILED op carries diagnostics; a late/empty tail never clobbers a
	// reason already recorded.
	if diagnostics != "" {
		op.FailureDetail = diagnostics
	}
	if _, err := s.repo.Update(ctx, op); err != nil {
		return
	}
	if recorder, ok := s.linker.(ConfigurationRecorder); ok {
		if unmet == nil {
			unmet = []string{}
		}
		if err := recorder.RecordConfigurationOutcome(ctx, op.CorrelationID, op.NodeID, configState, unmet, now); err != nil {
			log.Printf("onboard: record configuration outcome for op %s: %v", op.ID, err)
		}
	}
	if err := s.completeEnrollmentAttemptForOp(ctx, op); err != nil {
		log.Printf("onboard: complete enrollment attempt for op %s: %v", op.ID, err)
	}
	s.coord.signalTerminal(opID)
}
