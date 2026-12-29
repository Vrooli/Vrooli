// Package windowslifecycle validates an already attended Windows guest
// qualification against an immutable approved guest case, subject and durable
// evidence. It never installs, uninstalls, records, prompts or executes any
// native lifecycle action.
package windowslifecycle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"scenario-to-desktop/cli/internal/windowsguest"

	"github.com/vrooli/api-core/nodereach/jobcase"
	"github.com/vrooli/api-core/windowsevidence"
)

const (
	SchemaVersion              = jobcase.LifecycleSchema
	Authority                  = jobcase.LifecycleAuthority
	OwnerSchemaVersion         = "windows-owner-lifecycle-result/v1"
	OwnerAuthority             = "owner_host_existing_machine"
	OwnerBundleResultMember    = "owner-lifecycle-result.json"
	OwnerBundleAssertionMember = "owner-machine-assertion.json"
	maxFileBytes               = 64 << 10
	maxBundle                  = jobcase.MaxLifecycleBytes
)

type Request struct {
	Installer        string
	InstallerDigest  string
	Scenario         string
	RunID            string
	SyntheticProfile string
	Output           string
	GuestCase        string
	GuestCaseDigest  string
	GuestEvidence    string
	GuestSubject     string
}

// Phase, Result and MachineAssertion reuse the controller-owned lifecycle
// proof contract so the CLI and Bridge validate exactly the same required
// fields and ordered phases.
type Phase = jobcase.LifecyclePhase
type Result = jobcase.LifecycleResult
type MachineAssertion = jobcase.LifecycleMachineAssertion

type Outcome struct {
	Result      Result
	OwnerResult *OwnerResult
	HostKind    string
	OutputPath  string
	ExitCode    int32
	Failure     error
}

// OwnerResult is the bounded owner-host existing-machine qualification result.
// It is deliberately a different schema and authority from the disposable-lab
// Bridge contract: DisposableWorker and CleanInstallProof are always false.
type OwnerResult struct {
	SchemaVersion        string                   `json:"schema_version"`
	HostKind             string                   `json:"host_kind"`
	Scenario             string                   `json:"scenario"`
	RunID                string                   `json:"run_id"`
	InstallerSHA256      string                   `json:"installer_sha256"`
	PriorInstallerSHA256 string                   `json:"prior_installer_sha256"`
	SourceAppSHA256      string                   `json:"source_app_sha256"`
	Status               string                   `json:"status"`
	ExitCode             int32                    `json:"exit_code"`
	OS                   string                   `json:"os"`
	Arch                 string                   `json:"arch"`
	SyntheticProfile     string                   `json:"synthetic_profile"`
	Target               string                   `json:"target"`
	Authority            string                   `json:"authority"`
	ProofAuthority       bool                     `json:"proof_authority"`
	CleanInstallProof    bool                     `json:"clean_install_proof"`
	Phases               []jobcase.LifecyclePhase `json:"phases"`
}

// OwnerMachineAssertion binds an owner-host result digest to the real owner
// laptop that observed it. It never marks the laptop disposable.
type OwnerMachineAssertion struct {
	SchemaVersion     string    `json:"schema_version"`
	Status            string    `json:"status"`
	HostKind          string    `json:"host_kind"`
	OS                string    `json:"os"`
	Architecture      string    `json:"architecture"`
	TargetOwned       bool      `json:"target_owned"`
	DisposableWorker  bool      `json:"disposable_worker"`
	CleanInstallProof bool      `json:"clean_install_proof"`
	ObservedAt        time.Time `json:"observed_at"`
	ResultDigest      string    `json:"result_digest"`
}

