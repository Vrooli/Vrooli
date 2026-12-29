package preflight

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"data-backup-manager/internal/destinationreadiness"
	"data-backup-manager/internal/failures"
	"data-backup-manager/internal/sources"
	"data-backup-manager/internal/sysmounts"
)

type targetLookup struct{ targets map[string]Target }

func (l targetLookup) TargetForRun(_ context.Context, id string) (Target, error) {
	t, ok := l.targets[id]
	if !ok {
		return Target{}, errors.New("target not found")
	}
	return t, nil
}

type destLookup struct {
	destinations map[string]Destination
	proveErr     error
	proofs       *int
}

func (l destLookup) DestinationForRun(_ context.Context, id string) (Destination, error) {
	d, ok := l.destinations[id]
	if !ok {
		return Destination{}, errors.New("destination not found")
	}
	return d, nil
}

func (l destLookup) ProveStore(_ context.Context, id string) (Destination, error) {
	if l.proofs != nil {
		*l.proofs++
	}
	return l.destinations[id], l.proveErr
}

type readinessFake struct {
	report destinationreadiness.Report
	err    error
}

func (f readinessFake) Analyze(context.Context, destinationreadiness.AnalyzeInput) (destinationreadiness.Report, error) {
	return f.report, f.err
}

type readinessSpy struct {
	report destinationreadiness.Report
	input  destinationreadiness.AnalyzeInput
}

func (s *readinessSpy) Analyze(_ context.Context, input destinationreadiness.AnalyzeInput) (destinationreadiness.Report, error) {
	s.input = input
	return s.report, nil
}

// checkStore runs a plan of two targets against a repository that opens with
// this error.
func checkStore(t *testing.T, err error) (Result, int) {
	t.Helper()
	proofs := 0
	r := Check(t.Context(), Input{
		Plan: Plan{TargetIDs: []string{"t1", "t2"}, DestinationIDs: []string{"d1"}},
		Targets: targetLookup{targets: map[string]Target{
			"t1": {ID: "t1", Kind: sources.KindFilesystem}, "t2": {ID: "t2", Kind: sources.KindFilesystem},
		}},
		Destinations: destLookup{destinations: map[string]Destination{"d1": {ID: "d1", Name: "primary"}}, proveErr: err, proofs: &proofs},
		Sources:      sources.NewRegistry(&captureFake{kind: sources.KindFilesystem}),
	})
	return r, proofs
}

func TestCheckReportsWhatKeepsAStoreFromOpeningOnceForAllTargets(t *testing.T) {
	for name, tc := range map[string]struct {
		err       error
		code      failures.Code
		retryable bool
		message   string
	}{
		"no key":  {err: errors.New("read repository passphrase: credential is not configured"), code: failures.CredentialMissing},
		"damage":  {err: failures.StoreUnreadable{Finding: "1 pack file (io error)", Err: errors.New("secret raw text")}, code: failures.RepositoryInvalid, message: "1 pack file (io error)"},
		"slow":    {err: errors.New("resource-kopia [snapshot list]: signal: killed (context deadline exceeded)"), code: failures.DestinationBusy, retryable: true},
		"refused": {err: errors.New("Error: kopia CLI refresh was not admitted or did not complete"), code: failures.EngineUnavailable, retryable: true},
		"changed": {err: errors.New("readiness changed"), code: failures.DestinationInaccessible},
	} {
		t.Run(name, func(t *testing.T) {
			r, proofs := checkStore(t, tc.err)
			if r.Ready || !r.Blocked || len(r.Incidents) != 1 || proofs != 1 {
				t.Fatalf("result = %+v after %d proofs", r, proofs)
			}
			got := r.Incidents[0]
			if got.Code != tc.code || got.Retryable != tc.retryable || got.DestinationID != "d1" || len(got.TargetIDs) != 2 || (tc.message != "" && got.Message != tc.message) {
				t.Fatalf("incident = %+v", got)
			}
			if len(r.BlockedDestinations) != 1 || len(r.BlockedTargets) != 0 {
				t.Fatalf("blocked = %v / %v", r.BlockedDestinations, r.BlockedTargets)
			}
			if got := r.Summary(); got == "" || len(got) > 300 {
				t.Fatalf("summary should be bounded and useful: %q", got)
			}
		})
	}
}

