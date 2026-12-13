package openemr

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/capacity"
)

type fakeRunner struct {
	calls               [][]string
	objects             map[string]string
	networkInspectErr   error
	networkInspectReply []byte
}

func (f *fakeRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, append([]string(nil), args...))
	if len(args) == 0 {
		return nil, errors.New("empty command")
	}
	switch args[0] {
	case "info":
		if len(args) > 1 && args[1] == "--format" {
			return []byte("/docker-root\n"), nil
		}
		return []byte("ok"), nil
	case "image":
		return []byte("[]"), nil
	case "network":
		if args[1] == "inspect" {
			if f.networkInspectErr != nil {
				return nil, f.networkInspectErr
			}
			if f.networkInspectReply != nil {
				return f.networkInspectReply, nil
			}
			return nil, errors.New("Error: no such network")
		}
		return []byte("created"), nil
	case "run":
		name := ""
		kind := ""
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "--name" {
				name = args[i+1]
			}
			if args[i] == "--label" && strings.HasPrefix(args[i+1], labelKind+"=") {
				kind = strings.TrimPrefix(args[i+1], labelKind+"=")
			}
		}
		state := map[string]any{"Status": "running", "Health": map[string]string{"Status": "healthy"}}
		config := map[string]any{"Image": args[len(args)-1], "Labels": map[string]string{labelResource: "openemr", labelInstance: "demo", labelKind: kind}}
		row := map[string]any{"Name": "/" + name, "Config": config, "State": state, "NetworkSettings": map[string]any{"Ports": map[string]any{}}}
		b, _ := json.Marshal([]any{row})
		f.objects[name] = string(b)
		return []byte(name), nil
	case "inspect":
		if len(args) > 1 {
			if b, ok := f.objects[args[1]]; ok {
				return []byte(b), nil
			}
		}
		return nil, errors.New("Error: no such object")
	case "start", "stop", "rm":
		return []byte("ok"), nil
	default:
		return []byte("ok"), nil
	}
}

type fakeAdmission struct{ jobs int }
type fakeDiskJob struct{}

func (*fakeDiskJob) Heartbeat(context.Context) error { return nil }
func (*fakeDiskJob) Complete(context.Context) error  { return nil }
func (a *fakeAdmission) ReserveJob(_ context.Context, owner, job string, paths []capacity.DiskJobPath) (DiskJobLease, error) {
	if owner != "resource:openemr" || job == "" || len(paths) != 2 {
		return nil, errors.New("invalid admission request")
	}
	a.jobs++
	return &fakeDiskJob{}, nil
}

func fixtureOwner(t *testing.T) (*Owner, *fakeRunner, *fakeAdmission) {
	t.Helper()
	runner := &fakeRunner{objects: map[string]string{}}
	adm := &fakeAdmission{}
	return &Owner{Home: t.TempDir(), DataRoot: t.TempDir(), CredentialRoot: t.TempDir(), Images: Images{Database: DatabaseImage, OpenEMR: map[string]string{"8.4.1": Image841, "8.5.0": Image850}}, Runner: runner, Admission: adm}, runner, adm
}

func TestStartCreatesIsolatedOwnerLabelledInstanceWithoutPasswordArgs(t *testing.T) {
	o, runner, adm := fixtureOwner(t)
	r, err := o.Start(context.Background(), "demo", "8.4.1")
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "healthy" || r.Version != "8.4.1" {
		t.Fatalf("start receipt = %+v", r)
	}
	if adm.jobs != 1 {
		t.Fatalf("admission jobs=%d want 1", adm.jobs)
	}
	if _, err := o.Status(context.Background(), "other"); err != nil {
		t.Fatal(err)
	}
	var sawDB, sawApp bool
	for _, args := range runner.calls {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "MARIADB_ROOT_PASSWORD=") || strings.Contains(joined, "OE_PASS=") {
			t.Fatalf("secret exposed in Docker argv: %s", joined)
		}
		if strings.Contains(joined, "vrooli-openemr-db-demo") {
			sawDB = true
		}
		if strings.Contains(joined, "vrooli-openemr-app-demo") {
			sawApp = true
		}
	}
	if !sawDB || !sawApp {
		t.Fatalf("containers created db=%t app=%t", sawDB, sawApp)
	}
	if _, err := o.paths("../escape"); !errors.Is(err, ErrInvalidInstance) {
		t.Fatalf("unsafe instance ID error = %v", err)
	}
}

