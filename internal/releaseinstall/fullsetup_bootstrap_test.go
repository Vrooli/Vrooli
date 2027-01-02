package releaseinstall

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/vrooli/vrooli/internal/cliinstall"
	hosttools "github.com/vrooli/vrooli/internal/tools"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

func bootstrapLauncherFixtures(t *testing.T, home string, target publicbundle.Target) map[string]fullSetupBootstrapLauncher {
	t.Helper()
	profile, err := setupcontract.Resolve("development")
	if err != nil {
		t.Fatal(err)
	}
	expected, err := fullSetupBootstrapLaunchers(
		filepath.Join(home, ".vrooli"), target, profile.BootstrapTools,
		hosttools.Manifests, map[string]bool{},
	)
	if err != nil {
		t.Fatal(err)
	}
	return expected
}

func writeBootstrapLauncherFixtures(t *testing.T, home string, target publicbundle.Target) map[string]fullSetupBootstrapLauncher {
	t.Helper()
	privateFixtureDir(t, filepath.Join(home, ".vrooli"))
	if err := os.MkdirAll(filepath.Join(home, ".vrooli", "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	expected := bootstrapLauncherFixtures(t, home, target)
	for _, launcher := range expected {
		writeFixtureFile(t, launcher.Path, launcher.Bytes, 0o700)
		writeFixtureFile(t, launcher.Payload, []byte("payload fixture, never run"), 0o700)
	}
	return expected
}

func currentBootstrapTarget() publicbundle.Target {
	return publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
}

func TestFullSetupAcceptsOnlyExactDefaultBootstrapLaunchersAndPreservesThem(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	target := currentBootstrapTarget()
	expected := writeBootstrapLauncherFixtures(t, home, target)
	before := map[string]os.FileInfo{}
	for _, launcher := range expected {
		info, err := os.Lstat(launcher.Path)
		if err != nil {
			t.Fatal(err)
		}
		before[launcher.Path] = info
	}

	req := withFullSetupSuccess(fullSetupRequest(f, anchor, home))
	req.InstallDir = ""
	plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	prepared.close()
	if plan.State != "fresh" || len(plan.Blockers) != 0 || plan.Location.InstallDir != publicbundle.RuntimeBinDir(home) {
		t.Fatalf("plan = %+v", plan)
	}
	outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, fullSetupLookPath())
	if err != nil || !outcome.Complete || !outcome.Verification.Ready {
		t.Fatalf("outcome = %+v, %v", outcome, err)
	}
	for name, launcher := range expected {
		actual, err := os.ReadFile(launcher.Path)
		if err != nil || !bytes.Equal(actual, launcher.Bytes) {
			t.Fatalf("%s launcher changed after installation: %q, %v", name, actual, err)
		}
		info, err := os.Lstat(launcher.Path)
		if err != nil || !os.SameFile(before[launcher.Path], info) {
			t.Fatalf("%s launcher was replaced after installation: %+v, %v", name, info, err)
		}
	}
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range record.Entries {
		for _, launcher := range expected {
			if filepath.Clean(entry.Path) == filepath.Clean(launcher.Path) {
				t.Fatalf("pre-existing launcher was claimed by the release ledger: %+v", entry)
			}
		}
	}
}

func TestFullSetupRejectsBootstrapLauncherOccupancyVariants(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	target := currentBootstrapTarget()
	mutations := map[string]func(t *testing.T, home string, expected map[string]fullSetupBootstrapLauncher){
		"custom directory": func(t *testing.T, home string, expected map[string]fullSetupBootstrapLauncher) {
			custom := filepath.Join(home, "custom-bin")
			if err := os.MkdirAll(custom, 0o700); err != nil {
				t.Fatal(err)
			}
			for name, launcher := range expected {
				body, err := os.ReadFile(launcher.Path)
				if err != nil {
					t.Fatal(err)
				}
				writeFixtureFile(t, filepath.Join(custom, name), body, 0o700)
			}
		},
		"occupied CLI": func(t *testing.T, home string, _ map[string]fullSetupBootstrapLauncher) {
			writeFixtureFile(t, filepath.Join(home, ".vrooli", "bin", "vrooli"), []byte("existing cli"), 0o700)
		},
		"foreign entry": func(t *testing.T, home string, _ map[string]fullSetupBootstrapLauncher) {
			writeFixtureFile(t, filepath.Join(home, ".vrooli", "bin", "foreign.txt"), []byte("mine"), 0o600)
		},
		"foreign only": func(t *testing.T, home string, expected map[string]fullSetupBootstrapLauncher) {
			for _, launcher := range expected {
				if err := os.Remove(launcher.Path); err != nil {
					t.Fatal(err)
				}
			}
			writeFixtureFile(t, filepath.Join(home, ".vrooli", "bin", "foreign.txt"), []byte("mine"), 0o600)
		},
		"missing payload": func(t *testing.T, _ string, expected map[string]fullSetupBootstrapLauncher) {
			for _, launcher := range expected {
				if err := os.Remove(launcher.Payload); err != nil {
					t.Fatal(err)
				}
				return
			}
		},
		"redirected payload": func(t *testing.T, home string, expected map[string]fullSetupBootstrapLauncher) {
			for _, launcher := range expected {
				target := filepath.Join(home, "different")
				if err := os.Rename(launcher.Payload, target); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, launcher.Payload); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
				return
			}
		},
		"missing launcher": func(t *testing.T, home string, expected map[string]fullSetupBootstrapLauncher) {
			for name, launcher := range expected {
				if name == "go" || name == "go.bat" {
					continue
				}
				if err := os.Remove(launcher.Path); err != nil {
					t.Fatal(err)
				}
			}
		},
		"tampered bytes": func(t *testing.T, _ string, expected map[string]fullSetupBootstrapLauncher) {
			for name, launcher := range expected {
				if name == "node" || name == "node.bat" {
					writeFixtureFile(t, launcher.Path, append(append([]byte(nil), launcher.Bytes...), []byte("# changed\n")...), 0o700)
				}
			}
		},
		"not executable": func(t *testing.T, _ string, expected map[string]fullSetupBootstrapLauncher) {
			if runtime.GOOS == "windows" {
				t.Skip("executable mode is not enforced on windows")
			}
			for _, launcher := range expected {
				if err := os.Chmod(launcher.Path, 0o600); err != nil {
					t.Fatal(err)
				}
				break
			}
		},
		"symlink launcher": func(t *testing.T, _ string, expected map[string]fullSetupBootstrapLauncher) {
			for name, launcher := range expected {
				if name != "node" && name != "node.bat" {
					continue
				}
				outside := filepath.Join(t.TempDir(), name)
				writeFixtureFile(t, outside, launcher.Bytes, 0o700)
				if err := os.Remove(launcher.Path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, launcher.Path); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			}
		},
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			expected := writeBootstrapLauncherFixtures(t, home, target)
			mutate(t, home, expected)
			req := withFullSetupSuccess(fullSetupRequest(f, anchor, home))
			req.InstallDir = ""
			if name == "custom directory" {
				req.InstallDir = filepath.Join(home, "custom-bin")
			}
			plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, fullSetupLookPath())
			if err != nil {
				t.Fatal(err)
			}
			prepared.close()
			if plan.State != "blocked" || !hasFullSetupBlocker(plan.Blockers, "install-dir-occupied") {
				t.Fatalf("plan = %+v", plan)
			}
		})
	}
}

