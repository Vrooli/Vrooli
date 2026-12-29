package installation

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func TestJoinReleaseOnlyOffersThisInstalledSource(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := filepath.Join(home, "installed")
	t.Setenv("VROOLI_ROOT", root)
	// A generic shell override must never select what another computer downloads.
	t.Setenv("VROOLI_VERSION", "v9.9.9")
	if got := JoinRelease(); got != "" {
		t.Fatalf("offered %q without a receipt", got)
	}
	path := repocontract.ReleaseReceiptPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(raw []byte) {
		t.Helper()
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write([]byte("{"))
	if got := JoinRelease(); got != "" {
		t.Fatalf("offered %q from an unreadable receipt", got)
	}
	release := repocontract.ReleaseReceipt{
		SchemaVersion: repocontract.ReleaseReceiptSchemaVersion, Channel: repocontract.ChannelRelease, Version: "v1.2.3",
		Revision: strings.Repeat("a", 40), SourceDigest: strings.Repeat("b", 64), SourceRoot: root, RunsFrom: root,
	}
	for name, change := range map[string]func(*repocontract.ReleaseReceipt){
		"installed":         nil,
		"different runtime": func(r *repocontract.ReleaseReceipt) { r.RunsFrom = home },
		"another tree":      func(r *repocontract.ReleaseReceipt) { r.SourceRoot = home },
		"edge":              func(r *repocontract.ReleaseReceipt) { r.Channel = repocontract.ChannelEdge },
		"mutable":           func(r *repocontract.ReleaseReceipt) { r.Version = "latest" },
		"wrong version":     func(r *repocontract.ReleaseReceipt) { r.Version = "v1.2" },
		"dirty":             func(r *repocontract.ReleaseReceipt) { r.Dirty = true },
		"command only":      func(r *repocontract.ReleaseReceipt) { r.CLIOnly = true },
		"no digest":         func(r *repocontract.ReleaseReceipt) { r.SourceDigest = "" },
		"no revision":       func(r *repocontract.ReleaseReceipt) { r.Revision = "" },
	} {
		t.Run(name, func(t *testing.T) {
			receipt, want := release, ""
			if change == nil {
				want = release.Version
			} else {
				change(&receipt)
			}
			data, err := json.Marshal(receipt)
			if err != nil {
				t.Fatal(err)
			}
			write(data)
			if got := JoinRelease(); got != want {
				t.Fatalf("offered %q, want %q", got, want)
			}
		})
	}
}

func TestJoinReleaseUsesVerifiedManagedRuntimeAndFailsClosed(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_ROOT", "")
	path := repocontract.ReleaseReceiptPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	receipt := repocontract.ReleaseReceipt{
		SchemaVersion: repocontract.ReleaseReceiptSchemaVersion, Channel: repocontract.ChannelRelease,
		Version: "v1.2.3", Revision: strings.Repeat("a", 40), SetupProfile: "minimal",
		InstallDir:  filepath.Join(home, ".vrooli", "managed", strings.Repeat("b", 64)),
		BinaryPath:  filepath.Join(home, ".vrooli", "managed", strings.Repeat("b", 64), "vrooli.exe"),
		RunsFrom:    filepath.Join(home, ".vrooli", "managed", strings.Repeat("b", 64)),
		DataOutside: true,
		Runtime: &repocontract.InstalledRuntime{
			ManifestSHA256: strings.Repeat("b", 64), Binding: strings.Repeat("c", 64),
			OS: "windows", Arch: "amd64",
		},
	}
	data, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	old := verifyManagedRuntime
	t.Cleanup(func() { verifyManagedRuntime = old })
	verifyManagedRuntime = func(context.Context, string) (releaseinstall.RuntimeIdentity, bool, error) {
		return releaseinstall.RuntimeIdentity{Receipt: releaseinstall.Receipt(receipt), AgentSHA256: strings.Repeat("d", 64)}, true, nil
	}
	if got := JoinRelease(); got != "v1.2.3" {
		t.Fatalf("verified managed release = %q, want v1.2.3", got)
	}
	verifyManagedRuntime = func(context.Context, string) (releaseinstall.RuntimeIdentity, bool, error) {
		return releaseinstall.RuntimeIdentity{}, true, errors.New("damaged bytes")
	}
	if got := JoinRelease(); got != "" {
		t.Fatalf("damaged managed release offered %q", got)
	}
	verifyManagedRuntime = func(context.Context, string) (releaseinstall.RuntimeIdentity, bool, error) {
		edited := receipt
		edited.SetupProfile = "production"
		return releaseinstall.RuntimeIdentity{Receipt: releaseinstall.Receipt(edited)}, true, nil
	}
	if got := JoinRelease(); got != "" {
		t.Fatalf("non-minimal managed release offered %q", got)
	}
}

func TestJoinReleaseAcceptsPackagedFullReleaseOutsideSourceTree(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	// Packaged Onboarding runs outside a source tree and has no VROOLI_ROOT.
	t.Setenv("VROOLI_ROOT", "")
	path := repocontract.ReleaseReceiptPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	sourceRoot := filepath.Join(home, ".vrooli", "src", strings.Repeat("b", 64), "Vrooli")
	installDir := filepath.Join(home, ".vrooli", "bin")
	release := repocontract.ReleaseReceipt{
		SchemaVersion: repocontract.ReleaseReceiptSchemaVersion, Channel: repocontract.ChannelRelease,
		Version: "v1.2.3", Revision: strings.Repeat("a", 40), SourceDigest: strings.Repeat("b", 64),
		InstallDir: installDir, BinaryPath: filepath.Join(installDir, "vrooli.exe"),
		SourceRoot: sourceRoot, RunsFrom: sourceRoot,
	}
	write := func(receipt repocontract.ReleaseReceipt) {
		t.Helper()
		data, err := json.Marshal(receipt)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(release)
	if got := JoinRelease(); got != "v1.2.3" {
		t.Fatalf("packaged full release offered %q, want v1.2.3", got)
	}
	resolved, ok, err := ResolveJoinRuntime(context.Background(), home)
	if err != nil || !ok || resolved.Release != "v1.2.3" || resolved.InstallDir != installDir || resolved.Managed || resolved.AgentSHA256 != "" {
		t.Fatalf("resolved full release = %+v, %v, %v", resolved, ok, err)
	}
	for name, change := range map[string]func(*repocontract.ReleaseReceipt){
		"missing source root": func(r *repocontract.ReleaseReceipt) { r.SourceRoot = "" },
		"relative source":     func(r *repocontract.ReleaseReceipt) { r.SourceRoot = "relative" },
		"different runtime":   func(r *repocontract.ReleaseReceipt) { r.RunsFrom = home },
		"wrong release":       func(r *repocontract.ReleaseReceipt) { r.Version = "latest" },
		"no source digest":    func(r *repocontract.ReleaseReceipt) { r.SourceDigest = "" },
		"binary elsewhere":    func(r *repocontract.ReleaseReceipt) { r.BinaryPath = filepath.Join(home, "other.exe") },
	} {
		t.Run(name, func(t *testing.T) {
			receipt := release
			change(&receipt)
			write(receipt)
			if got := JoinRelease(); got != "" {
				t.Fatalf("offered %q from %s", got, name)
			}
		})
	}
}

func TestResolveJoinRuntimeReturnsVerifiedManagedIdentityAndFailsClosed(t *testing.T) {
	home := t.TempDir()
	installDir := filepath.Join(home, ".vrooli", "managed", strings.Repeat("b", 64))
	receipt := repocontract.ReleaseReceipt{
		SchemaVersion: repocontract.ReleaseReceiptSchemaVersion, Channel: repocontract.ChannelRelease,
		Version: "v1.2.3", Revision: strings.Repeat("a", 40), SetupProfile: "minimal",
		BinaryPath: filepath.Join(installDir, "vrooli.exe"),
		RunsFrom:   installDir, DataOutside: true, InstallDir: installDir,
		Runtime: &repocontract.InstalledRuntime{
			ManifestSHA256: strings.Repeat("b", 64), Binding: strings.Repeat("c", 64), OS: "windows", Arch: "amd64",
		},
	}
	path := repocontract.ReleaseReceiptPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	old := verifyManagedRuntime
	t.Cleanup(func() { verifyManagedRuntime = old })
	sha := strings.Repeat("d", 64)
	verifyManagedRuntime = func(context.Context, string) (releaseinstall.RuntimeIdentity, bool, error) {
		return releaseinstall.RuntimeIdentity{Receipt: releaseinstall.Receipt(receipt), AgentSHA256: sha}, true, nil
	}
	resolved, ok, err := ResolveJoinRuntime(context.Background(), home)
	if err != nil || !ok || !resolved.Managed || resolved.Release != "v1.2.3" || resolved.InstallDir != installDir || resolved.AgentSHA256 != sha {
		t.Fatalf("resolved managed runtime = %+v, %v, %v", resolved, ok, err)
	}
	verifyManagedRuntime = func(context.Context, string) (releaseinstall.RuntimeIdentity, bool, error) {
		return releaseinstall.RuntimeIdentity{Receipt: releaseinstall.Receipt(receipt), AgentSHA256: sha}, true, errors.New("damaged bytes")
	}
	if _, ok, err := ResolveJoinRuntime(context.Background(), home); !ok || err == nil {
		t.Fatalf("damaged managed runtime = ok %v, err %v", ok, err)
	}
	verifyManagedRuntime = func(context.Context, string) (releaseinstall.RuntimeIdentity, bool, error) {
		return releaseinstall.RuntimeIdentity{Receipt: releaseinstall.Receipt(receipt)}, true, nil
	}
	if _, ok, err := ResolveJoinRuntime(context.Background(), home); !ok || err == nil {
		t.Fatalf("managed runtime without agent digest = ok %v, err %v", ok, err)
	}
}

func writeJoinPublicRelease(t *testing.T, home, version string) {
	t.Helper()
	dir := filepath.Join(home, ".vrooli", "bin")
	receipt := repocontract.ReleaseReceipt{
		SchemaVersion: repocontract.ReleaseReceiptSchemaVersion, Channel: repocontract.ChannelRelease,
		Version: version, Revision: strings.Repeat("a", 40), SourceDigest: strings.Repeat("b", 64),
		InstallDir: dir, BinaryPath: filepath.Join(dir, "vrooli.exe"),
		SourceRoot: filepath.Join(home, "src"), RunsFrom: filepath.Join(home, "src"),
	}
	data, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	path := repocontract.ReleaseReceiptPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestResolveJoinRuntimeUsesVerifiedFullSetupIdentityAndDeniesFallback(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_ROOT", "")
	writeJoinPublicRelease(t, home, "v1.2.3")
	target := publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
	_, _, agentName := publicbundle.Paths(target, false)
	installDir := filepath.Join(home, "custom-full-setup")
	agentPath := filepath.Join(installDir, agentName)
	sha := strings.Repeat("d", 64)
	identity := releaseinstall.FullSetupRuntimeIdentity{
		Version: "v1.2.3", Revision: strings.Repeat("a", 40), Channel: repocontract.ChannelRelease,
		Profile: "development", Target: target, InstallDir: installDir,
		AgentPath: agentPath, AgentSHA256: sha,
	}
	oldFull, oldTarget := verifyFullSetupRuntime, joinTarget
	t.Cleanup(func() { verifyFullSetupRuntime, joinTarget = oldFull, oldTarget })
	verifyFullSetupRuntime = func(context.Context, string) (releaseinstall.FullSetupRuntimeIdentity, bool, error) {
		return identity, true, nil
	}
	resolved, ok, err := ResolveJoinRuntime(context.Background(), home)
	if err != nil || !ok || resolved.Managed || resolved.Release != "v1.2.3" ||
		resolved.InstallDir != installDir || resolved.AgentPath != agentPath || resolved.AgentSHA256 != sha {
		t.Fatalf("resolved full setup = %+v, %v, %v", resolved, ok, err)
	}
	if got := JoinRelease(); got != "v1.2.3" {
		t.Fatalf("JoinRelease = %q, want v1.2.3", got)
	}
	// A damaged full setup proof is authoritative and must not fall back to the
	// otherwise-valid public release receipt.
	verifyFullSetupRuntime = func(context.Context, string) (releaseinstall.FullSetupRuntimeIdentity, bool, error) {
		return releaseinstall.FullSetupRuntimeIdentity{}, true, errors.New("tampered agent")
	}
	if _, ok, err := ResolveJoinRuntime(context.Background(), home); !ok || err == nil {
		t.Fatalf("damaged full setup = ok %v, err %v", ok, err)
	}
	if got := JoinRelease(); got != "" {
		t.Fatalf("damaged full setup fell back to public release %q", got)
	}
	// An identity whose agent path escapes its install directory is refused.
	verifyFullSetupRuntime = func(context.Context, string) (releaseinstall.FullSetupRuntimeIdentity, bool, error) {
		bad := identity
		bad.AgentPath = filepath.Join(home, agentName)
		return bad, true, nil
	}
	if _, ok, err := ResolveJoinRuntime(context.Background(), home); !ok || err == nil {
		t.Fatalf("misplaced full setup agent = ok %v, err %v", ok, err)
	}
	// Full setup proof is not performed on unsupported targets; the correct
	// existing public release receipt remains usable there.
	calls := 0
	verifyFullSetupRuntime = func(context.Context, string) (releaseinstall.FullSetupRuntimeIdentity, bool, error) {
		calls++
		return releaseinstall.FullSetupRuntimeIdentity{}, true, errors.New("must not be called")
	}
	joinTarget = func() publicbundle.Target { return publicbundle.Target{OS: "plan9", Arch: "mips"} }
	resolved, ok, err = ResolveJoinRuntime(context.Background(), home)
	if err != nil || !ok || resolved.Release != "v1.2.3" || resolved.Managed || resolved.AgentPath != "" || calls != 0 {
		t.Fatalf("unsupported target = %+v, %v, %v, calls=%d", resolved, ok, err, calls)
	}
}