func TestOpenEMRUsesSeparatePrivateCredentialRootAndCopiesLegacySecretForward(t *testing.T) {
	o, _, _ := fixtureOwner(t)
	o.CredentialRoot = filepath.Join(t.TempDir(), "credential-root")
	p, err := o.paths("demo")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p.Secret, o.CredentialRoot+string(filepath.Separator)) || !strings.HasPrefix(p.KopiaRoot, o.CredentialRoot+string(filepath.Separator)) {
		t.Fatalf("credential paths escaped the credential root: %#v", p)
	}
	if strings.HasPrefix(p.Root, o.CredentialRoot+string(filepath.Separator)) {
		t.Fatalf("instance data unexpectedly moved under credentials: %#v", p)
	}
	if err := os.MkdirAll(filepath.Dir(p.LegacySecret), 0o700); err != nil {
		t.Fatal(err)
	}
	legacy := []byte("synthetic=legacy-value\n")
	if err := os.WriteFile(p.LegacySecret, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	values, err := o.Credentials("demo")
	if err != nil {
		t.Fatal(err)
	}
	if values["synthetic"] != "legacy-value" {
		t.Fatalf("owner credential response = %#v", values)
	}
	if err := o.ensureDirs(p); err != nil {
		t.Fatal(err)
	}
	got, err := o.ensureSecret(p, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(legacy) {
		t.Fatalf("copied credential = %q, want legacy fixture bytes", got)
	}
	if got, err := os.ReadFile(p.LegacySecret); err != nil || string(got) != string(legacy) {
		t.Fatalf("legacy credential source changed: %q, %v", got, err)
	}
	for _, dir := range []string{o.CredentialRoot, filepath.Dir(p.Secret), p.KopiaRoot} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Errorf("credential directory %s: %v", dir, err)
		} else if info.Mode().Perm() != 0o700 {
			t.Errorf("credential directory %s mode=%v, want 0700", dir, info.Mode().Perm())
		}
	}
	if info, err := os.Stat(p.Secret); err != nil {
		t.Fatalf("copied credential stat: %v", err)
	} else if info.Mode().Perm() != 0o600 {
		t.Fatalf("copied credential mode=%v, want 0600", info.Mode().Perm())
	}
}

func TestRemoveRunsUnderDiskAdmission(t *testing.T) {
	o, _, adm := fixtureOwner(t)
	p, err := o.paths("demo")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(p.Root, "database"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p.Secret), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Secret, []byte("synthetic-login-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := o.Remove(context.Background(), "demo")
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "removed" {
		t.Fatalf("remove receipt = %+v", r)
	}
	if adm.jobs != 1 {
		t.Fatalf("admission jobs=%d want 1", adm.jobs)
	}
	for _, path := range []string{p.Root, p.Secret} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("cleanup receipt returned but sensitive path %s remains or cannot be checked: %v", path, err)
		}
	}
}