func TestFullSetupRejectsBootstrapLaunchersForWrongTarget(t *testing.T) {
	ctx := t.Context()
	f, anchor := windowsFullSetupFixture(t, false)
	home := t.TempDir()
	wrong := bootstrapLauncherFixtures(t, home, publicbundle.Target{OS: "windows", Arch: "arm64"})
	privateFixtureDir(t, filepath.Join(home, ".vrooli"))
	if err := os.MkdirAll(filepath.Join(home, ".vrooli", "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, launcher := range wrong {
		writeFixtureFile(t, launcher.Path, launcher.Bytes, 0o700)
	}
	req := windowsFullSetupRequest(f, anchor, home)
	req.InstallDir = ""
	plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	prepared.close()
	if plan.State != "blocked" || !hasFullSetupBlocker(plan.Blockers, "install-dir-occupied") {
		t.Fatalf("wrong-target plan = %+v", plan)
	}
}

func TestFullSetupConfirmRechecksBootstrapLauncherDrift(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	target := currentBootstrapTarget()
	drifts := map[string]func(t *testing.T, expected map[string]fullSetupBootstrapLauncher){
		"tamper": func(t *testing.T, expected map[string]fullSetupBootstrapLauncher) {
			for name, launcher := range expected {
				if name == "node" || name == "node.bat" {
					writeFixtureFile(t, launcher.Path, []byte("tampered\n"), 0o700)
				}
			}
		},
		"remove": func(t *testing.T, expected map[string]fullSetupBootstrapLauncher) {
			for name, launcher := range expected {
				if name == "go" || name == "go.bat" {
					if err := os.Remove(launcher.Path); err != nil {
						t.Fatal(err)
					}
				}
			}
		},
		"add foreign": func(t *testing.T, expected map[string]fullSetupBootstrapLauncher) {
			for _, launcher := range expected {
				targetDir := filepath.Dir(launcher.Path)
				writeFixtureFile(t, filepath.Join(targetDir, "foreign"), []byte("foreign"), 0o700)
				return
			}
			t.Fatal("expected bootstrap launchers are missing")
		},
		"link": func(t *testing.T, expected map[string]fullSetupBootstrapLauncher) {
			for name, launcher := range expected {
				if name != "node" && name != "node.bat" {
					continue
				}
				outside := filepath.Join(t.TempDir(), name)
				writeFixtureFile(t, outside, launcher.Bytes, 0o700)
				if err := os.Remove(launcher.Path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, launcher.Path); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			}
		},
	}
	for name, drift := range drifts {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			expected := writeBootstrapLauncherFixtures(t, home, target)
			req := withFullSetupSuccess(fullSetupRequest(f, anchor, home))
			req.InstallDir = ""
			plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, fullSetupLookPath())
			if err != nil {
				t.Fatal(err)
			}
			prepared.close()
			if plan.State != "fresh" {
				t.Fatalf("initial plan = %+v", plan)
			}
			drift(t, expected)
			again, againPrepared, err := reviewPreparedFullSetup(ctx, req, anchor, fullSetupLookPath())
			if err != nil {
				t.Fatal(err)
			}
			againPrepared.close()
			if again.State != "blocked" || !hasFullSetupBlocker(again.Blockers, "install-dir-occupied") {
				t.Fatalf("drifted review = %+v", again)
			}
			if _, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, fullSetupLookPath()); err == nil || !strings.Contains(err.Error(), "install-dir-occupied") {
				t.Fatalf("drifted confirm error = %v", err)
			}
			if _, err := os.Lstat(filepath.Join(home, ".vrooli", "bin", "vrooli")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("drifted confirm installed CLI: %v", err)
			}
			if _, found, err := ReadReceipt(home); err != nil || found {
				t.Fatalf("drifted confirm wrote receipt found=%v err=%v", found, err)
			}
		})
	}
}

