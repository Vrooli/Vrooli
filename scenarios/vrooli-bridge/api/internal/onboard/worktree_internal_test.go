package onboard

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDigestFiles_DeterministicAndContentSensitive(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "alpha")
	writeFile(t, dir, "sub/b.txt", "beta")
	files := []string{"a.txt", "sub/b.txt"}

	d1, err := digestFiles(dir, files)
	if err != nil {
		t.Fatalf("digestFiles: %v", err)
	}
	// Order of the file list must not change the digest (we sort/normalise upstream,
	// but the digest itself absorbs entries in the given order — pass sorted).
	d2, err := digestFiles(dir, files)
	if err != nil {
		t.Fatalf("digestFiles: %v", err)
	}
	if d1 != d2 {
		t.Fatalf("digest not deterministic: %s vs %s", d1, d2)
	}

	// A content change must change the digest.
	writeFile(t, dir, "a.txt", "ALPHA-changed")
	d3, err := digestFiles(dir, files)
	if err != nil {
		t.Fatalf("digestFiles: %v", err)
	}
	if d3 == d1 {
		t.Fatalf("digest unchanged after content edit (%s)", d3)
	}
}

// The monorepo tracks symlinks — including symlinks to DIRECTORIES (e.g.
// scenario-local packages/iframe-bridge → ../../../packages/iframe-bridge).
// digestFiles must hash the link itself, exactly as writeTarStream ships it,
// never open through it (os.Open on a symlink-to-dir returns EISDIR).
func TestDigestFiles_HashesSymlinksWithoutFollowing(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "real/inner.txt", "content")
	writeFile(t, dir, "plain.txt", "plain")
	if err := os.Symlink("real", filepath.Join(dir, "dirlink")); err != nil {
		t.Fatalf("symlink dir: %v", err)
	}
	if err := os.Symlink("plain.txt", filepath.Join(dir, "filelink")); err != nil {
		t.Fatalf("symlink file: %v", err)
	}
	files := []string{"dirlink", "filelink", "plain.txt", "real/inner.txt"}

	d1, err := digestFiles(dir, files)
	if err != nil {
		t.Fatalf("digestFiles with symlinks: %v", err)
	}

	// A symlink digests its TARGET STRING (what tar ships), not the content
	// behind it: retargeting the link must change the digest even though the
	// reachable content is identical.
	if err := os.Remove(filepath.Join(dir, "filelink")); err != nil {
		t.Fatalf("remove filelink: %v", err)
	}
	if err := os.Symlink("./plain.txt", filepath.Join(dir, "filelink")); err != nil {
		t.Fatalf("retarget filelink: %v", err)
	}
	d2, err := digestFiles(dir, files)
	if err != nil {
		t.Fatalf("digestFiles after retarget: %v", err)
	}
	if d2 == d1 {
		t.Fatalf("digest unchanged after symlink retarget (%s)", d2)
	}

	// And a symlink must not collide with a regular file at the same path whose
	// content spells out the link encoding (the symlink hash is domain-separated
	// by construction, and this pins that property).
	linkRoot, fileRoot := t.TempDir(), t.TempDir()
	if err := os.Symlink("plain.txt", filepath.Join(linkRoot, "x")); err != nil {
		t.Fatalf("symlink x: %v", err)
	}
	writeFile(t, fileRoot, "x", "symlink\x00plain.txt")
	dLink, err := digestFiles(linkRoot, []string{"x"})
	if err != nil {
		t.Fatalf("digestFiles link root: %v", err)
	}
	dFile, err := digestFiles(fileRoot, []string{"x"})
	if err != nil {
		t.Fatalf("digestFiles file root: %v", err)
	}
	if dLink == dFile {
		t.Fatalf("symlink digest collides with same-encoding regular file")
	}
}

