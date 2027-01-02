package windowsguest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/api-core/windowsevidence"
)

type Outcome struct {
	Status      string   `json:"status"`
	Completed   []string `json:"completed"`
	StatePath   string   `json:"state_path"`
	EventDigest string   `json:"event_log_sha256"`
}

// VerifyOnly validates an approved case, durable state, event chain and
// receipt bindings without running a recorder or touching the desktop.
func VerifyOnly(casePath, stateDir string) (Outcome, error) {
	c, _, caseSHA, err := LoadCase(casePath)
	if err != nil {
		return Outcome{}, err
	}
	if err := validateStateDir(c, stateDir); err != nil {
		return Outcome{}, err
	}
	writer, state, err := OpenWriter(stateDir, c, caseSHA, nil, true)
	if err != nil {
		return Outcome{}, err
	}
	_ = writer
	raw, err := os.ReadFile(filepath.Join(stateDir, "events.jsonl"))
	if err != nil {
		return Outcome{}, err
	}
	// Re-read receipt facts against the recorder manifest on disk when present.
	if err := verifyManifestReceipts(c, caseSHA, filepath.Join(stateDir, "evidence"), state.Completed, writer.events); err != nil {
		return Outcome{}, err
	}
	return Outcome{Status: state.Status, Completed: state.Completed, StatePath: filepath.Join(stateDir, "state.json"), EventDigest: digestBytes(raw)}, nil
}

// Run executes approved actions with per-action consent and reboot-safe state.
func Run(casePath string, rt Runtime, resume bool) (Outcome, error) {
	c, _, caseSHA, err := LoadCase(casePath)
	if err != nil {
		return Outcome{}, err
	}
	if rt.Host == nil || rt.Prompter == nil {
		return Outcome{}, fmt.Errorf("guest host and interactive prompter are required")
	}
	if rt.OwnedWindowOnly != (rt.WindowIdentityPath != "") {
		return Outcome{}, fmt.Errorf("owned-window recording requires both --owned-window-only and --window-identity, or neither")
	}
	hostOS, hostArch := rt.Host.Platform()
	if hostOS != "windows" || hostArch != "amd64" {
		return Outcome{}, fmt.Errorf("private Windows guest orchestration requires a native windows/amd64 host (got %s/%s)", hostOS, hostArch)
	}
	if err := validateStateDir(c, rt.StateDir); err != nil {
		return Outcome{}, err
	}
	if rt.Now == nil {
		rt.Now = func() time.Time { return time.Now() }
	}
	if rt.EvidenceDir == "" {
		rt.EvidenceDir = filepath.Join(rt.StateDir, "evidence")
	}
	if c.HostKind == HostKindOwnerLaptop {
		canonical := filepath.Join(rt.EvidenceDir, "owned-window-targets.json")
		if rt.OwnedWindowOnly && rt.WindowIdentityPath != "" && !sameLocalPath(rt.WindowIdentityPath, canonical) {
			return Outcome{}, fmt.Errorf("owner_laptop window identity must be the case-derived reviewed file at %s", canonical)
		}
		if err := writeOwnedWindowTargets(canonical, c); err != nil {
			return Outcome{}, err
		}
		rt.OwnedWindowOnly, rt.WindowIdentityPath = true, canonical
	}
	writer, state, err := OpenWriter(rt.StateDir, c, caseSHA, rt.Now, resume)
	if err != nil {
		return Outcome{}, err
	}
	if resume {
		if state.Status == "refused" || state.Status == "failed" {
			return Outcome{}, fmt.Errorf("case is terminally %s; start a new approved case and run", state.Status)
		}
		if state.Status == "complete" {
			return finalOutcome(writer, state.Completed)
		}
		if err := verifyManifestReceipts(c, caseSHA, rt.EvidenceDir, state.Completed, writer.events); err != nil {
			return Outcome{}, fmt.Errorf("completed receipts no longer verify before resume: %w", err)
		}
	}
	rootPhase := OwnerRootPhasePreflight
	if c.HostKind == HostKindOwnerLaptop && contains(state.Completed, "install") {
		rootPhase = OwnerRootPhaseCompletion
	}
	if err := preflight(c, rt, writer, resume, state.Completed, rootPhase); err != nil {
		return outcomeFor(writer, err)
	}
	for _, action := range c.Actions {
		if contains(state.Completed, action.Kind) {
			continue
		}
		if err := runAction(c, action, rt, writer); err != nil {
			return outcomeFor(writer, err)
		}
		state.Completed = append(state.Completed, action.Kind)
		if rt.OnActionComplete != nil {
			if err := rt.OnActionComplete(action.Kind); err != nil {
				return outcomeFor(writer, err)
			}
		}
	}
	if err := finalChecks(c, caseSHA, rt, writer.events); err != nil {
		_ = writer.Append(EventRefused, "", "", err.Error(), nil)
		return outcomeFor(writer, err)
	}
	if err := writer.Append(EventComplete, "", "", "approved case completed", &Receipt{Kind: "case", HostKind: c.HostKind, CaseSHA256: caseSHA}); err != nil {
		return Outcome{}, err
	}
	return finalOutcome(writer, state.Completed)
}