func TestFullSetupBootstrapLauncherDerivationFailsClosed(t *testing.T) {
	manifest := func(body string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte(body)}
	}
	target := publicbundle.Target{OS: "linux", Arch: "amd64"}
	dirTarget := `{"when":{"os":"linux","arch":"amd64"},"url":"https://example.test/t.tgz","sha256":"x","archive":"tar.gz","layout":"dir","bin_path":"bin/tool"}`
	for name, tc := range map[string]struct {
		tools []string
		fsys  fstest.MapFS
	}{
		"missing manifest": {tools: []string{"go"}, fsys: fstest.MapFS{}},
		"malformed manifest": {
			tools: []string{"go"},
			fsys:  fstest.MapFS{"go/tool.json": manifest(`{`)},
		},
		"wrong manifest name": {
			tools: []string{"go"},
			fsys:  fstest.MapFS{"go/tool.json": manifest(`{"name":"node","commands":["go"],"acquisition":{"kind":"url","targets":[` + dirTarget + `]}}`)},
		},
		"ambiguous target": {
			tools: []string{"go"},
			fsys:  fstest.MapFS{"go/tool.json": manifest(`{"name":"go","commands":["go"],"acquisition":{"kind":"url","targets":[` + dirTarget + `,` + dirTarget + `]}}`)},
		},
		"unsupported predicate": {
			tools: []string{"go"},
			fsys:  fstest.MapFS{"go/tool.json": manifest(`{"name":"go","commands":["go"],"acquisition":{"kind":"url","targets":[{"when":{"os":"linux","arch":"amd64","gpu":"true"},"url":"https://example.test/t.tgz","sha256":"x","layout":"dir","bin_path":"bin/tool"}]}}`)},
		},
		"command collision": {
			tools: []string{"go", "node"},
			fsys: fstest.MapFS{
				"go/tool.json":   manifest(`{"name":"go","commands":["same"],"acquisition":{"kind":"url","targets":[` + dirTarget + `]}}`),
				"node/tool.json": manifest(`{"name":"node","commands":["same"],"acquisition":{"kind":"url","targets":[` + dirTarget + `]}}`),
			},
		},
		"payload escape": {
			tools: []string{"go"},
			fsys:  fstest.MapFS{"go/tool.json": manifest(`{"name":"go","commands":["go"],"acquisition":{"kind":"url","targets":[{"when":{"os":"linux","arch":"amd64"},"url":"https://example.test/t.tgz","sha256":"x","layout":"dir","bin_path":"../outside"}]}}`)},
		},
		"env escape": {
			tools: []string{"go"},
			fsys:  fstest.MapFS{"go/tool.json": manifest(`{"name":"go","commands":["go"],"acquisition":{"kind":"url","targets":[{"when":{"os":"linux","arch":"amd64"},"url":"https://example.test/t.tgz","sha256":"x","layout":"dir","bin_path":"bin/go","runtime_env":{"GOROOT":"../outside"}}]}}`)},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := fullSetupBootstrapLaunchers("/home/u/.vrooli", target, tc.tools, tc.fsys, map[string]bool{}); err == nil {
				t.Fatal("invalid bootstrap launcher declaration accepted")
			}
		})
	}

	if _, err := fullSetupBootstrapLaunchers("/home/u/.vrooli", target, []string{"go"},
		fstest.MapFS{"go/tool.json": manifest(`{"name":"go","commands":["vrooli"],"acquisition":{"kind":"url","targets":[` + dirTarget + `]}}`)},
		map[string]bool{"vrooli": true}); err == nil {
		t.Fatal("launcher collision with a release file accepted")
	}
	if _, err := fullSetupBootstrapLaunchers("/home/u/.vrooli", publicbundle.Target{OS: "windows", Arch: "amd64"}, []string{"go"},
		fstest.MapFS{"go/tool.json": manifest(`{"name":"go","commands":["vrooli"],"acquisition":{"kind":"url","targets":[{"when":{"os":"windows","arch":"amd64"},"url":"https://example.test/t.zip","sha256":"x","archive":"zip","layout":"dir","bin_path":"bin/go.exe"}]}}`)},
		map[string]bool{"vrooli.exe": true}); err == nil {
		t.Fatal("launcher command collision with a Windows release executable accepted")
	}
	packageOnly := fstest.MapFS{"git/tool.json": manifest(`{"name":"git","commands":["git"]}`)}
	if launchers, err := fullSetupBootstrapLaunchers("/home/u/.vrooli", target, []string{"git"}, packageOnly, map[string]bool{}); err != nil || len(launchers) != 0 {
		t.Fatalf("package bootstrap tool = %+v, %v", launchers, err)
	}

	profile, err := setupcontract.Resolve("development")
	if err != nil {
		t.Fatal(err)
	}
	real, err := fullSetupBootstrapLaunchers(filepath.Join("/home/u", ".vrooli"), currentBootstrapTarget(), profile.BootstrapTools, hosttools.Manifests, map[string]bool{})
	if err != nil {
		t.Fatal(err)
	}
	wantNames := []string{"go", "node"}
	if runtime.GOOS == "windows" {
		wantNames = []string{"go.bat", "node.bat"}
	}
	if len(real) != len(wantNames) {
		t.Fatalf("real bootstrap launchers = %+v", real)
	}
	for _, name := range wantNames {
		if _, ok := real[name]; !ok {
			t.Fatalf("real bootstrap launchers missing %s: %+v", name, real)
		}
	}
}