func TestTreeCommands_DefaultAndExplicitDestination(t *testing.T) {
	def := buildTreeProbeCommand("", "linux")
	if !strings.Contains(def, `$HOME/vrooli`) {
		t.Fatalf("default ship command should resolve $HOME/vrooli: %s", def)
	}
	if !strings.Contains(def, syncDestMarker) {
		t.Fatalf("probe must report the destination: %s", def)
	}
	explicit := buildTreeExtractCommand("/opt/checkout dir", "linux")
	if !strings.Contains(explicit, `'/opt/checkout dir'`) {
		t.Fatalf("explicit dest with a space must be shell-quoted: %s", explicit)
	}
}

func TestBuildBootstrapArgs_CarriesCapabilitiesAndNoLimit(t *testing.T) {
	for _, capabilities := range [][]string{nil, {"scenario screenshot", "scenario test*"}} {
		args := strings.Join(buildBootstrapArgs(StartInput{ControlPlaneURL: "http://control-plane", TargetRevision: "revision", Capabilities: capabilities}, "", "", RemoteArtifacts{}), " ")
		if strings.Contains(args, "--capabilities scenario screenshot,scenario test*") != (capabilities != nil) || strings.Contains(args, "presence-only") || strings.Contains(args, "limit") {
			t.Fatalf("args for %v: %s", capabilities, args)
		}
	}
}

func TestBuildBootstrapArgsPinsRunnerRootToWorkingTreeDestination(t *testing.T) {
	args := buildBootstrapArgs(StartInput{
		ControlPlaneURL: "http://control-plane",
		TargetRevision:  "revision",
	}, "/Users/runner/vrooli", "digest", RemoteArtifacts{})

	requireBootstrapArgPair(t, args, "--source-dir", "/Users/runner/vrooli")
	requireBootstrapArgPair(t, args, "--work-dir", "/Users/runner/vrooli")
}

func TestBuildBootstrapArgsPinsRunnerRootToExplicitCheckout(t *testing.T) {
	args := buildBootstrapArgs(StartInput{
		ControlPlaneURL: "http://control-plane",
		TargetRevision:  "revision",
		CheckoutDir:     "/opt/vrooli checkout",
	}, "", "", RemoteArtifacts{})

	requireBootstrapArgPair(t, args, "--checkout-dir", "/opt/vrooli checkout")
	requireBootstrapArgPair(t, args, "--work-dir", "/opt/vrooli checkout")
}

func requireBootstrapArgPair(t *testing.T, args []string, flag, value string) {
	t.Helper()
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && args[i+1] == value {
			return
		}
	}
	t.Fatalf("bootstrap args missing %s %q: %#v", flag, value, args)
}

func TestBuildBootstrapArgs_ForwardsProvisioningServiceUser(t *testing.T) {
	args := buildBootstrapArgs(StartInput{
		ControlPlaneURL:      "http://control-plane",
		TargetRevision:       "revision",
		ProvisionServiceUser: "root",
	}, "", "", RemoteArtifacts{})
	joined := strings.Join(args, "\x00")
	if !strings.Contains(joined, "--provision-service-user\x00root") {
		t.Fatalf("provisioning service user was not forwarded: %#v", args)
	}
	if !strings.Contains(joined, "--ignore-config") {
		t.Fatalf("control-plane onboarding must not inherit stale node join intent: %#v", args)
	}
}

func TestWriteTarStream_PreservesNamesWithSpaces(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "plain.txt", "one")
	writeFile(t, dir, "a dir/with space.txt", "two")

	var buf bytes.Buffer
	if _, err := writeTarStream(&buf, dir, []string{"plain.txt", "a dir/with space.txt"}); err != nil {
		t.Fatalf("writeTarStream: %v", err)
	}

	got := map[string]string{}
	tr := tar.NewReader(&buf)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("tar read: %v", err)
		}
		b, _ := io.ReadAll(tr)
		got[hdr.Name] = string(b)
	}
	if got["plain.txt"] != "one" || got["a dir/with space.txt"] != "two" {
		t.Fatalf("tar did not preserve names/content with spaces: %#v", got)
	}
}