func TestCheckBlocksAStoreThatBecameAnother(t *testing.T) {
	lookup := changingLookup{destLookup{destinations: map[string]Destination{"d1": {ID: "d1", Name: "primary"}}}}
	r := Check(t.Context(), Input{
		Plan:         Plan{TargetIDs: []string{"t1"}, DestinationIDs: []string{"d1"}},
		Targets:      targetLookup{targets: map[string]Target{"t1": {ID: "t1", Kind: sources.KindFilesystem}}},
		Destinations: lookup, Sources: sources.NewRegistry(&captureFake{kind: sources.KindFilesystem}),
	})
	if !r.Blocked || r.Incidents[0].Code != failures.DestinationInaccessible {
		t.Fatalf("result = %+v", r)
	}
}

type changingLookup struct{ destLookup }

func (changingLookup) ProveStore(context.Context, string) (Destination, error) {
	return Destination{ID: "d1", Name: "another"}, nil
}

// A probe-backed degraded state is a warning, not a block. Preflight carries no
// separate redundancy policy: the write verdict decides, and copy count is
// reported by coverage.
func TestCheckAllowsAProbeBackedDegradedReadiness(t *testing.T) {
	registry := sources.NewRegistry(&captureFake{kind: sources.KindFilesystem})
	r := Check(context.Background(), Input{
		Plan: Plan{TargetIDs: []string{"t1"}, DestinationIDs: []string{"d1"}},
		Targets: targetLookup{targets: map[string]Target{
			"t1": {ID: "t1", Kind: sources.KindFilesystem},
		}},
		Destinations: destLookup{destinations: map[string]Destination{
			"d1": {ID: "d1", Name: "external", BackendKind: "filesystem", Location: "/mnt/external"},
		}},
		Sources: registry,
		Readiness: readinessFake{report: destinationreadiness.Report{
			OverallSeverity: destinationreadiness.SeverityWarning,
			Checks: []destinationreadiness.CheckResult{{
				Code: "filesystem_state", Severity: destinationreadiness.SeverityWarning,
				Message: "filesystem state is unobservable; a bounded write probe passed and another verified copy exists",
			}},
		}},
	})
	if !r.Ready || r.Blocked {
		t.Fatalf("preflight posture = ready=%v blocked=%v, want degraded readiness admitted", r.Ready, r.Blocked)
	}
	if len(r.Incidents) != 0 {
		t.Fatalf("incidents = %+v, want none for a degraded-but-allowed destination", r.Incidents)
	}
}

func TestCheckAttributesFailedWriteProbeToTheDestination(t *testing.T) {
	registry := sources.NewRegistry(&captureFake{kind: sources.KindFilesystem})
	r := Check(context.Background(), Input{
		Plan: Plan{TargetIDs: []string{"t1"}, DestinationIDs: []string{"d1"}},
		Targets: targetLookup{targets: map[string]Target{
			"t1": {ID: "t1", Kind: sources.KindFilesystem},
		}},
		Destinations: destLookup{destinations: map[string]Destination{
			"d1": {ID: "d1", Name: "external", BackendKind: "filesystem", Location: "/mnt/external"},
		}},
		Sources: registry,
		Readiness: readinessFake{report: destinationreadiness.Report{
			OverallSeverity: destinationreadiness.SeverityFail,
			Checks: []destinationreadiness.CheckResult{{
				Code: "write_probe", Severity: destinationreadiness.SeverityFail,
				Message: "bounded write probe failed: EIO", NextAction: "restore writable, error-free access",
			}},
		}},
	})
	if r.Ready || !r.Blocked {
		t.Fatalf("preflight posture = ready=%v blocked=%v", r.Ready, r.Blocked)
	}
	if len(r.Incidents) != 1 || r.Incidents[0].Code != failures.DestinationWriteProbe {
		t.Fatalf("incidents = %+v, want destination_write_probe", r.Incidents)
	}
}

