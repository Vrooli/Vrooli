package windowsguest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func i64ptr(v int64) *int64 { return &v }
func intptr(v int) *int     { return &v }

func moveInstallToAlternateDrive(t *testing.T, casePath string, host *fakeHost) string {
	t.Helper()
	raw, err := os.ReadFile(casePath)
	if err != nil {
		t.Fatal(err)
	}
	var c ApprovedCase
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	dataDrive, ok := windowsDriveLetter(c.DataRoot)
	if !ok {
		t.Fatalf("case data_root has no local drive: %q", c.DataRoot)
	}
	installDrive := "D:"
	if installDrive == dataDrive {
		installDrive = "E:"
	}
	oldInstaller, oldRollback := c.Installer.Path, c.RollbackImage.Path
	c.Installer.Path = installDrive + `\Transfer\setup.exe`
	c.RollbackImage.Path = installDrive + `\Transfer\rollback.img`
	host.files[c.Installer.Path] = host.files[oldInstaller]
	host.files[c.RollbackImage.Path] = host.files[oldRollback]
	delete(host.files, oldInstaller)
	delete(host.files, oldRollback)
	updated, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(casePath, updated, 0o600); err != nil {
		t.Fatal(err)
	}
	return installDrive
}

// disposableStorageRoles derives the expected receipt roles from the case
// paths and evidence directory, including the evidence role when it is on a
// Windows drive.
func disposableStorageRoles(c ApprovedCase, evidenceDir string) map[string][]string {
	roles := map[string]map[string]bool{}
	add := func(role, path string) {
		drive, ok := windowsDriveLetter(path)
		if !ok {
			return
		}
		if roles[drive] == nil {
			roles[drive] = map[string]bool{}
		}
		roles[drive][role] = true
	}
	add(storageRoleInstall, c.Installer.Path)
	add(storageRoleInstall, c.RollbackImage.Path)
	add(storageRoleData, c.DataRoot)
	add(storageRoleStaging, c.LabRoot)
	add(storageRoleEvidence, evidenceDir)
	expected := make(map[string][]string, len(roles))
	for drive, set := range roles {
		names := make([]string, 0, len(set))
		for name := range set {
			names = append(names, name)
		}
		sort.Strings(names)
		expected[drive] = names
	}
	return expected
}