func TestWriteArtifactTarStream_UsesBasenamesAndModes(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "vrooli-bridge")
	fingerprint := filepath.Join(dir, "vrooli-bridge.fp")
	writeFile(t, dir, "vrooli-bridge", "binary")
	writeFile(t, dir, "vrooli-bridge.fp", "snapshot\n")
	if err := os.Chmod(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := writeArtifactTarStream(&buf, []string{bin, fingerprint}); err != nil {
		t.Fatalf("writeArtifactTarStream: %v", err)
	}
	tr := tar.NewReader(&buf)
	hdr, err := tr.Next()
	if err != nil {
		t.Fatal(err)
	}
	if hdr.Name != "vrooli-bridge" || hdr.Mode&0o111 == 0 {
		t.Fatalf("binary entry was not executable basename: %+v", hdr)
	}
	if _, err := io.ReadAll(tr); err != nil {
		t.Fatal(err)
	}
	hdr, err = tr.Next()
	if err != nil {
		t.Fatal(err)
	}
	if hdr.Name != "vrooli-bridge.fp" || hdr.Mode&0o111 != 0 {
		t.Fatalf("sidecar entry had unexpected metadata: %+v", hdr)
	}
}

func TestGitWorkingTreeSource_Snapshot_UsesGitEnumeration(t *testing.T) {
	// Drive the source with a fake git so the enumeration + digest run without a
	// real repo: HEAD, toplevel, and an ls-files -z NUL list.
	dir := t.TempDir()
	writeFile(t, dir, "tracked.txt", "x")
	writeFile(t, dir, "untracked.txt", "y")
	contract, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", ".vrooli", "repo-contract.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, ".vrooli/repo-contract.json", string(contract))
	writeFile(t, dir, "scenarios/new-app/main.go", "z")

	src := &gitWorkingTreeSource{
		repoDir: dir,
		copies:  checkoutCopies{dir: t.TempDir()},
		run: func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
			switch {
			case len(args) >= 2 && args[0] == "rev-parse" && args[1] == "--show-toplevel":
				return []byte(dir + "\n"), nil
			case len(args) >= 2 && args[0] == "rev-parse" && args[1] == "HEAD":
				return []byte("deadbeefcafe\n"), nil
			case args[0] == "ls-files" && slices.Contains(args, "-c"):
				return []byte("deleted-here.txt\x00tracked.txt\x00"), nil
			case args[0] == "ls-files":
				return []byte("untracked.txt\x00scenarios/new-app/main.go\x00"), nil
			default:
				return nil, nil
			}
		},
	}
	snap, _, err := src.Snapshot(context.Background(), nil)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if snap.BaseHEAD != "deadbeefcafe" {
		t.Fatalf("BaseHEAD = %q", snap.BaseHEAD)
	}
	if want := []string{".vrooli/repo-contract.json", "scenarios/new-app/main.go", "tracked.txt"}; !slices.Equal(snap.Files, want) {
		t.Fatalf("Files = %#v", snap.Files)
	}
	if snap.Digest == "" {
		t.Fatalf("Digest empty")
	}
}

func TestValidateWorkingTreeSourceClosureAcceptsOfflineProtoInputs(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, ".vrooli/repo-contract.json", "{}\n")
	writeFile(t, root, "packages/proto/buf.yaml", "modules:\n  - path: schemas\n")
	writeFile(t, root, "packages/proto/vendor/googleapis/google/api/annotations.proto", "syntax = \"proto3\";\n")
	writeFile(t, root, "packages/proto/vendor/protovalidate/buf/validate/validate.proto", "syntax = \"proto3\";\n")
	files := []string{
		".vrooli/repo-contract.json",
		"packages/proto/buf.yaml",
		"packages/proto/vendor/googleapis/google/api/annotations.proto",
		"packages/proto/vendor/protovalidate/buf/validate/validate.proto",
	}
	if err := validateWorkingTreeSourceClosure(root, files); err != nil {
		t.Fatalf("validateWorkingTreeSourceClosure: %v", err)
	}
}