func TestCheckBlocksReadOnlyFilesystemBeforeCapture(t *testing.T) {
	registry := sources.NewRegistry(&captureFake{kind: sources.KindFilesystem})
	r := Check(context.Background(), Input{
		Plan: Plan{TargetIDs: []string{"t1"}, DestinationIDs: []string{"d1"}},
		Targets: targetLookup{targets: map[string]Target{
			"t1": {ID: "t1", Kind: sources.KindFilesystem},
		}},
		Destinations: destLookup{destinations: map[string]Destination{
			"d1": {ID: "d1", Name: "primary", BackendKind: "filesystem", Location: "/mnt/elements"},
		}},
		Sources: registry,
		Readiness: readinessFake{report: destinationreadiness.Report{
			OverallSeverity: destinationreadiness.SeverityFail,
			Checks: []destinationreadiness.CheckResult{{
				Code: "mounted_read_write", Severity: destinationreadiness.SeverityFail,
			}},
		}},
	})
	if r.Ready || !r.Blocked {
		t.Fatalf("preflight posture = ready=%v blocked=%v", r.Ready, r.Blocked)
	}
	if len(r.Incidents) != 1 || r.Incidents[0].Code != failures.DestinationReadOnly {
		t.Fatalf("incidents = %+v, want destination_read_only", r.Incidents)
	}
}

func TestCheckBlocksUnknownFilesystemReadinessBeforeCapture(t *testing.T) {
	registry := sources.NewRegistry(&captureFake{kind: sources.KindFilesystem})
	r := Check(context.Background(), Input{
		Plan: Plan{TargetIDs: []string{"t1"}, DestinationIDs: []string{"d1"}},
		Targets: targetLookup{targets: map[string]Target{
			"t1": {ID: "t1", Kind: sources.KindFilesystem},
		}},
		Destinations: destLookup{destinations: map[string]Destination{
			"d1": {ID: "d1", Name: "external", BackendKind: "filesystem", Location: "/mnt/external"},
		}},
		Sources: registry,
		Readiness: readinessFake{report: destinationreadiness.Report{
			OverallSeverity: destinationreadiness.SeverityUnknown,
			Checks: []destinationreadiness.CheckResult{{
				Code: "filesystem_health", Severity: destinationreadiness.SeverityUnknown,
			}},
		}},
	})
	if r.Ready || !r.Blocked {
		t.Fatalf("preflight posture = ready=%v blocked=%v, want unknown readiness blocked", r.Ready, r.Blocked)
	}
	if len(r.Incidents) != 1 || r.Incidents[0].Code != failures.DestinationInaccessible {
		t.Fatalf("incidents = %+v, want one destination readiness blocker", r.Incidents)
	}
	if r.Incidents[0].Message != "destination filesystem readiness is unknown" {
		t.Fatalf("incident message = %q, want unknown readiness explanation", r.Incidents[0].Message)
	}
}

func TestCheckAllowsFilesystemReadinessWarning(t *testing.T) {
	registry := sources.NewRegistry(&captureFake{kind: sources.KindFilesystem})
	identity := destinationreadiness.DeviceIdentity{DevicePath: "/dev/usb1", Filesystem: "ntfs", UUID: "uuid-a", Serial: "serial-a"}
	readiness := &readinessSpy{report: destinationreadiness.Report{
		OverallSeverity:      destinationreadiness.SeverityWarning,
		FilesystemState:      sysmounts.FilesystemStateUnknown,
		OfflineCheckVerified: true,
		Checks: []destinationreadiness.CheckResult{{
			Code: "filesystem_state", Severity: destinationreadiness.SeverityPass,
		}},
	}}
	r := Check(context.Background(), Input{
		Plan: Plan{TargetIDs: []string{"t1"}, DestinationIDs: []string{"d1"}},
		Targets: targetLookup{targets: map[string]Target{
			"t1": {ID: "t1", Kind: sources.KindFilesystem},
		}},
		Destinations: destLookup{destinations: map[string]Destination{
			"d1": {ID: "d1", Name: "external", BackendKind: "filesystem", Location: "/mnt/external", DeviceIdentity: &identity},
		}},
		Sources:   registry,
		Readiness: readiness,
	})
	if !r.Ready || r.Blocked || len(r.Incidents) != 0 {
		t.Fatalf("warning-only preflight = %+v, want ready without blockers", r)
	}
	if readiness.input.DestinationID != "d1" || readiness.input.ExpectedDevice.UUID != identity.UUID {
		t.Fatalf("readiness input=%+v, want destination-bound stable volume identity", readiness.input)
	}
}

type captureFake struct{ kind sources.SourceKind }

func (f *captureFake) Kind() sources.SourceKind { return f.kind }
func (f *captureFake) Capture(context.Context, sources.CaptureSpec) (sources.Artifact, error) {
	return sources.Artifact{}, nil
}
func (f *captureFake) Restore(context.Context, sources.RestoreSpec) error { return nil }