func TestStoragePlanDerivesDedupedLocalDrives(t *testing.T) {
	c := ApprovedCase{
		Installer:     FileIdentity{Path: `D:\Transfer\setup.exe`},
		RollbackImage: FileIdentity{Path: `D:\Transfer\rollback.img`},
		LabRoot:       `C:\Lab\run-1`,
		DataRoot:      `C:\Lab\run-1\data`,
		ExistingMachine: &ExistingMachine{
			SourceApp:           FileIdentity{Path: `D:\Apps\Old\old.exe`},
			RecoverableBaseline: FileIdentity{Path: `D:\Backups\baseline.zip`},
			OwnedTargets:        []string{`C:\Apps\New`, `D:\Apps\Old`},
			OwnedWindowTargets:  []FileIdentity{{Path: `D:\Transfer\setup.exe`}},
			AppProfilePaths:     []string{`C:\Users\guest\AppData\Local\profile`},
		},
	}
	plan, err := deriveStoragePlan(c, `C:\Evidence\run-1`)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan) != 2 || plan[0].Drive != "C:" || plan[1].Drive != "D:" {
		t.Fatalf("plan drives = %#v", plan)
	}
	if strings.Join(plan[0].Roles, ",") != "data,evidence,install,staging" || plan[0].Root != `C:\` {
		t.Fatalf("C plan = %#v", plan[0])
	}
	if strings.Join(plan[1].Roles, ",") != "install" || plan[1].Root != `D:\` {
		t.Fatalf("D plan = %#v", plan[1])
	}
	plan, err = deriveStoragePlan(ApprovedCase{
		Installer: FileIdentity{Path: `C:\setup.exe`}, RollbackImage: FileIdentity{Path: `C:\rollback.img`},
		LabRoot: `C:\Lab`, DataRoot: `C:\Lab\data`,
	}, `/tmp/linux-evidence-dir`)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan) != 1 || strings.Join(plan[0].Roles, ",") != "data,install,staging" {
		t.Fatalf("non-Windows evidence dir should not add a drive role: %#v", plan)
	}
}

func TestStorageObservationTwoDrivesPeakMidRunAndPrivacy(t *testing.T) {
	casePath, stateDir, host := fixture(t, standardActions()[:1])
	installDrive := moveInstallToAlternateDrive(t, casePath, host)
	c, _, caseSHA, err := LoadCase(casePath)
	if err != nil {
		t.Fatal(err)
	}
	dataDrive, ok := windowsDriveLetter(c.DataRoot)
	if !ok {
		t.Fatalf("case data_root has no local drive: %q", c.DataRoot)
	}
	primaryRoot, installRoot := dataDrive+`\`, installDrive+`\`
	evidenceDir := filepath.Join(stateDir, "evidence")
	var mu sync.Mutex
	counts := map[string]int{}
	calls := []string{}
	var recorderDone uint32
	midSeen := make(chan struct{})
	var midOnce sync.Once
	host.diskFn = func(root string) (int64, error) {
		if root == c.DataRoot {
			return 1000, nil // existing preflight data-root check
		}
		mu.Lock()
		calls = append(calls, root)
		if root != primaryRoot && root != installRoot {
			mu.Unlock()
			return 0, fmt.Errorf("unexpected disk root %q", root)
		}
		counts[root]++
		n := counts[root]
		done := atomic.LoadUint32(&recorderDone) == 1
		signal := !done && counts[primaryRoot] >= 2 && counts[installRoot] >= 2
		mu.Unlock()
		if signal {
			midOnce.Do(func() { close(midSeen) })
		}
		if done {
			if root == primaryRoot {
				return 700, nil
			}
			return 1900, nil
		}
		if n == 1 {
			if root == primaryRoot {
				return 1000, nil
			}
			return 2000, nil
		}
		if root == primaryRoot {
			return 400, nil
		}
		return 1800, nil
	}
	originalRecorder := host.recorder
	host.recorder = func(req RecorderRequest) error {
		select {
		case <-midSeen:
		case <-time.After(2 * time.Second):
			return fmt.Errorf("timed out waiting for mid-run disk sample")
		}
		if err := originalRecorder(req); err != nil {
			return err
		}
		atomic.StoreUint32(&recorderDone, 1)
		return nil
	}
	outcome, err := Run(casePath, Runtime{
		Host: host, Prompter: &fakePrompter{}, StateDir: stateDir, StorageSampleInterval: 2 * time.Millisecond,
	}, false)
	if err != nil || outcome.Status != "complete" {
		t.Fatalf("Run outcome=%#v err=%v", outcome, err)
	}
	events, raw, err := ReadEvents(filepath.Join(stateDir, "events.jsonl"), c, caseSHA)
	if err != nil {
		t.Fatal(err)
	}
	var receipt *Receipt
	for i := range events {
		if events[i].Type == EventActionCompleted {
			receipt = events[i].Receipt
		}
	}
	if receipt == nil || len(receipt.StorageDrives) != 2 {
		t.Fatalf("completed receipt = %#v", receipt)
	}
	expectedRoles := disposableStorageRoles(c, evidenceDir)
	if len(expectedRoles) != 2 {
		t.Fatalf("expected roles = %#v", expectedRoles)
	}
	byDrive := map[string]StorageDriveReceipt{}
	for _, drive := range receipt.StorageDrives {
		byDrive[drive.Drive] = drive
	}
	for _, drive := range []string{dataDrive, installDrive} {
		got, ok := byDrive[drive]
		if !ok || strings.Join(got.Roles, ",") != strings.Join(expectedRoles[drive], ",") {
			t.Fatalf("storage drive %s = %#v, want roles %v", drive, got, expectedRoles[drive])
		}
	}
	primaryDrive, otherDrive := byDrive[dataDrive], byDrive[installDrive]
	if strings.Join(primaryDrive.Roles, ",") != "data,staging" && strings.Join(primaryDrive.Roles, ",") != "data,evidence,staging" {
		t.Fatalf("data drive roles = %#v", primaryDrive.Roles)
	}
	if strings.Join(otherDrive.Roles, ",") != "install" {
		t.Fatalf("install drive roles = %#v", otherDrive.Roles)
	}
	if *primaryDrive.BaselineFreeBytes != 1000 || *primaryDrive.MinFreeBytes != 400 || *primaryDrive.FinalFreeBytes != 700 ||
		*primaryDrive.MaxObservedDropFromBaselineBytes != 600 || *primaryDrive.SampleCount < 3 ||
		*primaryDrive.SampleFailures != 0 || primaryDrive.Status != storageStatusComplete {
		t.Fatalf("data drive observation = %#v", primaryDrive)
	}
	if *otherDrive.BaselineFreeBytes != 2000 || *otherDrive.MinFreeBytes != 1800 || *otherDrive.FinalFreeBytes != 1900 ||
		*otherDrive.MaxObservedDropFromBaselineBytes != 200 || *otherDrive.SampleFailures != 0 || otherDrive.Status != storageStatusComplete {
		t.Fatalf("install drive observation = %#v", otherDrive)
	}
	if receipt.DiskFreeBeforeBytes != 1000 || receipt.DiskFreeAfterBytes != 700 {
		t.Fatalf("legacy data-drive fields = %d/%d", receipt.DiskFreeBeforeBytes, receipt.DiskFreeAfterBytes)
	}
	mu.Lock()
	seenCalls := append([]string(nil), calls...)
	mu.Unlock()
	for _, root := range seenCalls {
		if root != primaryRoot && root != installRoot {
			t.Fatalf("unexpected DiskFree root queried: %q", root)
		}
	}
	if _, err := VerifyOnly(casePath, stateDir); err != nil {
		t.Fatalf("VerifyOnly() error = %v", err)
	}
	log := string(raw)
	for _, forbidden := range []string{`Transfer`, `Lab\run-1`, `Users`, `owner-laptop`, `Volume{`, `\\?\`, stateDir, c.LabRoot, c.DataRoot} {
		if strings.Contains(log, forbidden) {
			t.Fatalf("event log leaked %q: %s", forbidden, log)
		}
	}
}

func TestStorageObservationMissingRootRefusesWithoutFalseSuccess(t *testing.T) {
	casePath, stateDir, host := fixture(t, standardActions()[:1])
	moveInstallToAlternateDrive(t, casePath, host)
	c, _, caseSHA, err := LoadCase(casePath)
	if err != nil {
		t.Fatal(err)
	}
	dataDrive, ok := windowsDriveLetter(c.DataRoot)
	if !ok {
		t.Fatalf("case data_root has no local drive: %q", c.DataRoot)
	}
	primaryRoot := dataDrive + `\`
	host.diskFn = func(root string) (int64, error) {
		if root == primaryRoot || root == c.DataRoot {
			return 1000, nil
		}
		return 0, fmt.Errorf("root not present")
	}
	outcome, err := Run(casePath, Runtime{Host: host, Prompter: &fakePrompter{}, StateDir: stateDir}, false)
	if err == nil || !strings.Contains(err.Error(), "disk_unreadable") {
		t.Fatalf("Run err = %v, want disk_unreadable", err)
	}
	if outcome.Status == "complete" || len(host.calls) != 0 {
		t.Fatalf("outcome=%#v recorder calls=%v", outcome, host.calls)
	}
	events, _, err := ReadEvents(filepath.Join(stateDir, "events.jsonl"), c, caseSHA)
	if err != nil {
		t.Fatal(err)
	}
	refused := false
	for _, event := range events {
		if event.Type == EventActionCompleted {
			t.Fatal("missing drive root produced a completed action")
		}
		if event.Type == EventActionRefused && event.Action == "install" && event.Reason == "disk_unreadable" {
			refused = true
		}
	}
	if !refused {
		t.Fatalf("events = %#v", events)
	}
}

func TestStorageObserverTransientFailureBoundsAndStopJoin(t *testing.T) {
	c := ApprovedCase{
		Installer: FileIdentity{Path: `C:\Transfer\setup.exe`}, RollbackImage: FileIdentity{Path: `C:\Transfer\rollback.img`},
		LabRoot: `C:\Lab`, DataRoot: `C:\Lab\data`,
	}
	var mu sync.Mutex
	var calls []string
	sampled := make(chan struct{}, 8)
	host := &fakeHost{diskFn: func(root string) (int64, error) {
		if root != `C:\` {
			return 0, fmt.Errorf("unexpected root %q", root)
		}
		mu.Lock()
		calls = append(calls, root)
		n := len(calls)
		mu.Unlock()
		select {
		case sampled <- struct{}{}:
		default:
		}
		switch n {
		case 1:
			return 1000, nil
		case 2:
			return 0, fmt.Errorf("transient IO error")
		case 3:
			return 900, nil
		case 4:
			return 950, nil
		default:
			return 0, fmt.Errorf("unexpected call %d", n)
		}
	}}
	observer, err := newStorageObserver(c, "", host, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	<-sampled // baseline
	ticks := make(chan time.Time, 2)
	observer.startLoop(ticks, nil)
	for i := 0; i < 2; i++ {
		ticks <- time.Now()
		select {
		case <-sampled:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for sample")
		}
	}
	observer.stop()
	mu.Lock()
	afterStop := len(calls)
	mu.Unlock()
	if afterStop != 3 {
		t.Fatalf("calls before stop = %d, want 3", afterStop)
	}
	ticks <- time.Now()
	mu.Lock()
	if len(calls) != afterStop {
		t.Fatalf("sampler continued after stop: %d -> %d", afterStop, len(calls))
	}
	mu.Unlock()
	receipts, err := observer.finish()
	if err != nil {
		t.Fatal(err)
	}
	if len(receipts) != 1 {
		t.Fatalf("receipts = %#v", receipts)
	}
	r := receipts[0]
	if *r.BaselineFreeBytes != 1000 || *r.MinFreeBytes != 900 || *r.FinalFreeBytes != 950 ||
		*r.MaxObservedDropFromBaselineBytes != 100 || *r.SampleCount != 3 || *r.SampleFailures != 1 ||
		r.Status != storageStatusPartial {
		t.Fatalf("receipt = %#v", r)
	}

	host.diskFn = func(string) (int64, error) {
		mu.Lock()
		n := len(calls)
		calls = append(calls, "final")
		mu.Unlock()
		if n == 0 {
			return 1000, nil
		}
		return 0, fmt.Errorf("final root missing")
	}
	mu.Lock()
	calls = nil
	mu.Unlock()
	finalObserver, err := newStorageObserver(c, "", host, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	finalObserver.startLoop(make(chan time.Time), nil)
	finalObserver.stop()
	if _, err := finalObserver.finish(); err == nil || !strings.Contains(err.Error(), "final observation unreadable") {
		t.Fatalf("final failure err = %v", err)
	}
}

func TestStorageObservationRecorderFailureRecordsNoCompletion(t *testing.T) {
	casePath, stateDir, host := fixture(t, standardActions()[:1])
	c, _, caseSHA, err := LoadCase(casePath)
	if err != nil {
		t.Fatal(err)
	}
	dataDrive, ok := windowsDriveLetter(c.DataRoot)
	if !ok {
		t.Fatalf("case data_root has no local drive: %q", c.DataRoot)
	}
	dataDriveRoot := dataDrive + `\`
	mid := make(chan struct{})
	var once sync.Once
	var mu sync.Mutex
	calls := 0
	host.diskFn = func(root string) (int64, error) {
		if root == dataDriveRoot {
			mu.Lock()
			calls++
			n := calls
			mu.Unlock()
			if n >= 2 {
				once.Do(func() { close(mid) })
			}
		}
		return 1000, nil
	}
	host.recorder = func(RecorderRequest) error {
		select {
		case <-mid:
		case <-time.After(2 * time.Second):
			return fmt.Errorf("timed out waiting for sample")
		}
		return fmt.Errorf("simulated recorder failure")
	}
	outcome, err := Run(casePath, Runtime{
		Host: host, Prompter: &fakePrompter{}, StateDir: stateDir, StorageSampleInterval: 2 * time.Millisecond,
	}, false)
	if err == nil || !strings.Contains(err.Error(), "recorder failed") || outcome.Status == "complete" {
		t.Fatalf("outcome=%#v err=%v", outcome, err)
	}
	events, _, err := ReadEvents(filepath.Join(stateDir, "events.jsonl"), c, caseSHA)
	if err != nil {
		t.Fatal(err)
	}
	failed := false
	for _, event := range events {
		if event.Type == EventActionCompleted {
			t.Fatal("recorder failure produced action_completed")
		}
		if event.Type == EventActionFailed && event.Reason == "recorder_failed" {
			failed = true
		}
	}
	if !failed {
		t.Fatalf("events = %#v", events)
	}
}

func replayEvents(c ApprovedCase, caseSHA string, storage []StorageDriveReceipt) []Event {
	digest := sha([]byte("assoc"))
	receipt := &Receipt{
		Kind: "recording", RecordingID: "rec-install-1", Action: "install", SHA256: sha([]byte("video")),
		Bytes: 10, DurationMs: 5000, Width: 1280, Height: 720, HostKind: c.HostKind,
		AssociationsDigest: digest, DiskFreeBeforeBytes: 1000, DiskFreeAfterBytes: 900,
		StorageDrives: storage,
	}
	events := []Event{{
		Type: EventPreflight, Reason: "preflight verified",
		Receipt: &Receipt{
			Kind: "preflight", HostKind: c.HostKind, CaseSHA256: caseSHA,
			AssociationsDigest: digest, DiskFreeBeforeBytes: 1000, FootprintBeforeBytes: 10,
		},
	}}
	for _, scope := range RequiredConsents["install"] {
		events = append(events, Event{
			Type: EventConsent, Action: "install", Scope: scope,
			Receipt: &Receipt{Kind: "consent", HostKind: c.HostKind, Action: "install", Scope: scope, CaseSHA256: caseSHA},
		})
	}
	events = append(events,
		Event{Type: EventActionStarted, Action: "install", Reason: "recorder handoff to operator"},
		Event{Type: EventActionCompleted, Action: "install", Receipt: receipt},
		Event{Type: EventComplete, Reason: "approved case completed",
			Receipt: &Receipt{Kind: "case", HostKind: c.HostKind, CaseSHA256: caseSHA}},
	)
	return events
}

func writeReplayEvents(t *testing.T, path string, events []Event, c ApprovedCase, caseSHA string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	start := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	for i := range events {
		events[i].SchemaVersion = EventSchema
		events[i].Seq = int64(i + 1)
		events[i].RunID = c.RunID
		events[i].CaseSHA256 = caseSHA
		events[i].At = start.Add(time.Duration(i) * time.Second)
		line, err := json.Marshal(events[i])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(append(line, '\n')); err != nil {
			t.Fatal(err)
		}
	}
}

func cloneReplayEvents(t *testing.T, events []Event) []Event {
	t.Helper()
	raw, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	var cloned []Event
	if err := json.Unmarshal(raw, &cloned); err != nil {
		t.Fatal(err)
	}
	return cloned
}

func TestStorageReceiptReplayBackwardsCompatibleAndRejectsBadShape(t *testing.T) {
	casePath, _, _ := fixture(t, standardActions()[:1])
	c, _, caseSHA, err := LoadCase(casePath)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	eventPath := filepath.Join(dir, "events.jsonl")
	evidenceDir := filepath.Join(dir, "evidence")
	rolesByDrive := disposableStorageRoles(c, evidenceDir)
	drives := make([]string, 0, len(rolesByDrive))
	for drive := range rolesByDrive {
		drives = append(drives, drive)
	}
	sort.Strings(drives)
	validStorage := func() []StorageDriveReceipt {
		receipts := make([]StorageDriveReceipt, 0, len(drives))
		for _, drive := range drives {
			receipts = append(receipts, StorageDriveReceipt{
				Drive: drive, Roles: append([]string(nil), rolesByDrive[drive]...),
				BaselineFreeBytes: i64ptr(1000), MinFreeBytes: i64ptr(900), FinalFreeBytes: i64ptr(900),
				MaxObservedDropFromBaselineBytes: i64ptr(100), SampleCount: intptr(3), SampleFailures: intptr(0),
				Status: storageStatusComplete,
			})
		}
		return receipts
	}
	usedDrives := map[string]bool{}
	for _, drive := range drives {
		usedDrives[drive] = true
	}
	extraDrive := ""
	for _, letter := range "ABCDEFGHIJKLMNOPQRSTUVWXYZ" {
		candidate := string(letter) + ":"
		if !usedDrives[candidate] {
			extraDrive = candidate
			break
		}
	}
	read := func(events []Event) error {
		writeReplayEvents(t, eventPath, events, c, caseSHA)
		_, _, err := ReadEvents(eventPath, c, caseSHA)
		return err
	}
	if err := read(replayEvents(c, caseSHA, nil)); err != nil {
		t.Fatalf("historical event log rejected: %v", err)
	}
	if err := read(replayEvents(c, caseSHA, validStorage())); err != nil {
		t.Fatalf("valid storage receipt rejected: %v", err)
	}
	find := func(events []Event, typ string) *Receipt {
		for i := range events {
			if events[i].Type == typ {
				return events[i].Receipt
			}
		}
		t.Fatalf("missing event %s", typ)
		return nil
	}
	for _, tc := range []struct {
		name   string
		mutate func([]Event)
		want   string
	}{
		{"mismatched roles", func(events []Event) {
			find(events, EventActionCompleted).StorageDrives[0].Roles = []string{"data", "install"}
		}, "roles"},
		{"extra drive", func(events []Event) {
			r := find(events, EventActionCompleted)
			r.StorageDrives = append(r.StorageDrives, StorageDriveReceipt{
				Drive: extraDrive, Roles: []string{"install"},
				BaselineFreeBytes: i64ptr(1000), MinFreeBytes: i64ptr(900), FinalFreeBytes: i64ptr(900),
				MaxObservedDropFromBaselineBytes: i64ptr(100), SampleCount: intptr(3), SampleFailures: intptr(0),
				Status: storageStatusComplete,
			})
		}, "approved drives"},
		{"missing min bound", func(events []Event) {
			find(events, EventActionCompleted).StorageDrives[0].MinFreeBytes = nil
		}, "missing required bounds"},
		{"complete with failures", func(events []Event) {
			find(events, EventActionCompleted).StorageDrives[0].SampleFailures = intptr(1)
		}, "claims complete status"},
		{"partial without failures", func(events []Event) {
			find(events, EventActionCompleted).StorageDrives[0].Status = storageStatusPartial
		}, "claims partial status"},
		{"bad max drop", func(events []Event) {
			find(events, EventActionCompleted).StorageDrives[0].MaxObservedDropFromBaselineBytes = i64ptr(50)
		}, "inconsistent minimum/drop"},
		{"legacy data drive mismatch", func(events []Event) {
			find(events, EventActionCompleted).DiskFreeAfterBytes = 800
		}, "legacy disk_free_bytes"},
		{"preflight injection", func(events []Event) {
			find(events, EventPreflight).StorageDrives = validStorage()
		}, "preflight event lacks"},
		{"consent injection", func(events []Event) {
			find(events, EventConsent).StorageDrives = validStorage()
		}, "consent event lacks"},
		{"complete injection", func(events []Event) {
			find(events, EventComplete).StorageDrives = validStorage()
		}, "complete event lacks"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := cloneReplayEvents(t, replayEvents(c, caseSHA, validStorage()))
			tc.mutate(events)
			err := read(events)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("ReadEvents err = %v, want %q", err, tc.want)
			}
		})
	}
}

type failingFootprintHost struct {
	*fakeHost
	failAt           int
	callsToFootprint int
}

func (h *failingFootprintHost) DirectoryFootprint(root string) (int64, error) {
	h.callsToFootprint++
	if h.callsToFootprint == h.failAt {
		return 0, fmt.Errorf("unreadable sensitive test path")
	}
	return h.fakeHost.DirectoryFootprint(root)
}

func TestActionDoesNotTreatUnreadableFootprintAsZero(t *testing.T) {
	for _, failAt := range []int{2, 3} {
		t.Run(fmt.Sprintf("measurement-%d", failAt), func(t *testing.T) {
			casePath, stateDir, fake := fixture(t, standardActions()[:1])
			host := &failingFootprintHost{fakeHost: fake, failAt: failAt}
			outcome, err := Run(casePath, Runtime{Host: host, Prompter: &fakePrompter{}, StateDir: stateDir}, false)
			if err == nil || outcome.Status == "complete" || strings.Contains(err.Error(), "sensitive test path") {
				t.Fatalf("unexpected outcome: %s, %v", outcome.Status, err)
			}
			if len(fake.calls) != failAt-2 {
				t.Fatalf("recorder calls: %d", len(fake.calls))
			}
			journal, err := os.ReadFile(filepath.Join(stateDir, "events.jsonl"))
			if err != nil || !strings.Contains(string(journal), "footprint_unreadable") || strings.Contains(string(journal), "sensitive test path") {
				t.Fatalf("missing sanitized failure: %v", err)
			}
		})
	}
}