func validDigest(value string) bool {
	if len(value) != len("sha256:")+64 || !strings.HasPrefix(value, "sha256:") {
		return false
	}
	for _, c := range value[len("sha256:"):] {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func validOwnerPhaseName(name string) bool {
	switch name {
	case "install", "expansion", "update", "restore", "removal":
		return true
	}
	return false
}

// Valid checks the owner-host proof shape. It never claims disposable-lab
// authority or clean-install proof.
func (r OwnerResult) Valid() bool {
	if r.SchemaVersion != OwnerSchemaVersion || r.HostKind != windowsguest.HostKindOwnerLaptop ||
		r.Scenario == "" || r.RunID == "" || !validDigest(r.InstallerSHA256) ||
		!validDigest(r.PriorInstallerSHA256) || !validDigest(r.SourceAppSHA256) ||
		r.Status != "passed" || r.ExitCode != 0 || r.OS != "windows" || r.Arch != "amd64" ||
		r.SyntheticProfile == "" || r.Target != windowsguest.GuestTarget ||
		r.Authority != OwnerAuthority || r.ProofAuthority || r.CleanInstallProof || len(r.Phases) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, phase := range r.Phases {
		if !validOwnerPhaseName(phase.Phase) || seen[phase.Phase] || phase.Status != "passed" || phase.ExitCode != 0 || phase.DurationMs < 0 {
			return false
		}
		seen[phase.Phase] = true
	}
	return seen["install"]
}

// ValidFor binds an owner assertion to its exact result digest and keeps the
// disposable flag false.
func (a OwnerMachineAssertion) ValidFor(resultDigest string) bool {
	return a.SchemaVersion == OwnerSchemaVersion && a.Status == "passed" &&
		a.HostKind == windowsguest.HostKindOwnerLaptop && a.OS == "windows" && a.Architecture == "amd64" &&
		a.TargetOwned && !a.DisposableWorker && !a.CleanInstallProof &&
		!a.ObservedAt.IsZero() && a.ResultDigest == resultDigest && validDigest(resultDigest)
}

type Runtime struct {
	Host     Platform
	Verifier windowsevidence.Verifier
	Now      func() time.Time
}

func validateOutput(output string) error {
	if output == "" || output != strings.TrimSpace(output) || strings.ContainsAny(output, "\x00\r\n") || !filepath.IsAbs(output) {
		return fmt.Errorf("--lifecycle-output must be an absolute new file path")
	}
	for _, part := range strings.FieldsFunc(output, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return fmt.Errorf("--lifecycle-output must not contain path escapes")
		}
	}
	if _, err := os.Lstat(output); err == nil {
		return fmt.Errorf("--lifecycle-output must name a new file")
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect --lifecycle-output: %w", err)
	}
	return nil
}

func sameLocalPath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	return errA == nil && errB == nil && filepath.Clean(aa) == filepath.Clean(bb)
}