func bootstrapEntryFixtures(t *testing.T, home string, target publicbundle.Target) map[string]fullSetupBootstrapLauncher {
	t.Helper()
	profile, err := setupcontract.Resolve("development")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := fullSetupBootstrapEntries(
		filepath.Join(home, ".vrooli"), target, profile.BootstrapTools,
		hosttools.Manifests, map[string]bool{},
	)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func writeBootstrapEntryFixtures(t *testing.T, home string, target publicbundle.Target) map[string]fullSetupBootstrapLauncher {
	t.Helper()
	privateFixtureDir(t, filepath.Join(home, ".vrooli"))
	if err := os.MkdirAll(filepath.Join(home, ".vrooli", "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	entries := bootstrapEntryFixtures(t, home, target)
	for _, entry := range entries {
		if entry.Launcher {
			writeFixtureFile(t, entry.Payload, []byte("payload fixture, never run"), 0o700)
			writeFixtureFile(t, entry.Path, entry.Bytes, 0o700)
		} else {
			writeFixtureFile(t, entry.Path, []byte("pinned file fixture, never run"), 0o700)
		}
	}
	return entries
}

func recordBootstrapReceipts(t *testing.T, home string, entries map[string]fullSetupBootstrapLauncher, tools ...string) {
	t.Helper()
	want := make(map[string]bool, len(tools))
	for _, tool := range tools {
		want[tool] = true
	}
	var record []cliinstall.InstallEntry
	for _, entry := range entries {
		if !want[entry.Tool] {
			continue
		}
		record = append(record, cliinstall.InstallEntry{
			Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryBinary,
			Path: entry.Path, Prefix: filepath.Dir(entry.Path),
		})
		if entry.Launcher {
			record = append(record, cliinstall.InstallEntry{
				Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryDirectory,
				Path: entry.OptDir, Prefix: entry.OptDir,
			})
		}
	}
	if err := cliinstall.RecordToolArtifacts(home, record...); err != nil {
		t.Fatal(err)
	}
}

func removeBootstrapEntry(t *testing.T, entries map[string]fullSetupBootstrapLauncher, tool string) {
	t.Helper()
	for name, entry := range entries {
		if entry.Tool == tool {
			if err := os.Remove(entry.Path); err != nil {
				t.Fatal(err)
			}
			delete(entries, name)
			return
		}
	}
	t.Fatalf("missing bootstrap fixture tool %s", tool)
}

func bootstrapPrepared(home string, target publicbundle.Target) *preparedFullSetup {
	profile, _ := setupcontract.Resolve("development")
	return &preparedFullSetup{
		home: home, installDir: publicbundle.RuntimeBinDir(home),
		target: target, profile: profile, manifest: Manifest{},
	}
}

func bootstrapDirEntries(t *testing.T, home string) []os.DirEntry {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(home, ".vrooli", "bin"))
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func keepReviewer(calls *[]string, action string) fullSetupAccountToolReviewer {
	return func(_ context.Context, _ string, name string) (string, string, error) {
		*calls = append(*calls, name)
		return name, action, nil
	}
}

func TestFullSetupBootstrapLegacyPairFallbackRequiresNoNewReceipt(t *testing.T) {
	home := t.TempDir()
	target := currentBootstrapTarget()
	entries := writeBootstrapEntryFixtures(t, home, target)
	removeBootstrapEntry(t, entries, "pnpm")
	calls := []string{}
	ok, detail := fullSetupAcceptPreexistingBootstrapLaunchersReview(
		context.Background(), bootstrapPrepared(home, target), bootstrapDirEntries(t, home),
		func(context.Context, string, string) (string, string, error) {
			t.Fatal("legacy exact pair called the new account tool owner")
			return "", "", nil
		},
	)
	if !ok || detail != "" || len(calls) != 0 {
		t.Fatalf("legacy exact pair refused: %q", detail)
	}

	freshHome := t.TempDir()
	freshEntries := writeBootstrapEntryFixtures(t, freshHome, target)
	removeBootstrapEntry(t, freshEntries, "pnpm")
	recordBootstrapReceipts(t, freshHome, freshEntries, "go", "node")
	if ok, _ := fullSetupAcceptPreexistingBootstrapLaunchersReview(
		context.Background(), bootstrapPrepared(freshHome, target), bootstrapDirEntries(t, freshHome),
		keepReviewer(&calls, "blocked"),
	); ok {
		t.Fatal("fresh exact pair bypassed the new owner check")
	}
	if ok, detail := fullSetupAcceptPreexistingBootstrapLaunchersReview(
		context.Background(), bootstrapPrepared(freshHome, target), bootstrapDirEntries(t, freshHome),
		keepReviewer(&calls, "keep"),
	); !ok || detail != "" {
		t.Fatalf("fresh owned exact pair refused: %q", detail)
	}
}

func TestFullSetupBootstrapOwnedSubsetsRequireOwnerKeep(t *testing.T) {
	target := currentBootstrapTarget()
	home := t.TempDir()
	entries := writeBootstrapEntryFixtures(t, home, target)
	removeBootstrapEntry(t, entries, "node")
	removeBootstrapEntry(t, entries, "pnpm")
	recordBootstrapReceipts(t, home, entries, "go")
	calls := []string{}
	ok, detail := fullSetupAcceptPreexistingBootstrapLaunchersReview(
		context.Background(), bootstrapPrepared(home, target), bootstrapDirEntries(t, home),
		keepReviewer(&calls, "keep"),
	)
	if !ok || detail != "" || len(calls) != 1 || calls[0] != "go" {
		t.Fatalf("owned subset refused: ok=%v detail=%q calls=%v", ok, detail, calls)
	}

	for name, review := range map[string]fullSetupAccountToolReviewer{
		"blocked": keepReviewer(&calls, "blocked"),
		"install": keepReviewer(&calls, "install"),
		"wrong tool": func(context.Context, string, string) (string, string, error) {
			return "node", "keep", nil
		},
		"error": func(context.Context, string, string) (string, string, error) {
			return "", "", errors.New("inspection failed")
		},
	} {
		t.Run(name, func(t *testing.T) {
			if ok, _ := fullSetupAcceptPreexistingBootstrapLaunchersReview(
				context.Background(), bootstrapPrepared(home, target), bootstrapDirEntries(t, home), review,
			); ok {
				t.Fatal("subset accepted without owner keep")
			}
		})
	}

	missingLauncherHome := t.TempDir()
	missingEntries := writeBootstrapEntryFixtures(t, missingLauncherHome, target)
	removeBootstrapEntry(t, missingEntries, "pnpm")
	recordBootstrapReceipts(t, missingLauncherHome, missingEntries, "go", "node")
	removeBootstrapEntry(t, missingEntries, "node")
	if ok, _ := fullSetupAcceptPreexistingBootstrapLaunchersReview(
		context.Background(), bootstrapPrepared(missingLauncherHome, target), bootstrapDirEntries(t, missingLauncherHome),
		func(_ context.Context, _ string, name string) (string, string, error) {
			if name == "node" {
				return name, "blocked", nil
			}
			return name, "keep", nil
		},
	); ok {
		t.Fatal("owned tool with missing launcher accepted")
	}

	noReceiptHome := t.TempDir()
	noEntries := writeBootstrapEntryFixtures(t, noReceiptHome, target)
	removeBootstrapEntry(t, noEntries, "node")
	removeBootstrapEntry(t, noEntries, "pnpm")
	calls = nil
	if ok, _ := fullSetupAcceptPreexistingBootstrapLaunchersReview(
		context.Background(), bootstrapPrepared(noReceiptHome, target), bootstrapDirEntries(t, noReceiptHome),
		keepReviewer(&calls, "blocked"),
	); ok {
		t.Fatal("unowned subset accepted through blocked owner review")
	}
	calls = nil
	if ok, _ := fullSetupAcceptPreexistingBootstrapLaunchersReview(
		context.Background(), bootstrapPrepared(noReceiptHome, target), bootstrapDirEntries(t, noReceiptHome),
		keepReviewer(&calls, "keep"),
	); !ok || len(calls) != 1 || calls[0] != "go" {
		t.Fatalf("owner-proven subset refused: ok=%v calls=%v", ok, calls)
	}
}

func TestFullSetupBootstrapStandalonePinnedFileRequiresOwnerKeep(t *testing.T) {
	target := currentBootstrapTarget()
	home := t.TempDir()
	entries := writeBootstrapEntryFixtures(t, home, target)
	removeBootstrapEntry(t, entries, "go")
	removeBootstrapEntry(t, entries, "node")
	recordBootstrapReceipts(t, home, entries, "pnpm")
	calls := []string{}
	ok, detail := fullSetupAcceptPreexistingBootstrapLaunchersReview(
		context.Background(), bootstrapPrepared(home, target), bootstrapDirEntries(t, home),
		keepReviewer(&calls, "keep"),
	)
	if !ok || detail != "" || len(calls) != 1 || calls[0] != "pnpm" {
		t.Fatalf("owned pinned file refused: ok=%v detail=%q calls=%v", ok, detail, calls)
	}
	for name, review := range map[string]fullSetupAccountToolReviewer{
		"blocked": keepReviewer(&calls, "blocked"),
		"wrong tool": func(context.Context, string, string) (string, string, error) {
			return "go", "keep", nil
		},
		"error": func(context.Context, string, string) (string, string, error) {
			return "", "", errors.New("inspection failed")
		},
	} {
		t.Run(name, func(t *testing.T) {
			if ok, _ := fullSetupAcceptPreexistingBootstrapLaunchersReview(
				context.Background(), bootstrapPrepared(home, target), bootstrapDirEntries(t, home), review,
			); ok {
				t.Fatal("pinned file accepted without owner keep")
			}
		})
	}
	pinned := entries["pnpm"]
	outside := filepath.Join(t.TempDir(), "pnpm")
	writeFixtureFile(t, outside, []byte("pinned file fixture, never run"), 0o700)
	if err := os.Remove(pinned.Path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, pinned.Path); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if ok, _ := fullSetupAcceptPreexistingBootstrapLaunchersReview(
		context.Background(), bootstrapPrepared(home, target), bootstrapDirEntries(t, home),
		keepReviewer(&calls, "keep"),
	); ok {
		t.Fatal("symlinked pinned file accepted")
	}
}

func TestFullSetupBootstrapOwnedSubsetRejectsUnrelatedTamperAndRedirection(t *testing.T) {
	target := currentBootstrapTarget()
	home := t.TempDir()
	entries := writeBootstrapEntryFixtures(t, home, target)
	removeBootstrapEntry(t, entries, "node")
	recordBootstrapReceipts(t, home, entries, "go", "pnpm")
	calls := []string{}
	check := func(t *testing.T) bool {
		t.Helper()
		return func() bool {
			ok, _ := fullSetupAcceptPreexistingBootstrapLaunchersReview(
				context.Background(), bootstrapPrepared(home, target), bootstrapDirEntries(t, home),
				keepReviewer(&calls, "keep"),
			)
			return ok
		}()
	}
	if !check(t) {
		t.Fatal("owned go+pnpm subset refused")
	}
	writeFixtureFile(t, filepath.Join(home, ".vrooli", "bin", "foreign"), []byte("foreign"), 0o700)
	if check(t) {
		t.Fatal("unrelated bin entry accepted")
	}
	if err := os.Remove(filepath.Join(home, ".vrooli", "bin", "foreign")); err != nil {
		t.Fatal(err)
	}
	goEntry := entries["go"]
	if !goEntry.Launcher {
		t.Fatal("go fixture is not a launcher")
	}
	writeFixtureFile(t, goEntry.Path, append(append([]byte(nil), goEntry.Bytes...), []byte("changed\n")...), 0o700)
	if check(t) {
		t.Fatal("tampered owned launcher accepted")
	}
	writeFixtureFile(t, goEntry.Path, goEntry.Bytes, 0o700)
	if err := os.Remove(goEntry.Payload); err != nil {
		t.Fatal(err)
	}
	if check(t) {
		t.Fatal("owned launcher with missing payload accepted")
	}
	custom := bootstrapPrepared(home, target)
	custom.installDir = filepath.Join(home, "custom-bin")
	if ok, _ := fullSetupAcceptPreexistingBootstrapLaunchersReview(
		context.Background(), custom, bootstrapDirEntries(t, home), keepReviewer(&calls, "keep"),
	); ok {
		t.Fatal("custom installation location accepted")
	}
}

func TestFullSetupBootstrapWindowsNamesAndShellBytes(t *testing.T) {
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	home := t.TempDir()
	entries := writeBootstrapEntryFixtures(t, home, target)
	for _, name := range []string{"go.bat", "node.bat", "pnpm.exe"} {
		if _, ok := entries[name]; !ok {
			t.Fatalf("Windows bootstrap entries = %+v, missing %s", entries, name)
		}
	}
	removeBootstrapEntry(t, entries, "node")
	recordBootstrapReceipts(t, home, entries, "go", "pnpm")
	calls := []string{}
	if ok, detail := fullSetupAcceptPreexistingBootstrapLaunchersReview(
		context.Background(), bootstrapPrepared(home, target), bootstrapDirEntries(t, home),
		keepReviewer(&calls, "keep"),
	); !ok || detail != "" || len(calls) != 2 {
		t.Fatalf("Windows owned subset refused: ok=%v detail=%q calls=%v", ok, detail, calls)
	}
	goEntry := entries["go.bat"]
	writeFixtureFile(t, goEntry.Path, []byte("#!/bin/sh\n"), 0o700)
	if ok, _ := fullSetupAcceptPreexistingBootstrapLaunchersReview(
		context.Background(), bootstrapPrepared(home, target), bootstrapDirEntries(t, home),
		keepReviewer(&calls, "keep"),
	); ok {
		t.Fatal("Unix shell bytes accepted for Windows launcher")
	}
	writeFixtureFile(t, goEntry.Path, goEntry.Bytes, 0o700)
	if err := os.Rename(entries["pnpm.exe"].Path, filepath.Join(home, ".vrooli", "bin", "pnpm.bat")); err != nil {
		t.Fatal(err)
	}
	if ok, _ := fullSetupAcceptPreexistingBootstrapLaunchersReview(
		context.Background(), bootstrapPrepared(home, target), bootstrapDirEntries(t, home),
		keepReviewer(&calls, "keep"),
	); ok {
		t.Fatal("wrong Windows command suffix accepted")
	}
}

func TestFullSetupBootstrapRefusesRedirectedBinAndInspectionErrors(t *testing.T) {
	target := currentBootstrapTarget()
	home := t.TempDir()
	entries := writeBootstrapEntryFixtures(t, home, target)
	removeBootstrapEntry(t, entries, "node")
	recordBootstrapReceipts(t, home, entries, "go")
	recordPath, err := cliinstall.InstallRecordPath(home)
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, recordPath, []byte("{not json"), 0o600)
	calls := []string{}
	if ok, _ := fullSetupAcceptPreexistingBootstrapLaunchersReview(
		context.Background(), bootstrapPrepared(home, target), bootstrapDirEntries(t, home),
		keepReviewer(&calls, "keep"),
	); ok {
		t.Fatal("corrupt ownership inspection accepted")
	}

	linkHome := t.TempDir()
	writeBootstrapEntryFixtures(t, linkHome, target)
	binDir := filepath.Join(linkHome, ".vrooli", "bin")
	redirected := filepath.Join(t.TempDir(), "redirected-bin")
	if err := os.Rename(binDir, redirected); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(redirected, binDir); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if ok, _ := fullSetupAcceptPreexistingBootstrapLaunchersReview(
		context.Background(), bootstrapPrepared(linkHome, target), bootstrapDirEntries(t, linkHome),
		keepReviewer(&calls, "keep"),
	); ok {
		t.Fatal("redirected default bin accepted")
	}
}