func TestRemoveReportsUnverifiedWhenHostLstatFails(t *testing.T) {
	o, _, _ := fixtureOwner(t)
	p, err := o.paths("demo")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(p.Root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p.Secret), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Secret, []byte("synthetic-login-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	verifyErr := errors.New("injected host path stat failure")
	o.lstat = func(path string) (os.FileInfo, error) {
		if path == p.Root {
			return nil, verifyErr
		}
		return os.Lstat(path)
	}

	receipt, err := o.Remove(context.Background(), "demo")
	if !errors.Is(err, verifyErr) {
		t.Fatalf("Remove error = %v, want host verification error", err)
	}
	if receipt.Status != "cleanup_unverified" || receipt.Status == "removed" {
		t.Fatalf("verification failure receipt = %+v, want explicit cleanup_unverified", receipt)
	}
	if !strings.Contains(receipt.Details, "could not be confirmed") {
		t.Fatalf("verification failure details are not explicit: %+v", receipt)
	}
}

func TestRemoveFailsClosedOnUnknownNetworkInspectionErrors(t *testing.T) {
	for _, networkErr := range []error{
		errors.New("permission denied while inspecting network"),
		errors.New("Cannot connect to the Docker daemon"),
		errors.New("temporary transport failure"),
	} {
		t.Run(networkErr.Error(), func(t *testing.T) {
			o, runner, _ := fixtureOwner(t)
			p, err := o.paths("demo")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(p.Root, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(p.Secret), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p.Secret, []byte("synthetic-secret"), 0o600); err != nil {
				t.Fatal(err)
			}
			runner.networkInspectErr = networkErr
			receipt, err := o.Remove(context.Background(), "demo")
			if err == nil || receipt.Status == "removed" {
				t.Fatalf("unknown network state produced cleanup success: receipt=%+v err=%v", receipt, err)
			}
			for _, path := range []string{p.Root, p.Secret} {
				if _, statErr := os.Lstat(path); statErr != nil {
					t.Fatalf("unknown network state should preserve local path %s, got %v", path, statErr)
				}
			}
		})
	}
}

func TestRemoveRejectsForeignNetworkAndPreservesSensitivePaths(t *testing.T) {
	o, runner, _ := fixtureOwner(t)
	p, err := o.paths("demo")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(p.Root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p.Secret), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Secret, []byte("synthetic-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner.networkInspectReply = []byte(`[{"Labels":{"` + labelResource + `":"openemr","` + labelInstance + `":"other"}}]`)
	receipt, err := o.Remove(context.Background(), "demo")
	if !errors.Is(err, ErrForeignObject) || receipt.Status == "removed" {
		t.Fatalf("foreign network produced cleanup success: receipt=%+v err=%v", receipt, err)
	}
	for _, path := range []string{p.Root, p.Secret} {
		if _, statErr := os.Lstat(path); statErr != nil {
			t.Fatalf("foreign network rejection should preserve %s, got %v", path, statErr)
		}
	}
}

func TestRemoveRejectsInvalidIDBeforeAdmission(t *testing.T) {
	o, _, adm := fixtureOwner(t)
	if _, err := o.Remove(context.Background(), "../unsafe"); !errors.Is(err, ErrInvalidInstance) {
		t.Fatalf("Remove error = %v, want ErrInvalidInstance", err)
	}
	if adm.jobs != 0 {
		t.Fatalf("invalid remove acquired %d admission jobs", adm.jobs)
	}
}

func TestStopRefusesForeignContainerLabels(t *testing.T) {
	o, runner, _ := fixtureOwner(t)
	_, err := o.Start(context.Background(), "demo", "8.5.0")
	if err != nil {
		t.Fatal(err)
	}
	runner.objects["vrooli-openemr-app-demo"] = strings.Replace(runner.objects["vrooli-openemr-app-demo"], "\""+labelInstance+"\":\"demo\"", "\""+labelInstance+"\":\"other\"", 1)
	if _, err = o.Stop(context.Background(), "demo"); !errors.Is(err, ErrForeignObject) {
		t.Fatalf("Stop error = %v want ErrForeignObject", err)
	}
}

func TestLogSanitizerRedactsSecretValues(t *testing.T) {
	got := sanitizeLog("MYSQL_PASS=hidden\nOE_PASS=also-hidden\nnormal log\n")
	if strings.Contains(got, "hidden") || strings.Contains(got, "also-hidden") {
		t.Fatalf("logs leaked secret: %s", got)
	}
	if !strings.Contains(got, "normal log") {
		t.Fatalf("normal line was lost: %s", got)
	}
}

func TestSnapshotAndRestoreVerifyBothOwnedDataTrees(t *testing.T) {
	o, runner, adm := fixtureOwner(t)
	if _, err := o.Start(context.Background(), "demo", "8.4.1"); err != nil {
		t.Fatal(err)
	}
	p, _ := o.paths("demo")
	if err := os.MkdirAll(filepath.Join(p.Site, "default"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.Site, "default", "sqlconf.php"), []byte("<?php $config = 1;"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.Database, "synthetic-db-state"), []byte("db-before"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.Site, "synthetic-site-state"), []byte("site-before"), 0o600); err != nil {
		t.Fatal(err)
	}
	snap, err := o.Snapshot(context.Background(), "demo")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Status != "snapshot-verified" || snap.Version != "8.4.1" {
		t.Fatalf("snapshot receipt = %+v", snap)
	}
	callCount := len(runner.calls)
	verified, err := o.VerifySnapshot("demo", snap.Snapshot)
	if err != nil || verified.Status != "snapshot-verified" || verified.SHA256 == "" {
		t.Fatalf("offline snapshot verification = %+v, %v", verified, err)
	}
	if len(runner.calls) != callCount {
		t.Fatal("offline snapshot verification contacted Docker")
	}
	if _, err = o.VerifySnapshot("other", snap.Snapshot); err == nil {
		t.Fatal("snapshot belonging to another instance verified")
	}
	if err = os.WriteFile(filepath.Join(p.Database, "synthetic-db-state"), []byte("db-mutated"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(p.Site, "synthetic-site-state"), []byte("site-mutated"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := o.Restore(context.Background(), "demo", snap.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "restored" || r.Version != "8.4.1" {
		t.Fatalf("restore receipt = %+v", r)
	}
	if r.RecoverySnapshot == "" {
		t.Fatalf("restore receipt omitted retained pre-restore recovery point: %+v", r)
	}
	if _, err = o.VerifySnapshot("demo", r.RecoverySnapshot); err != nil {
		t.Fatalf("pre-restore recovery point failed offline verification: %v", err)
	}
	for path, want := range map[string]string{filepath.Join(p.Database, "synthetic-db-state"): "db-before", filepath.Join(p.Site, "synthetic-site-state"): "site-before"} {
		got, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if string(got) != want {
			t.Fatalf("%s = %q want %q", path, got, want)
		}
	}
	if adm.jobs != 3 {
		t.Fatalf("admission jobs=%d want start+snapshot+restore", adm.jobs)
	}
	if err = os.WriteFile(filepath.Join(snap.Snapshot, "site.tar.gz"), []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	callCount = len(runner.calls)
	if _, err = o.VerifySnapshot("demo", snap.Snapshot); err == nil {
		t.Fatal("tampered archive verified")
	}
	if len(runner.calls) != callCount {
		t.Fatal("offline snapshot verification contacted Docker")
	}
}

func TestFailedRestoreReappliesRetainedRecoverySnapshot(t *testing.T) {
	requested := errors.New("injected requested snapshot startup failure")
	recovery := Receipt{InstanceID: "demo", Status: "snapshot-verified", Snapshot: "/synthetic/recovery"}
	manifest := snapshotManifest{Schema: 1, InstanceID: "demo", Version: "8.4.1"}
	state := "requested-partial"
	var applied []string
	result, err := recoverFailedRestore("demo", recovery, requested,
		func(path string) (snapshotManifest, string, error) {
			if path != recovery.Snapshot {
				return snapshotManifest{}, "", errors.New("wrong recovery snapshot")
			}
			return manifest, path, nil
		},
		func(_ context.Context, m snapshotManifest, path string) (Receipt, error) {
			applied = append(applied, path)
			state = m.Version
			return Receipt{Status: "restored", Version: m.Version}, nil
		}, context.Background())
	if err == nil || !strings.Contains(err.Error(), "original state recovered") {
		t.Fatalf("recovery result error = %v", err)
	}
	if result.Status != "recovered" || result.RecoverySnapshot != recovery.Snapshot || state != "8.4.1" {
		t.Fatalf("recovery result=%+v state=%q", result, state)
	}
	if len(applied) != 1 || applied[0] != recovery.Snapshot {
		t.Fatalf("apply paths = %v; expected retained recovery point reapplication", applied)
	}
}

func TestFailedRecoveryReapplicationReturnsExplicitUnknownState(t *testing.T) {
	requested := errors.New("injected requested restore failure")
	rollback := errors.New("injected recovery startup failure")
	recovery := Receipt{InstanceID: "demo", Snapshot: "/synthetic/recovery"}
	result, err := recoverFailedRestore("demo", recovery, requested,
		func(path string) (snapshotManifest, string, error) {
			return snapshotManifest{Schema: 1, InstanceID: "demo", Version: "8.4.1"}, path, nil
		},
		func(context.Context, snapshotManifest, string) (Receipt, error) {
			return Receipt{}, rollback
		}, context.Background())
	if err == nil || !strings.Contains(err.Error(), "target state is unknown") || !errors.Is(err, rollback) {
		t.Fatalf("unknown-state error = %v", err)
	}
	if result.Status != "state-unknown" || result.RecoverySnapshot != recovery.Snapshot || !strings.Contains(result.Details, "target state is unknown") {
		t.Fatalf("unknown-state receipt = %+v", result)
	}
}