// Run validates the explicit immutable guest case, digest, subject and
// completed attended evidence. Disposable lab cases keep the Bridge reviewed
// disposable-only contract. Owner laptop cases use a distinct existing-machine
// contract and never produce disposable-lab or clean-install claims. It refuses
// before writing output when any approval or proof is missing, swapped or
// ambiguous.
func Run(ctx context.Context, rt Runtime, request Request) (Outcome, error) {
	host := rt.Host
	if host == nil {
		return Outcome{}, fmt.Errorf("read-only guest platform is required")
	}
	hostOS, hostArch := host.Platform()
	if hostOS != "windows" || hostArch != "amd64" {
		return Outcome{}, fmt.Errorf("lifecycle qualification requires a native windows/amd64 host (got %s/%s)", hostOS, hostArch)
	}
	if request.GuestCase == "" || request.GuestCaseDigest == "" || request.GuestEvidence == "" || request.GuestSubject == "" {
		return Outcome{}, fmt.Errorf("refused: installer path and digest alone are not an approved qualification; guest case, case digest, subject and attended evidence are required")
	}
	if err := validateOutput(request.Output); err != nil {
		return Outcome{}, err
	}
	if sameLocalPath(request.Output, request.GuestCase) || sameLocalPath(request.Output, request.GuestEvidence) {
		return Outcome{}, fmt.Errorf("lifecycle output cannot alias the approved case or attended evidence")
	}
	c, _, caseSHA, err := windowsguest.LoadCase(request.GuestCase)
	if err != nil {
		return Outcome{}, err
	}
	if request.GuestCaseDigest != caseSHA {
		return Outcome{}, fmt.Errorf("approved guest case digest does not match the exact case bytes")
	}
	if c.Subject != request.GuestSubject {
		return Outcome{}, fmt.Errorf("guest subject does not match the approved case subject")
	}

	if c.HostKind == windowsguest.HostKindDisposableLab {
		reviewed := jobcase.Job{
			Scenario: "scenario-to-desktop", Verb: jobcase.LifecycleQualify, Arch: "amd64",
			Args: []string{
				"--installer", reviewWindowsPath(request.Installer),
				"--installer-digest", request.InstallerDigest,
				"--scenario", request.Scenario,
				"--run-id", request.RunID,
				"--synthetic-profile", request.SyntheticProfile,
				"--guest-case", reviewWindowsPath(request.GuestCase),
				"--guest-case-digest", request.GuestCaseDigest,
				"--guest-evidence", reviewWindowsPath(request.GuestEvidence),
				"--guest-subject", request.GuestSubject,
			},
		}
		target, err := reviewed.LifecycleCase()
		if err != nil {
			return Outcome{}, fmt.Errorf("lifecycle arguments do not match the reviewed Windows case")
		}
		if target.GuestCaseDigest != request.GuestCaseDigest || target.GuestSubject != request.GuestSubject {
			return Outcome{}, fmt.Errorf("reviewed guest case identity is ambiguous")
		}
		if target.Scenario != c.Scenario || target.RunID != c.RunID || target.SyntheticProfile != c.SyntheticProfile ||
			target.InstallerDigest != c.Installer.SHA256 || normalizeWindowsPath(request.Installer) != normalizeWindowsPath(c.Installer.Path) {
			return Outcome{}, fmt.Errorf("reviewed Bridge args do not match the immutable approved guest case (swapped paths or identity refused)")
		}
		for _, artifact := range []windowsguest.FileIdentity{c.Installer, c.RollbackImage} {
			sha, size, err := host.FileIdentity(artifact.Path)
			if err != nil {
				return Outcome{}, fmt.Errorf("approved artifact is missing or unreadable: %w", err)
			}
			if sha != artifact.SHA256 || size != artifact.Bytes {
				return Outcome{}, fmt.Errorf("approved installer or rollback image bytes do not match the immutable case")
			}
		}
		actions := map[string]bool{}
		for _, action := range c.Actions {
			actions[action.Kind] = true
		}
		for _, required := range []string{"install", "update", "restore", "removal"} {
			if !actions[required] {
				return Outcome{}, fmt.Errorf("approved guest case lacks required attended lifecycle evidence for %s", required)
			}
		}
		proof, err := windowsguest.VerifyAttended(ctx, request.GuestCase, request.GuestCaseDigest, request.GuestEvidence, request.GuestSubject, rt.Verifier)
		if err != nil {
			return Outcome{}, err
		}
		result := Result{
			SchemaVersion: SchemaVersion, Scenario: c.Scenario, RunID: c.RunID,
			InstallerSHA256: c.Installer.SHA256, Status: "passed", ExitCode: 0,
			OS: "windows", Arch: "amd64", SyntheticProfile: c.SyntheticProfile,
			Target: "windows-x64", Authority: Authority, ProofAuthority: false,
		}
		durations := actionDurations(proof.Events)
		for _, name := range jobcase.LifecyclePhases() {
			action := name
			if name == "launch" {
				action = "install"
			}
			duration := durations[action]
			if name == "launch" {
				duration = 0
			}
			result.Phases = append(result.Phases, Phase{Phase: name, Status: "passed", ExitCode: 0, DurationMs: duration})
		}
		observedAt := time.Now
		if rt.Now != nil {
			observedAt = rt.Now
		}
		if err := writeBundle(request.Output, result, observedAt().UTC().Truncate(time.Second)); err != nil {
			return Outcome{}, fmt.Errorf("write lifecycle qualification bundle: %w", err)
		}
		return Outcome{Result: result, HostKind: c.HostKind, OutputPath: request.Output, ExitCode: 0}, nil
	}

	// First-class owner-host existing-machine acceptance.
	if c.HostKind != windowsguest.HostKindOwnerLaptop || c.ExistingMachine == nil {
		return Outcome{}, fmt.Errorf("unsupported host_kind for lifecycle qualification")
	}
	if request.Scenario != c.Scenario || request.RunID != c.RunID || request.SyntheticProfile != c.SyntheticProfile ||
		request.InstallerDigest != c.Installer.SHA256 || normalizeWindowsPath(request.Installer) != normalizeWindowsPath(c.Installer.Path) {
		return Outcome{}, fmt.Errorf("reviewed request args do not match the immutable owner-laptop guest case (swapped paths or identity refused)")
	}
	for _, artifact := range []windowsguest.FileIdentity{
		c.Installer, c.RollbackImage, c.ExistingMachine.SourceApp, c.ExistingMachine.RecoverableBaseline,
	} {
		sha, size, err := host.FileIdentity(artifact.Path)
		if err != nil {
			return Outcome{}, fmt.Errorf("approved owner-host artifact is missing or unreadable: %w", err)
		}
		if sha != artifact.SHA256 || size != artifact.Bytes {
			return Outcome{}, fmt.Errorf("approved owner-host artifact bytes do not match the immutable case")
		}
	}
	actions := map[string]bool{}
	for _, action := range c.Actions {
		actions[action.Kind] = true
	}
	if !actions["install"] {
		return Outcome{}, fmt.Errorf("owner-laptop acceptance requires attended lifecycle evidence for install")
	}
	proof, err := windowsguest.VerifyAttended(ctx, request.GuestCase, request.GuestCaseDigest, request.GuestEvidence, request.GuestSubject, rt.Verifier)
	if err != nil {
		return Outcome{}, err
	}
	durations := actionDurations(proof.Events)
	ownerResult := OwnerResult{
		SchemaVersion: OwnerSchemaVersion, HostKind: windowsguest.HostKindOwnerLaptop,
		Scenario: c.Scenario, RunID: c.RunID, InstallerSHA256: c.Installer.SHA256,
		PriorInstallerSHA256: c.ExistingMachine.PriorInstallerDigest,
		SourceAppSHA256:      c.ExistingMachine.SourceApp.SHA256,
		Status:               "passed", ExitCode: 0, OS: "windows", Arch: "amd64",
		SyntheticProfile: c.SyntheticProfile, Target: windowsguest.GuestTarget,
		Authority: OwnerAuthority, ProofAuthority: false, CleanInstallProof: false,
	}
	for _, action := range proof.Case.Actions {
		ownerResult.Phases = append(ownerResult.Phases, Phase{
			Phase: action.Kind, Status: "passed", ExitCode: 0, DurationMs: durations[action.Kind],
		})
	}
	if !ownerResult.Valid() {
		return Outcome{}, fmt.Errorf("owner-host qualification result is incomplete")
	}
	observedAt := time.Now
	if rt.Now != nil {
		observedAt = rt.Now
	}
	if err := writeOwnerBundle(request.Output, ownerResult, observedAt().UTC().Truncate(time.Second)); err != nil {
		return Outcome{}, fmt.Errorf("write owner lifecycle qualification bundle: %w", err)
	}
	result := Result{
		SchemaVersion: OwnerSchemaVersion, Scenario: c.Scenario, RunID: c.RunID,
		InstallerSHA256: c.Installer.SHA256, Status: "passed", ExitCode: 0,
		OS: "windows", Arch: "amd64", SyntheticProfile: c.SyntheticProfile,
		Target: windowsguest.GuestTarget, Authority: OwnerAuthority, ProofAuthority: false,
		Phases: append([]Phase(nil), ownerResult.Phases...),
	}
	return Outcome{Result: result, OwnerResult: &ownerResult, HostKind: c.HostKind, OutputPath: request.Output, ExitCode: 0}, nil
}