// [REQ:DBM-DEST-DURABLE] Temporary storage cannot pass durable readiness,
// even if the repository itself answers successfully.
func TestTemporaryDestinationIsBlockedBeforeItIsOpened(t *testing.T) {
	proofs := 0
	r := Check(context.Background(), Input{
		Plan:         Plan{TargetIDs: []string{"t"}, DestinationIDs: []string{"d"}},
		Targets:      targetLookup{targets: map[string]Target{"t": {ID: "t", Kind: sources.KindFilesystem, Locator: "/source"}}},
		Destinations: destLookup{destinations: map[string]Destination{"d": {ID: "d", Name: "temp", BackendKind: "filesystem", Location: "/tmp/backup"}}, proofs: &proofs},
		Sources:      sources.NewProductionRegistry(sources.ExecRunner{}),
	})
	if r.Ready || proofs != 0 || len(r.Incidents) == 0 || r.Incidents[0].Code != "destination_ephemeral" {
		t.Fatalf("temporary destination accepted: %+v", r)
	}
}

// capacityAwareReadiness knows nothing but how much is to be written, and says so
// when it does not know that either.
type capacityAwareReadiness struct {
	got destinationreadiness.AnalyzeInput
}

func (c *capacityAwareReadiness) Analyze(_ context.Context, in destinationreadiness.AnalyzeInput) (destinationreadiness.Report, error) {
	c.got = in
	if in.Capacity.LogicalSourceBytes == 0 {
		return destinationreadiness.Report{OverallSeverity: destinationreadiness.SeverityUnknown, Checks: []destinationreadiness.CheckResult{{
			Code: "capacity", Severity: destinationreadiness.SeverityUnknown, Message: "target size not selected; capacity fit is unknown",
		}}}, nil
	}
	return destinationreadiness.Report{OverallSeverity: destinationreadiness.SeverityPass}, nil
}

func TestCheckKeepsEachUnreadableTargetsOwnCause(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission denial cannot be produced as root")
	}
	root := t.TempDir()
	targets := map[string]Target{}
	for _, name := range []string{"sealed-one", "sealed-two"} {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Join(dir, "inner"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "inner", "x"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(dir, "inner"), 0); err != nil {
			t.Fatal(err)
		}
		inner := filepath.Join(dir, "inner")
		t.Cleanup(func() { _ = os.Chmod(inner, 0o755) })
		targets[name] = Target{ID: name, Kind: sources.KindFilesystem, Locator: dir}
	}

	r := Check(context.Background(), Input{
		Plan:         Plan{TargetIDs: []string{"sealed-one", "sealed-two"}, DestinationIDs: []string{"d1"}},
		Targets:      targetLookup{targets: targets},
		Destinations: destLookup{destinations: map[string]Destination{"d1": {ID: "d1", Name: "local", BackendKind: "filesystem", Location: "/mnt/local"}}},
		Sources:      sources.NewRegistry(&captureFake{kind: sources.KindFilesystem}),
		Readiness:    &capacityAwareReadiness{}, CheckSourcePaths: true,
	})

	for _, name := range []string{"sealed-one", "sealed-two"} {
		cause, blocked := r.BlockedTargets[name]
		if !blocked {
			t.Fatalf("%s must be blocked on its own: %+v", name, r.Incidents)
		}
		if cause.Code != failures.SourceUnreadable {
			t.Fatalf("%s permission failure code = %q, want %q", name, cause.Code, failures.SourceUnreadable)
		}
		if !strings.Contains(cause.NextAction, "owner-authorized") || !strings.Contains(cause.NextAction, "coverage degraded") {
			t.Fatalf("%s must explain the safe owner decision: %q", name, cause.NextAction)
		}
		if !strings.Contains(cause.Message, name) {
			t.Fatalf("%s was reported with another target's cause: %q", name, cause.Message)
		}
		other := "sealed-two"
		if name == other {
			other = "sealed-one"
		}
		if strings.Contains(cause.Message, other) {
			t.Fatalf("%s was reported with %s's path: %q", name, other, cause.Message)
		}
	}
}