func finalOutcome(writer *EventWriter, completed []string) (Outcome, error) {
	raw, err := os.ReadFile(writer.FilePath)
	if err != nil {
		return Outcome{}, err
	}
	if completed == nil {
		completed = []string{}
	}
	return Outcome{Status: "complete", Completed: completed, StatePath: writer.StatePath, EventDigest: digestBytes(raw)}, nil
}

func outcomeFor(writer *EventWriter, runErr error) (Outcome, error) {
	raw, _ := os.ReadFile(writer.FilePath)
	outcome := Outcome{Status: "failed", StatePath: writer.StatePath}
	if raw != nil {
		outcome.EventDigest = digestBytes(raw)
	}
	if events, _, err := ReadEvents(writer.FilePath, writer.Case, writer.CaseSHA); err == nil {
		outcome.Status = "failed"
		for _, event := range events {
			if event.Type == EventActionCompleted {
				outcome.Completed = append(outcome.Completed, event.Action)
			}
			if event.Type == EventRefused || event.Type == EventActionRefused {
				outcome.Status = "refused"
			}
		}
	}
	return outcome, runErr
}

func validateStateDir(c ApprovedCase, stateDir string) error {
	if stateDir == "" || !filepath.IsAbs(stateDir) {
		return fmt.Errorf("--state-dir must be an absolute path inside the approved data root")
	}
	slashed := strings.ReplaceAll(stateDir, `\`, `/`)
	windowsForm := stateDir
	if runtime.GOOS != "windows" {
		// Linux synthetic tests use Windows-shaped case paths with a temporary
		// local state directory; only the test host boundary enforces the root.
		if strings.HasPrefix(slashed, "/") && !strings.Contains(slashed, ":") {
			if strings.TrimSpace(c.DataRoot) == "" {
				return fmt.Errorf("approved case data_root is missing")
			}
			return nil
		}
		windowsForm = strings.ReplaceAll(stateDir, "/", `\`)
	}
	if err := validateWindowsPath("state_dir", windowsForm); err != nil {
		return fmt.Errorf("state directory is outside an approved Windows path: %w", err)
	}
	if !sameOrChildPath(c.DataRoot, windowsForm) {
		return fmt.Errorf("state directory must be inside the approved data_root")
	}
	return nil
}

func preflight(c ApprovedCase, rt Runtime, writer *EventWriter, resume bool, completed []string, phase OwnerRootPhase) error {
	if err := checkOwnerHostPhase(c, rt.Host, phase); err != nil {
		return refuse(writer, "", "host_refused", err)
	}
	interactive, err := rt.Host.Interactive()
	if err != nil || !interactive {
		return refuse(writer, "", "non_interactive", fmt.Errorf("an interactive ordinary-user desktop session is required"))
	}
	elevated, err := rt.Host.Elevated()
	if err != nil || elevated {
		return refuse(writer, "", "elevated", fmt.Errorf("elevated sessions are refused; no UAC or security prompt will be handled"))
	}
	if prompt, err := rt.Host.SecurityPromptVisible(); err != nil || prompt {
		return refuse(writer, "", "security_prompt", fmt.Errorf("an unexpected security prompt is visible; it will not be dismissed"))
	}
	owner := c.HostKind == HostKindOwnerLaptop
	if !owner {
		for _, path := range c.PersonalInstallPath {
			present, err := rt.Host.PersonalInstallPresent(path)
			if err != nil {
				return refuse(writer, "", "scope_unknown", err)
			}
			if present {
				return refuse(writer, "", "personal_install_present", fmt.Errorf("personal install or scope collision detected; it was left untouched"))
			}
		}
	}
	artifacts := []struct {
		name string
		id   FileIdentity
	}{{"installer", c.Installer}, {"rollback_image", c.RollbackImage}}
	skipRetiredSourceApp := false
	if owner && phase == OwnerRootPhaseCompletion {
		if plan, planErr := OwnerInstallRootPlan(c); planErr == nil && OwnerRetirementEligible(c, plan) {
			skipRetiredSourceApp = true
		}
	}
	if owner && c.ExistingMachine != nil {
		if !skipRetiredSourceApp {
			artifacts = append(artifacts, struct {
				name string
				id   FileIdentity
			}{"source_app", c.ExistingMachine.SourceApp})
		}
		artifacts = append(artifacts, struct {
			name string
			id   FileIdentity
		}{"recoverable_baseline", c.ExistingMachine.RecoverableBaseline})
	}
	for _, artifact := range artifacts {
		sha, size, err := rt.Host.FileIdentity(artifact.id.Path)
		if err != nil {
			return refuse(writer, "", "artifact_unreadable", fmt.Errorf("%s: %w", artifact.name, err))
		}
		if sha != artifact.id.SHA256 || size != artifact.id.Bytes {
			return refuse(writer, "", "artifact_digest_mismatch", fmt.Errorf("%s does not match the independently approved digest and byte count", artifact.name))
		}
	}
	if owner && c.ExistingMachine != nil {
		futureTarget, err := OwnerInstallApplicationTarget(c)
		if err != nil {
			return refuse(writer, "", "future_app_invalid", err)
		}
		exists, err := rt.Host.PersonalInstallPresent(futureTarget.Path)
		if err != nil {
			return refuse(writer, "", "scope_unknown", err)
		}
		if exists {
			sha, size, err := rt.Host.FileIdentity(futureTarget.Path)
			if err != nil || sha != futureTarget.SHA256 || size != futureTarget.Bytes {
				return refuse(writer, "", "future_app_mismatch", fmt.Errorf("future application executable already exists with a mismatched pinned post-install identity"))
			}
		}
	}
	associations, err := rt.Host.Associations(PreservedProbes(c))
	if err != nil || !digestPattern.MatchString(associations) {
		return refuse(writer, "", "associations_unreadable", fmt.Errorf("cannot capture association baseline"))
	}
	preservedDigest, ownedTargetsDigest, ownedRegistrationDigest := "", "", ""
	if owner && c.ExistingMachine != nil {
		preservedDigest, err = rt.Host.PathSetDigest(preservationPaths(c))
		if err != nil || !digestPattern.MatchString(preservedDigest) {
			return refuse(writer, "", "preservation_unreadable", fmt.Errorf("cannot capture outside-scope preservation baseline"))
		}
		ownedTargetsDigest, err = rt.Host.PathSetDigest(c.ExistingMachine.OwnedTargets)
		if err != nil || !digestPattern.MatchString(ownedTargetsDigest) {
			return refuse(writer, "", "owned_target_unreadable", fmt.Errorf("cannot capture owned-target baseline"))
		}
		ownedRegistrationDigest, err = rt.Host.Associations(c.ExistingMachine.OwnedRegistrationProbes)
		if err != nil || !digestPattern.MatchString(ownedRegistrationDigest) {
			return refuse(writer, "", "associations_unreadable", fmt.Errorf("cannot capture owned registration baseline"))
		}
	}
	footprint, err := rt.Host.DirectoryFootprint(c.DataRoot)
	if err != nil {
		return refuse(writer, "", "footprint_unreadable", err)
	}
	diskFree, err := rt.Host.DiskFree(c.DataRoot)
	if err != nil {
		return refuse(writer, "", "disk_unreadable", err)
	}
	if resume {
		baseline, ok := preflightBaseline(writer.events)
		if !ok || baseline.HostKind != c.HostKind || baseline.AssociationsDigest != associations {
			return refuse(writer, "", "associations_changed", fmt.Errorf("associations changed since the original preflight; refusing to resume"))
		}
		if owner && baseline.PreservedDigest != preservedDigest {
			return refuse(writer, "", "preservation_changed", fmt.Errorf("outside-scope personal or profile data changed since the original preflight; refusing to resume"))
		}
		return nil
	}
	receipt := &Receipt{
		Kind: "preflight", HostKind: c.HostKind, CaseSHA256: writer.CaseSHA, AssociationsDigest: associations,
		PreservedDigest: preservedDigest, OwnedTargetsDigest: ownedTargetsDigest,
		OwnedRegistrationDigest: ownedRegistrationDigest,
		DiskFreeBeforeBytes:     diskFree, FootprintBeforeBytes: footprint,
	}
	if c.HostKind == HostKindOwnerLaptop && c.ExistingMachine != nil {
		receipt.SourceAppSHA256 = c.ExistingMachine.SourceApp.SHA256
		receipt.BaselineSHA256 = c.ExistingMachine.RecoverableBaseline.SHA256
		receipt.PriorInstallerSHA256 = c.ExistingMachine.PriorInstallerDigest
	}
	if err := writer.Append(EventPreflight, "", "", "preflight verified approved artifacts, host kind and scope", receipt); err != nil {
		return err
	}
	_ = completed
	return nil
}

func preflightBaseline(events []Event) (Receipt, bool) {
	for _, event := range events {
		if event.Type == EventPreflight && event.Receipt != nil {
			return *event.Receipt, true
		}
	}
	return Receipt{}, false
}

func refuse(writer *EventWriter, action, reason string, cause error) error {
	eventType := EventRefused
	if action != "" {
		eventType = EventActionRefused
	}
	_ = writer.Append(eventType, action, "", reason, nil)
	return fmt.Errorf("%s: %w", reason, cause)
}

func runAction(c ApprovedCase, action ApprovedAction, rt Runtime, writer *EventWriter) error {
	if prompt, err := rt.Host.SecurityPromptVisible(); err != nil || prompt {
		return refuse(writer, action.Kind, "security_prompt", fmt.Errorf("unexpected security prompt visible before action %q", action.Kind))
	}
	interactive, err := rt.Host.Interactive()
	if err != nil || !interactive {
		return refuse(writer, action.Kind, "non_interactive", fmt.Errorf("interactive session required"))
	}
	elevated, err := rt.Host.Elevated()
	if err != nil || elevated {
		return refuse(writer, action.Kind, "elevated", fmt.Errorf("elevated session refused"))
	}
	if c.HostKind == HostKindOwnerLaptop {
		if err := writeOwnedWindowTargets(rt.WindowIdentityPath, c); err != nil {
			return refuse(writer, action.Kind, "window_identity_invalid", err)
		}
	}
	for _, scope := range RequiredConsents[action.Kind] {
		granted, err := rt.Prompter.Confirm(action.Kind, scope,
			fmt.Sprintf("Approve %s for %s? Type YES to grant, anything else refuses.", scope, action.Kind))
		if err != nil || !granted {
			return refuse(writer, action.Kind, "consent_"+scope, fmt.Errorf("human consent declined or unavailable for %s", scope))
		}
		if prompt, err := rt.Host.SecurityPromptVisible(); err != nil || prompt {
			return refuse(writer, action.Kind, "security_prompt", fmt.Errorf("security prompt appeared during consent; refusing"))
		}
		receipt := &Receipt{Kind: "consent", HostKind: c.HostKind, Action: action.Kind, Scope: scope, CaseSHA256: writer.CaseSHA}
		if err := writer.Append(EventConsent, action.Kind, scope, "", receipt); err != nil {
			return err
		}
	}
	assocBefore, err := rt.Host.Associations(PreservedProbes(c))
	if err != nil {
		return refuse(writer, action.Kind, "associations_unreadable", err)
	}
	owner := c.HostKind == HostKindOwnerLaptop
	preservedBefore := ""
	if owner && c.ExistingMachine != nil {
		if preservedBefore, err = rt.Host.PathSetDigest(preservationPaths(c)); err != nil {
			return refuse(writer, action.Kind, "preservation_unreadable", err)
		}
	}
	footprintBefore, err := rt.Host.DirectoryFootprint(c.DataRoot)
	if err != nil {
		return refuse(writer, action.Kind, "footprint_unreadable", errors.New("could not measure the approved data directory"))
	}
	observer, err := newStorageObserver(c, rt.EvidenceDir, rt.Host, rt.StorageSampleInterval)
	if err != nil {
		return refuse(writer, action.Kind, "disk_unreadable", err)
	}
	if err := writer.Append(EventActionStarted, action.Kind, "", "recorder handoff to operator", nil); err != nil {
		return err
	}
	releasePath := ""
	if action.Kind == "install" {
		releasePath = c.Installer.Path
	}
	priorVersion := ""
	if action.Kind == "update" {
		priorVersion = c.PriorVersion
	}
	request := RecorderRequest{
		Recorder: rt.Recorder, FFmpeg: rt.FFmpeg, Ffprobe: rt.Ffprobe, OutputDir: rt.EvidenceDir,
		HostKind: c.HostKind,
		Scenario: c.Scenario, ReleaseID: c.ReleaseID, ReleaseVersion: c.ReleaseVersion,
		PriorVersion: priorVersion, GuestSubject: c.Subject, GuestCaseDigest: writer.CaseSHA,
		Profile: c.SyntheticProfile, RunID: c.RunID, Kind: action.Kind, ReleasePath: releasePath,
		Witnesses:       append([]string(nil), action.Witnesses...),
		OwnedWindowOnly: rt.OwnedWindowOnly, WindowIdentityPath: rt.WindowIdentityPath,
	}
	observer.start()
	defer observer.stop()
	runErr := rt.Host.RunRecorder(request)
	observer.stop()
	if prompt, err := rt.Host.SecurityPromptVisible(); err != nil || prompt {
		_ = writer.Append(EventActionFailed, action.Kind, "", "security_prompt", nil)
		return fmt.Errorf("unexpected security prompt appeared during %s; recording was stopped without interacting with the prompt", action.Kind)
	}
	if runErr != nil {
		_ = writer.Append(EventActionFailed, action.Kind, "", "recorder_failed", nil)
		return fmt.Errorf("recorder failed for %s: %w", action.Kind, runErr)
	}
	receipt, err := verifyRecording(c, action, rt, writer.CaseSHA)
	if err != nil {
		_ = writer.Append(EventActionFailed, action.Kind, "", "receipt_mismatch", nil)
		return fmt.Errorf("recording receipt for %s was rejected: %w", action.Kind, err)
	}
	if owner && action.Kind == "install" {
		target, err := OwnerInstallApplicationTarget(c)
		if err != nil {
			_ = writer.Append(EventActionFailed, action.Kind, "", "future_app_invalid", nil)
			return fmt.Errorf("pinned install application target became invalid during install: %w", err)
		}
		sha, size, err := rt.Host.FileIdentity(target.Path)
		if err != nil || sha != target.SHA256 || size != target.Bytes {
			_ = writer.Append(EventActionFailed, action.Kind, "", "installed_app_mismatch", nil)
			return fmt.Errorf("installed application executable does not match the pinned post-install identity")
		}
		if err := checkOwnerHostPhase(c, rt.Host, OwnerRootPhaseCompletion); err != nil {
			_ = writer.Append(EventActionFailed, action.Kind, "", "host_protection_changed", nil)
			return fmt.Errorf("host root protections changed during install: %w", err)
		}
	}
	if rt.VerifyRecording != nil {
		if err := rt.VerifyRecording(c, action, RecordingReceipt{
			Kind: receipt.Kind, SHA256: receipt.SHA256, Bytes: receipt.Bytes, DurationMs: receipt.DurationMs,
			Width: receipt.Width, Height: receipt.Height,
		}); err != nil {
			_ = writer.Append(EventActionFailed, action.Kind, "", "media_rejected", nil)
			return fmt.Errorf("recording media for %s was rejected: %w", action.Kind, err)
		}
	}
	assocAfter, err := rt.Host.Associations(PreservedProbes(c))
	if err != nil || assocAfter != assocBefore {
		_ = writer.Append(EventActionFailed, action.Kind, "", "associations_changed", nil)
		return fmt.Errorf("file associations changed during %s; stopping without reverting", action.Kind)
	}
	receipt.HostKind = c.HostKind
	if owner && c.ExistingMachine != nil {
		preservedAfter, err := rt.Host.PathSetDigest(preservationPaths(c))
		if err != nil || preservedAfter != preservedBefore {
			_ = writer.Append(EventActionFailed, action.Kind, "", "preservation_changed", nil)
			return fmt.Errorf("outside-scope personal or profile data changed during %s; stopping without reverting", action.Kind)
		}
		ownedAfter, err := rt.Host.PathSetDigest(c.ExistingMachine.OwnedTargets)
		if err != nil {
			_ = writer.Append(EventActionFailed, action.Kind, "", "owned_target_unreadable", nil)
			return fmt.Errorf("cannot record owned-target outcome for %s", action.Kind)
		}
		ownedRegAfter, err := rt.Host.Associations(c.ExistingMachine.OwnedRegistrationProbes)
		if err != nil {
			_ = writer.Append(EventActionFailed, action.Kind, "", "associations_unreadable", nil)
			return fmt.Errorf("cannot record owned registration outcome for %s", action.Kind)
		}
		receipt.PreservedDigest = preservedAfter
		receipt.OwnedTargetsDigest = ownedAfter
		receipt.OwnedRegistrationDigest = ownedRegAfter
		if ownedAfter == "" || ownedRegAfter == "" {
			_ = writer.Append(EventActionFailed, action.Kind, "", "outcome_missing", nil)
			return fmt.Errorf("owned-target outcome was not recorded for %s", action.Kind)
		}
	}
	footprintAfter, err := rt.Host.DirectoryFootprint(c.DataRoot)
	if err != nil {
		_ = writer.Append(EventActionFailed, action.Kind, "", "footprint_unreadable", nil)
		return errors.New("could not measure the approved data directory after recording")
	}
	storageDrives, err := observer.finish()
	if err != nil {
		_ = writer.Append(EventActionFailed, action.Kind, "", "disk_unreadable", nil)
		return fmt.Errorf("storage observation failed for %s: %w", action.Kind, err)
	}
	dataDrive, _ := windowsDriveLetter(c.DataRoot)
	for _, drive := range storageDrives {
		if drive.Drive == dataDrive {
			receipt.DiskFreeBeforeBytes = *drive.BaselineFreeBytes
			receipt.DiskFreeAfterBytes = *drive.FinalFreeBytes
			break
		}
	}
	receipt.AssociationsDigest = assocAfter
	receipt.FootprintBeforeBytes = footprintBefore
	receipt.FootprintAfterBytes = footprintAfter
	receipt.StorageDrives = storageDrives
	receipt.Action = action.Kind
	if err := writer.Append(EventActionCompleted, action.Kind, "", "", receipt); err != nil {
		return err
	}
	return nil
}

func verifyRecording(c ApprovedCase, action ApprovedAction, rt Runtime, caseSHA string) (*Receipt, error) {
	manifestPath := filepath.Join(rt.EvidenceDir, "evidence.json")
	raw, err := readBoundedRegular(manifestPath, windowsevidence.MaxManifestEntryBytes)
	if err != nil {
		return nil, fmt.Errorf("read evidence.json: %w", err)
	}
	pack, err := windowsevidence.DecodePack(raw)
	if err != nil {
		return nil, err
	}
	if err := verifyPackIdentity(c, pack, caseSHA); err != nil {
		return nil, err
	}
	var found *windowsevidence.Recording
	for i := range pack.Recordings {
		if pack.Recordings[i].Kind == action.Kind {
			found = &pack.Recordings[i]
			break
		}
	}
	if found == nil {
		return nil, fmt.Errorf("evidence manifest has no %s recording", action.Kind)
	}
	abs := filepath.Join(rt.EvidenceDir, filepath.FromSlash(found.Path))
	sha, size, err := rt.Host.FileIdentity(abs)
	if err != nil {
		return nil, err
	}
	if sha != found.SHA256 || size != found.Bytes {
		return nil, fmt.Errorf("recording bytes differ from the manifest")
	}
	if err := verifyRecordingAgainstCase(c, action.Kind, found); err != nil {
		return nil, err
	}
	return &Receipt{
		Kind: "recording", RecordingID: found.ID, Action: action.Kind, SHA256: found.SHA256, Bytes: found.Bytes,
		DurationMs: found.DurationMs, Width: found.Width, Height: found.Height,
	}, nil
}

func verifyPackIdentity(c ApprovedCase, pack windowsevidence.Pack, caseSHA string) error {
	if pack.Scenario != c.Scenario || pack.RunID != c.RunID || pack.SyntheticProfile != c.SyntheticProfile ||
		pack.Target != GuestTarget || pack.Subject != c.Subject || pack.CaseSHA256 != caseSHA {
		return fmt.Errorf("evidence manifest identity does not match the approved case")
	}
	switch c.HostKind {
	case HostKindOwnerLaptop:
		if pack.HostKind == HostKindDisposableLab {
			return fmt.Errorf("owner_laptop evidence declares disposable_lab host kind")
		}
		if pack.HostKind != "" && pack.HostKind != HostKindOwnerLaptop {
			return fmt.Errorf("owner_laptop evidence declares unsupported host kind %q", pack.HostKind)
		}
		if err := ownerCaptureExpectation(c).ValidatePack(pack); err != nil {
			return fmt.Errorf("owner_laptop capture proof rejected: %w", err)
		}
		for i := range pack.Recordings {
			if err := verifyRecordingAgainstCase(c, pack.Recordings[i].Kind, &pack.Recordings[i]); err != nil {
				return err
			}
		}
	case HostKindDisposableLab:
		if pack.HostKind == HostKindOwnerLaptop {
			return fmt.Errorf("disposable_lab evidence declares owner_laptop host kind")
		}
	}
	return nil
}

func verifyRecordingAgainstCase(c ApprovedCase, kind string, recording *windowsevidence.Recording) error {
	if recording.Kind != kind || recording.Release.ID != c.ReleaseID || recording.Release.Version != c.ReleaseVersion {
		return fmt.Errorf("recording release does not match the approved release")
	}
	if c.HostKind == HostKindOwnerLaptop {
		if err := ownerCaptureExpectation(c).ValidateRecording(*recording); err != nil {
			return fmt.Errorf("owner_laptop capture proof rejected: %w", err)
		}
	}
	if kind == "update" {
		if recording.Release.PriorVersion == "" || recording.Release.PriorVersion != c.PriorVersion ||
			recording.Release.PriorVersion == recording.Release.Version {
			return fmt.Errorf("update recording prior_version does not match the distinct approved prior version")
		}
	} else if recording.Release.PriorVersion != "" {
		return fmt.Errorf("recording %q must not carry prior_version", kind)
	}
	byRole := map[string]windowsevidence.Artifact{}
	for _, artifact := range recording.Artifacts {
		byRole[artifact.Role] = artifact
	}
	releaseSHA := ""
	if recording.Release.ArtifactSHA256 != nil {
		releaseSHA = *recording.Release.ArtifactSHA256
	}
	if c.HostKind == HostKindOwnerLaptop {
		if err := validateOwnerArtifactRoles(kind, recording.Artifacts); err != nil {
			return err
		}
		if kind == "install" {
			target, err := OwnerInstallApplicationTarget(c)
			if err != nil {
				return err
			}
			app := byRole["application_executable"]
			if app.State != "present" || app.SHA256 != target.SHA256 {
				return fmt.Errorf("owner_laptop install application_executable digest does not match the pinned post-install approved hash")
			}
			if recording.ClipCount < 2 {
				return fmt.Errorf("owner_laptop install evidence must capture the installer window then the application window")
			}
			bound := false
			for _, item := range recording.Discontinuities {
				if item.Reason == "target_switched" && item.FromSHA256 == c.Installer.SHA256 && item.ToSHA256 == target.SHA256 {
					bound = true
					break
				}
			}
			if !bound {
				return fmt.Errorf("owner_laptop install evidence must bind a target switch from the approved installer digest to the pinned post-install application digest")
			}
		}
	}
	switch kind {
	case "install":
		installer := byRole["installer"]
		if installer.State != "present" || installer.SHA256 != c.Installer.SHA256 || installer.Bytes != c.Installer.Bytes ||
			releaseSHA != c.Installer.SHA256 {
			return fmt.Errorf("install release artifact digest does not match the approved installer")
		}
	case "update":
		update := byRole["update_artifact"]
		if update.State != "present" || releaseSHA == "" || update.SHA256 != releaseSHA {
			return fmt.Errorf("update release artifact does not match the approved update witness")
		}
		if update.SHA256 == c.Installer.SHA256 || update.SHA256 == c.RollbackImage.SHA256 {
			return fmt.Errorf("update artifact must be distinct from the installer and rollback image")
		}
	case "restore":
		source := byRole["restore_source"]
		if source.State != "present" || source.SHA256 != c.RollbackImage.SHA256 || source.Bytes != c.RollbackImage.Bytes {
			return fmt.Errorf("restore_source witness does not match the approved rollback image")
		}
	}
	return nil
}
func finalChecks(c ApprovedCase, caseSHA string, rt Runtime, events []Event) error {
	interactive, err := rt.Host.Interactive()
	if err != nil || !interactive {
		return fmt.Errorf("interactive session required at completion")
	}
	if prompt, err := rt.Host.SecurityPromptVisible(); err != nil || prompt {
		return fmt.Errorf("security prompt visible at completion")
	}
	artifacts := []FileIdentity{c.Installer, c.RollbackImage}
	if c.HostKind == HostKindOwnerLaptop && c.ExistingMachine != nil {
		if err := checkOwnerHostPhase(c, rt.Host, OwnerRootPhaseCompletion); err != nil {
			return fmt.Errorf("host root protections changed during qualification: %w", err)
		}
		target, err := OwnerInstallApplicationTarget(c)
		if err != nil {
			return err
		}
		artifacts = append(artifacts, c.ExistingMachine.RecoverableBaseline, target)
	}
	for _, artifact := range artifacts {
		sha, size, err := rt.Host.FileIdentity(artifact.Path)
		if err != nil || sha != artifact.SHA256 || size != artifact.Bytes {
			return fmt.Errorf("approved artifact changed during qualification")
		}
	}
	completed := make([]string, 0, len(c.Actions))
	for _, action := range c.Actions {
		completed = append(completed, action.Kind)
	}
	return verifyManifestReceipts(c, caseSHA, filepath.Join(rt.StateDir, "evidence"), completed, events)
}

func verifyManifestReceipts(c ApprovedCase, caseSHA, evidenceDir string, completed []string, events []Event) error {
	manifestPath := filepath.Join(evidenceDir, "evidence.json")
	if _, err := os.Lstat(manifestPath); os.IsNotExist(err) {
		if len(completed) == 0 {
			return nil
		}
		return fmt.Errorf("state reports completed actions but evidence.json is missing")
	}
	raw, err := readBoundedRegular(manifestPath, windowsevidence.MaxManifestEntryBytes)
	if err != nil {
		return err
	}
	pack, err := windowsevidence.DecodePack(raw)
	if err != nil {
		return err
	}
	if err := verifyPackIdentity(c, pack, caseSHA); err != nil {
		return err
	}
	if len(pack.Recordings) != len(completed) {
		return fmt.Errorf("evidence manifest recordings do not exactly match completed approved actions")
	}
	byKind := map[string]windowsevidence.Recording{}
	for _, rec := range pack.Recordings {
		byKind[rec.Kind] = rec
	}
	receipts := map[string]*Receipt{}
	for _, event := range events {
		if event.Type == EventActionCompleted && event.Receipt != nil {
			if _, duplicate := receipts[event.Action]; duplicate {
				return fmt.Errorf("duplicate completion receipt for %q", event.Action)
			}
			receipts[event.Action] = event.Receipt
		}
	}
	for _, kind := range completed {
		rec, ok := byKind[kind]
		if !ok {
			return fmt.Errorf("completed action %q has no manifest recording", kind)
		}
		if err := verifyRecordingAgainstCase(c, kind, &rec); err != nil {
			return err
		}
		receipt, ok := receipts[kind]
		if !ok || receipt.RecordingID != rec.ID || receipt.Action != rec.Kind ||
			receipt.SHA256 != rec.SHA256 || receipt.Bytes != rec.Bytes ||
			receipt.DurationMs != rec.DurationMs || receipt.Width != rec.Width || receipt.Height != rec.Height {
			return fmt.Errorf("completed action %q receipt does not match its manifest recording identity", kind)
		}
	}
	return nil
}

// verifyMediaWithWindowsevidence is kept callable by production wiring so the
// guest reuses the controller's validated-media owner when ffprobe is present.
func VerifyMedia(evidenceDir string) error {
	_, err := windowsevidence.DefaultVerifier().VerifyDir(context.Background(), evidenceDir)
	return err
}

// Keep json import used for future receipt compatibility checks.
var _ = json.Marshal