func normalizeWindowsPath(value string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimRight(value, "/\\"), "/", "\\"))
}

// reviewWindowsPath converts a local Windows drive path to the single
// forward-slash form required by the shared Bridge case parser. POSIX test
// paths are already unambiguous and are left untouched.
func reviewWindowsPath(value string) string {
	if len(value) >= 2 && value[1] == ':' {
		return strings.ReplaceAll(value, "\\", "/")
	}
	return value
}

func actionDurations(events []windowsguest.Event) map[string]int64 {
	started := map[string]time.Time{}
	durations := map[string]int64{}
	for _, event := range events {
		if event.Type == windowsguest.EventActionStarted {
			started[event.Action] = event.At
		}
		if event.Type == windowsguest.EventActionCompleted {
			if start, ok := started[event.Action]; ok {
				ms := event.At.Sub(start).Milliseconds()
				if ms < 0 {
					ms = 0
				}
				durations[event.Action] = ms
			}
		}
	}
	return durations
}

func writeBundle(output string, result Result, observed time.Time) error {
	resultJSON, err := json.Marshal(result)
	if err != nil {
		return err
	}
	assertion := MachineAssertion{
		SchemaVersion: SchemaVersion, Status: result.Status, OS: "windows", Architecture: "amd64",
		TargetOwned: true, DisposableWorker: true, ObservedAt: observed, ResultDigest: digest(resultJSON),
	}
	assertionJSON, err := json.Marshal(assertion)
	if err != nil {
		return err
	}
	if len(resultJSON) == 0 || len(resultJSON) > maxFileBytes || len(assertionJSON) == 0 || len(assertionJSON) > maxFileBytes {
		return fmt.Errorf("bundle documents exceed 64 KiB")
	}
	var expanded bytes.Buffer
	archive := tar.NewWriter(&expanded)
	for _, member := range []struct {
		name string
		data []byte
	}{
		{"lifecycle-qualification-result.json", resultJSON},
		{"machine-assertion.json", assertionJSON},
	} {
		if err := archive.WriteHeader(&tar.Header{Name: member.name, Mode: 0o600, Size: int64(len(member.data)), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		if _, err := archive.Write(member.data); err != nil {
			return err
		}
	}
	if err := archive.Close(); err != nil {
		return err
	}
	if expanded.Len() == 0 || expanded.Len() > maxBundle {
		return fmt.Errorf("expanded bundle exceeds 256 KiB")
	}
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	if _, err := gz.Write(expanded.Bytes()); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	if compressed.Len() == 0 || compressed.Len() > maxBundle {
		return fmt.Errorf("compressed bundle exceeds 256 KiB")
	}
	file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(compressed.Bytes())
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(output)
		if writeErr != nil {
			return writeErr
		}
		return closeErr
	}
	return nil
}

func digest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// DecodeBundle validates a produced disposable-lab bundle's exact member set,
// strict JSON binding and complete passed proof using the shared controller
// owner. It never accepts an owner-laptop bundle.
func DecodeBundle(raw []byte) (Result, MachineAssertion, error) {
	return jobcase.DecodeLifecycleBundle(raw)
}

func writeOwnerBundle(output string, result OwnerResult, observed time.Time) error {
	resultJSON, err := json.Marshal(result)
	if err != nil {
		return err
	}
	assertion := OwnerMachineAssertion{
		SchemaVersion: OwnerSchemaVersion, Status: result.Status,
		HostKind: windowsguest.HostKindOwnerLaptop, OS: "windows", Architecture: "amd64",
		TargetOwned: true, DisposableWorker: false, CleanInstallProof: false,
		ObservedAt: observed, ResultDigest: digest(resultJSON),
	}
	assertionJSON, err := json.Marshal(assertion)
	if err != nil {
		return err
	}
	if len(resultJSON) == 0 || len(resultJSON) > maxFileBytes || len(assertionJSON) == 0 || len(assertionJSON) > maxFileBytes {
		return fmt.Errorf("bundle documents exceed 64 KiB")
	}
	raw, err := buildOwnerArchive([]testMemberBytes{
		{OwnerBundleResultMember, resultJSON}, {OwnerBundleAssertionMember, assertionJSON},
	})
	if err != nil {
		return err
	}
	file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(raw)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(output)
		if writeErr != nil {
			return writeErr
		}
		return closeErr
	}
	return nil
}