// A plan with one target that was never saved used to be counted as if all of it
// had to be written again, and was refused for want of room.
func TestCheckCountsOnlyWhatHasNoCopyAtThatDestination(t *testing.T) {
	dir := t.TempDir()
	targets := map[string]Target{}
	for name, size := range map[string]int{"saved": 9000, "new": 700} {
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
		targets[name] = Target{ID: name, Kind: sources.KindFilesystem, Locator: filepath.Join(dir, name)}
	}
	readiness := &capacityAwareReadiness{}

	Check(context.Background(), Input{
		Plan: Plan{
			TargetIDs: []string{"saved", "new"}, DestinationIDs: []string{"d1"},
			Copied: map[Copy]bool{{TargetID: "saved", DestinationID: "d1"}: true, {TargetID: "new", DestinationID: "d2"}: true},
		},
		Targets:      targetLookup{targets: targets},
		Destinations: destLookup{destinations: map[string]Destination{"d1": {ID: "d1", Name: "local", BackendKind: "filesystem", Location: "/mnt/local"}}},
		Sources:      sources.NewRegistry(&captureFake{kind: sources.KindFilesystem}),
		Readiness:    readiness, CheckSourcePaths: true,
	})

	got := readiness.got.Capacity
	if got.LogicalSourceBytes != 9700 || got.UncopiedBytes != 700 {
		t.Fatalf("counted %d of %d bytes in full, want 700 of 9700", got.UncopiedBytes, got.LogicalSourceBytes)
	}
}

// The only app of a plan can have lost its file. Nothing is then known about how
// much the plan writes, which says nothing about the drive.
func TestCheckKeepsMissingSourceSeparateFromDestination(t *testing.T) {
	locator := filepath.Join(t.TempDir(), "missing")
	r := Check(context.Background(), Input{
		Plan:             Plan{TargetIDs: []string{"t"}, DestinationIDs: []string{"d"}},
		Targets:          targetLookup{targets: map[string]Target{"t": {ID: "t", Kind: sources.KindFilesystem, Locator: locator}}},
		Destinations:     destLookup{destinations: map[string]Destination{"d": {ID: "d", Name: "local", BackendKind: "filesystem", Location: "/mnt/local"}}},
		Sources:          sources.NewRegistry(&captureFake{kind: sources.KindFilesystem}),
		CheckSourcePaths: true,
		Readiness:        &capacityAwareReadiness{},
	})
	cause, blocked := r.BlockedTargets["t"]
	if !blocked || cause.Code != failures.SourceMissing || cause.Category != failures.CategorySource || cause.Scope != failures.ScopeTarget {
		t.Fatalf("blocked target cause = %+v, want a missing source", cause)
	}
	if len(r.BlockedDestinations) != 0 {
		t.Fatalf("missing source blocked its destination: %+v", r.BlockedDestinations)
	}
}

func TestCheckBlocksOnlyTheUnreadableTargetNotTheDestination(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission denial cannot be produced as root")
	}
	root := t.TempDir()
	good := filepath.Join(root, "good")
	bad := filepath.Join(root, "bad")
	for _, dir := range []string{good, filepath.Join(bad, "sealed")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(good, "data"), make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "sealed", "x"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(bad, "sealed"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(bad, "sealed"), 0o755) })

	readiness := &capacityAwareReadiness{}
	r := Check(context.Background(), Input{
		Plan: Plan{TargetIDs: []string{"good", "bad"}, DestinationIDs: []string{"d1"}},
		Targets: targetLookup{targets: map[string]Target{
			"good": {ID: "good", Kind: sources.KindFilesystem, Locator: good},
			"bad":  {ID: "bad", Kind: sources.KindFilesystem, Locator: bad},
		}},
		Destinations: destLookup{destinations: map[string]Destination{
			"d1": {ID: "d1", Name: "local", BackendKind: "filesystem", Location: "/mnt/local"},
		}},
		Sources:   sources.NewRegistry(&captureFake{kind: sources.KindFilesystem}),
		Readiness: readiness, CheckSourcePaths: true,
	})
	if _, blocked := r.BlockedDestinations["d1"]; blocked {
		t.Fatalf("an unreadable source stopped the destination for every target: %+v", r.Incidents)
	}
	if _, blocked := r.BlockedTargets["bad"]; !blocked {
		t.Fatalf("the unreadable target must be blocked on its own: %+v", r.Incidents)
	}
	if _, blocked := r.BlockedTargets["good"]; blocked {
		t.Fatalf("a readable target was blocked: %+v", r.Incidents)
	}
	if readiness.got.Capacity.LogicalSourceBytes == 0 {
		t.Fatal("capacity must be judged over the targets that will actually be written")
	}
	for _, in := range r.Incidents {
		if in.Code == failures.DestinationInaccessible {
			t.Fatalf("unexpected destination incident: %+v", in)
		}
	}
}