func TestValidateWorkingTreeSourceClosureRejectsOmittedOfflineProtoInput(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, ".vrooli/repo-contract.json", "{}\n")
	writeFile(t, root, "packages/proto/buf.yaml", "modules:\n  - path: schemas\n")
	writeFile(t, root, "packages/proto/vendor/googleapis/google/api/annotations.proto", "syntax = \"proto3\";\n")
	writeFile(t, root, "packages/proto/vendor/protovalidate/buf/validate/validate.proto", "syntax = \"proto3\";\n")
	err := validateWorkingTreeSourceClosure(root, []string{
		".vrooli/repo-contract.json",
		"packages/proto/buf.yaml",
		"packages/proto/vendor/googleapis/google/api/annotations.proto",
	})
	if err == nil || !strings.Contains(err.Error(), "vendor/protovalidate/buf/validate/validate.proto") {
		t.Fatalf("error = %v, want omitted protovalidate input", err)
	}
}

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBuildBootstrapArgs_DesktopOptIn(t *testing.T) {
	for _, enable := range []bool{true, false} {
		args := buildBootstrapArgs(StartInput{DesktopCompanion: enable, SkipSetup: true}, "", "", RemoteArtifacts{})
		words := " " + strings.Join(args, " ") + " "
		if strings.Contains(words, " --desktop-companion ") != enable {
			t.Fatalf("unexpected enrollment scope %v", args)
		}
	}
}

func TestDesktopBootstrapFailureRetainsStartupCause(t *testing.T) {
	for _, message := range []string{"vrooli: pending root CLI bundle recovery failed", "vrooli: source receipt unavailable"} {
		if reason, _ := failureForExit(2, message); reason != FailureBootstrap {
			t.Errorf("startup classified as %s", reason)
		}
	}
}

func TestASourceListWithoutAPackagesGeneratorIsRefused(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, ".vrooli/repo-contract.json", "{}\n")
	writeFile(t, root, "packages/one/.vrooli/package.json", `{"package":{"lifecycle":{"generate":[{"run":["node","bin/make.mjs","generate"]}]}}}`)
	writeFile(t, root, "packages/one/bin/make.mjs", "")
	files := []string{".vrooli/repo-contract.json", "packages/one/.vrooli/package.json"}
	if err := validateWorkingTreeSourceClosure(root, files); err == nil || !strings.Contains(err.Error(), "packages/one/bin/make.mjs") {
		t.Fatalf("err = %v, want the generator named", err)
	}
	if err := validateWorkingTreeSourceClosure(root, append(files, "packages/one/bin/make.mjs")); err != nil {
		t.Fatal(err)
	}
}

func TestWorkingTreeRequiresTheGeneratorVendorSources(t *testing.T) {
	root := t.TempDir()
	const vendor = "packages/proto/vendor/"
	const module = "github.com/vrooli/example"
	const index = vendor + "modules.txt"
	keys := map[string]struct{}{index: {}}
	writeFile(t, root, index, "# example v0.0.0\n## explicit\n"+module+"\n")
	if err := validateProtoVendor(root, keys); err == nil || !strings.Contains(err.Error(), module) {
		t.Fatalf("absent local module must stop a shipment: %v", err)
	}
	const source = vendor + module + "/source.go"
	writeFile(t, root, source, "package example")
	if err := validateProtoVendor(root, keys); err == nil || !strings.Contains(err.Error(), source) {
		t.Fatalf("ignored module source must stop a shipment: %v", err)
	}
	keys[source] = struct{}{}
	writeFile(t, root, vendor+module+"/coverage.out", "")
	if err := validateProtoVendor(root, keys); err != nil {
		t.Fatal(err)
	}
	delete(keys, index)
	if err := validateProtoVendor(root, keys); err == nil || !strings.Contains(err.Error(), index) {
		t.Fatalf("ignored module list must stop a shipment: %v", err)
	}
}