type testMemberBytes struct {
	name string
	data []byte
}

func buildOwnerArchive(members []testMemberBytes) ([]byte, error) {
	var expanded bytes.Buffer
	archive := tar.NewWriter(&expanded)
	for _, member := range members {
		if err := archive.WriteHeader(&tar.Header{Name: member.name, Mode: 0o600, Size: int64(len(member.data)), Typeflag: tar.TypeReg}); err != nil {
			return nil, err
		}
		if _, err := archive.Write(member.data); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	if expanded.Len() == 0 || expanded.Len() > maxBundle {
		return nil, fmt.Errorf("expanded owner bundle exceeds 256 KiB")
	}
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	if _, err := gz.Write(expanded.Bytes()); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	if compressed.Len() == 0 || compressed.Len() > maxBundle {
		return nil, fmt.Errorf("compressed owner bundle exceeds 256 KiB")
	}
	return compressed.Bytes(), nil
}

// DecodeOwnerBundle strictly validates the owner-host existing-machine proof
// bundle. It is distinct from the Bridge disposable-only contract and refuses
// any disposable worker claim.
func DecodeOwnerBundle(raw []byte) (OwnerResult, OwnerMachineAssertion, error) {
	if len(raw) == 0 || len(raw) > maxBundle {
		return OwnerResult{}, OwnerMachineAssertion{}, fmt.Errorf("bundle is empty or too large")
	}
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return OwnerResult{}, OwnerMachineAssertion{}, err
	}
	defer gz.Close()
	expanded, err := io.ReadAll(io.LimitReader(gz, maxBundle+1))
	if err != nil {
		return OwnerResult{}, OwnerMachineAssertion{}, err
	}
	if len(expanded) == 0 || len(expanded) > maxBundle {
		return OwnerResult{}, OwnerMachineAssertion{}, fmt.Errorf("expanded bundle is empty or too large")
	}
	reader := tar.NewReader(bytes.NewReader(expanded))
	members := map[string][]byte{}
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return OwnerResult{}, OwnerMachineAssertion{}, err
		}
		if header.Typeflag != tar.TypeReg ||
			(header.Name != OwnerBundleResultMember && header.Name != OwnerBundleAssertionMember) ||
			header.Size <= 0 || header.Size > maxFileBytes {
			return OwnerResult{}, OwnerMachineAssertion{}, fmt.Errorf("unexpected owner bundle member")
		}
		if _, exists := members[header.Name]; exists {
			return OwnerResult{}, OwnerMachineAssertion{}, fmt.Errorf("duplicate owner bundle member")
		}
		data, err := io.ReadAll(io.LimitReader(reader, maxFileBytes+1))
		if err != nil || int64(len(data)) != header.Size {
			return OwnerResult{}, OwnerMachineAssertion{}, fmt.Errorf("invalid owner bundle member size")
		}
		members[header.Name] = data
	}
	if len(members) != 2 {
		return OwnerResult{}, OwnerMachineAssertion{}, fmt.Errorf("owner bundle must contain exactly two members")
	}
	rawResult, rawAssertion := members[OwnerBundleResultMember], members[OwnerBundleAssertionMember]
	if rawResult == nil || rawAssertion == nil {
		return OwnerResult{}, OwnerMachineAssertion{}, fmt.Errorf("owner bundle is missing a required member")
	}
	var result OwnerResult
	if err := windowsevidence.DecodeStrictJSONLimit(rawResult, maxFileBytes, &result); err != nil {
		return OwnerResult{}, OwnerMachineAssertion{}, fmt.Errorf("decode owner result: %w", err)
	}
	var assertion OwnerMachineAssertion
	if err := windowsevidence.DecodeStrictJSONLimit(rawAssertion, maxFileBytes, &assertion); err != nil {
		return OwnerResult{}, OwnerMachineAssertion{}, fmt.Errorf("decode owner machine assertion: %w", err)
	}
	if !assertion.ValidFor(digest(rawResult)) {
		return OwnerResult{}, OwnerMachineAssertion{}, fmt.Errorf("owner machine assertion does not bind the result")
	}
	if !result.Valid() {
		return OwnerResult{}, OwnerMachineAssertion{}, fmt.Errorf("owner lifecycle result is not a complete passed existing-machine qualification")
	}
	return result, assertion, nil
}
