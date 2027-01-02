package candidateartifact

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"scenario-to-desktop-api/artifactcustody"
	"scenario-to-desktop-api/signing/types"
)

const testPublisher = "authenticode:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func testStore() *types.WindowsSigningConfig {
	return &types.WindowsSigningConfig{CertificateSource: "store", CertificateThumbprint: strings.Repeat("a", 40), SignAlgorithm: "sha256", TimestampServer: "https://timestamp.invalid"}
}

// This is a structural fixture, not a signed executable. Only an injected
// verifier accepts it. No test selects a real certificate or runs a signer.
func structuralPE(marker byte) []byte {
	var b bytes.Buffer
	b.WriteString("MZ")
	b.Write(make([]byte, 58))
	binary.Write(&b, binary.LittleEndian, uint32(128))
	b.Write(make([]byte, 64))
	b.WriteString("PE\x00\x00")
	optional := pe.OptionalHeader32{Magic: 0x10b, NumberOfRvaAndSizes: 16}
	optional.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_SECURITY] = pe.DataDirectory{VirtualAddress: 512, Size: 16}
	binary.Write(&b, binary.LittleEndian, pe.FileHeader{Machine: pe.IMAGE_FILE_MACHINE_I386, SizeOfOptionalHeader: uint16(binary.Size(optional))})
	binary.Write(&b, binary.LittleEndian, optional)
	b.Write(make([]byte, 512-b.Len()))
	b.Write([]byte{16, 0, 0, 0, 0, 2, 2, 0, marker, 0, 0, 0, 0, 0, 0, 0})
	return b.Bytes()
}

type windowsProject struct{ bundledFixture }

func (p windowsProject) Generate(_ context.Context, root, app, platform string) error {
	if platform != "windows-amd64" {
		return fmt.Errorf("unexpected platform %s", platform)
	}
	return writeProject(filepath.Join(root, "scenarios", app, "platforms", "electron"), map[string]string{
		"package.json":       fmt.Sprintf(`{"name":"%s-desktop","license":"TEST","version":"1.2.3","main":"dist/main.js","scripts":{"dist:win":"npm run build && electron-builder --win"},"build":{"appId":"com.vrooli.%s","nsis":{"license":"assets/license.txt"},"win":{"target":[{"target":"nsis","arch":["x64"]}]}}}`, app, app),
		"assets/license.txt": testLicenseNotice,
		"src/main.ts":        "export {}",
		"bundle/bundle.json": fmt.Sprintf(`{"app":{"scenario":%q,"version":"1.2.3"}}`, app),
	})
}

type windowsOwner struct {
	*fakeBuilder
	prepared, verified int
	alter              func(*artifactcustody.WindowsInventory, string) error
}

func (w *windowsOwner) CheckSigner(_ context.Context, _, signer string) error {
	w.checks++
	if signer != testPublisher {
		return errors.New("unexpected signer")
	}
	return nil
}
func (w *windowsOwner) PrepareWindows(_ context.Context, _, signer, dir string) error {
	w.prepared++
	return configureWindowsProject(dir, testStore(), signer)
}
func (w *windowsOwner) Build(_ context.Context, _, dir, target string) (string, error) {
	w.calls++
	pkg, err := readJSONMap(filepath.Join(dir, "package.json"))
	if err != nil {
		return "", err
	}
	build := pkg["build"].(map[string]any)
	win := build["win"].(map[string]any)
	selected := win["signtoolOptions"].(map[string]any)
	if w.prepared != 1 || target != "win-x64" || win["forceCodeSigning"] != true || win["signExecutable"] != true || win["publish"] != nil || build["publish"] != nil || selected["certificateSha1"] != strings.TrimPrefix(testPublisher, "authenticode:") {
		return "", errors.New("unexpected package or publisher configuration")
	}
	return filepath.Join(dir, "dist-electron", "Setup.exe"), writeProject(dir, map[string]string{"dist-electron/Setup.exe": string(structuralPE(1))})
}
func (w *windowsOwner) VerifyWindows(ctx context.Context, _, signer, path string) (*artifactcustody.WindowsInventory, error) {
	w.verified++
	if w.calls != 1 {
		return nil, errors.New("unexpected verification")
	}
	setup, err := verifiedBinary(ctx, path, "installer.exe", signer, func(context.Context, string) error { return nil })
	if err != nil {
		return nil, err
	}
	u := setup
	u.Name = "Uninstall App.exe"
	u.SHA256 = "sha256:" + strings.Repeat("4", 64)
	app := setup
	app.Name = "App.exe"
	app.SHA256 = "sha256:" + strings.Repeat("7", 64)
	inventory := &artifactcustody.WindowsInventory{Installer: setup, Uninstaller: u, Executable: app.Name, Payload: artifactcustody.WindowsPayload{app.Name: {Bytes: app.Bytes, SHA256: strings.TrimPrefix(app.SHA256, "sha256:")}}, Signed: []artifactcustody.WindowsBinary{app}}
	if w.alter != nil {
		return inventory, w.alter(inventory, path)
	}
	return inventory, nil
}

func windowsFixture(t *testing.T, app string) (*Service, *fakeSource, *windowsOwner, CandidateIntent, string) {
	t.Helper()
	base := "scenarios/" + app + "/"
	files := map[string]string{
		base + ".vrooli/service.json": fmt.Sprintf(`{"service":{"name":%q,"license":"TEST"}}`, app),
		base + "LICENSE":              testLicenseNotice,
		base + "ui/package.json":      "package", base + "ui/pnpm-lock.yaml": "lock", base + "ui/desktop/electron-lock.json": "locked"}
	s, source, _, b, intent, dir := candidateFixture(t, app, sourceArchive(t, files))
	f := windowsProject{bundledFixture{files: files}}
	s.WithBundledProject(f)
	s.ui = f
	builder := &windowsOwner{fakeBuilder: b}
	s.builder = builder
	intent.ProfileID = app + "-private"
	intent.ExpectedLinuxSignerRef = ""
	intent.ExpectedSignerRef = testPublisher
	intent.Targets = []TargetIdentity{{ID: "win-x64", Platform: "windows", OS: "windows", Architecture: "x64", Format: "nsis"}}
	intent.InstallationScopes = []string{"all-users", "current-user"}
	return s, source, builder, intent, dir
}

type changedPublisherInputs struct {
	windowsProject
	files map[string]string
}

func (p changedPublisherInputs) Generate(ctx context.Context, root, app, platform string) error {
	if err := p.windowsProject.Generate(ctx, root, app, platform); err != nil {
		return err
	}
	return writeProject(filepath.Join(root, "scenarios", app), p.files)
}

func TestPublisherInputsCannotChangeBeforeSigning(t *testing.T) {
	for name, changed := range map[string]map[string]string{
		"matching replacement notice": {
			"LICENSE":                               "replacement publisher text",
			"platforms/electron/assets/license.txt": "replacement publisher text",
		},
		"distribution": {".vrooli/monetization.json": `{"version":2,"bundle_key":"other","app_key":"other","requires_entitlement":false}`},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, owner, intent, _ := windowsFixture(t, "field-notes")
			s.project = changedPublisherInputs{windowsProject: s.project.(windowsProject), files: changed}
			_, err := s.Materialize(t.Context(), intent)
			if err == nil || !strings.Contains(err.Error(), "changed during desktop generation") || owner.prepared != 0 {
				t.Fatalf("substituted source inputs reached signing: %v, preparations %d", err, owner.prepared)
			}
		})
	}
}

func TestWindowsIntentMaterializesOneImmutablePublisherInventory(t *testing.T) {
	for _, app := range []string{"vrooli-onboarding", "field-notes"} {
		t.Run(app, func(t *testing.T) {
			s, src, owner, intent, dir := windowsFixture(t, app)
			result, err := s.Materialize(t.Context(), intent)
			if err != nil {
				t.Fatal(err)
			}
			artifact := result.Artifacts[0]
			inputs := result.SourceBuildIdentity.BuildInputs
			if artifact.SignerRef != testPublisher || artifact.Target != intent.Targets[0] || inputs["windows.signature_digest"] != artifact.SignatureDigest || !strings.HasPrefix(inputs["windows.inventory_sha256"], "sha256:") || inputs["windows.signed_binaries"] != "3" || inputs["delivery.installation_scopes"] != "all-users,current-user" || inputs["linux_signer_ref"] != "" {
				t.Fatal("incomplete Windows identity")
			}
			reopened, err := artifactcustody.New(dir)
			if err != nil {
				t.Fatal(err)
			}
			s.custody = reopened
			ref, err := reopened.LookupIntent(intent.CandidateIntentID, artifact.Target.ID)
			if err != nil || !ref.SignatureMatches() || ref.DetachedSignature != "" {
				t.Fatal("reopened custody", err)
			}
			ref.Prebuild.Windows.Signed[0].TimestampVerified = false
			if ref.SignatureMatches() {
				t.Fatal("changed publisher proof counted")
			}
			ref.Prebuild.InstallationScopes[0] = "another-scope"
			ref.Prebuild.SourceBuildIdentity.BuildInputs["windows.signed_binaries"] = "1"
			again, err := s.Materialize(t.Context(), intent)
			if err != nil || !reflect.DeepEqual(result, again) {
				t.Fatal("replay changed", err)
			}
			q := artifactcustody.QualificationIdentity{CandidateID: "candidate-" + strings.Repeat("b", 64), ArtifactManifestDigest: "artifact-manifest-" + strings.Repeat("d", 64), Target: artifact.Target.ID, Scenario: app, ProfileID: intent.ProfileID, CandidateCommit: intent.CandidateCommit, Channel: intent.Channel, PolicyVersion: intent.PolicyVersion, DestinationRevisionID: intent.DestinationRevisionID, AuthorizationEpoch: intent.AuthorizationEpoch}
			if _, err := s.BindQualification(intent, artifact.ObjectID, q); err != nil {
				t.Fatal(err)
			}
			for _, alter := range []func(*CandidateIntent){
				func(i *CandidateIntent) { i.ExpectedSignerRef = "authenticode:" + strings.Repeat("8", 40) },
				func(i *CandidateIntent) { i.InstallationScopes = []string{"current-user"} },
				func(i *CandidateIntent) {
					i.Targets = []TargetIdentity{artifact.Target}
					i.Targets[0].ID = "windows-amd64"
				},
				func(i *CandidateIntent) { i.DestinationRevisionID = "different" },
			} {
				other := intent
				alter(&other)
				if _, err := s.Materialize(t.Context(), other); err == nil {
					t.Fatal("accepted another profile as a replay")
				}
				if _, err := s.BindQualification(other, artifact.ObjectID, q); err == nil {
					t.Fatal("accepted another profile during binding")
				}
			}
			digest := strings.TrimPrefix(artifact.SHA256, "sha256:")
			path := filepath.Join(dir, "objects", digest[:2], digest[2:])
			if err := os.WriteFile(path, structuralPE(2), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Materialize(t.Context(), intent); err == nil {
				t.Fatal("changed stored bytes replayed")
			}
			if _, err := s.BindQualification(intent, artifact.ObjectID, q); err == nil {
				t.Fatal("changed stored bytes qualified")
			}
			if src.downloads != 1 || owner.calls != 1 || owner.checks != 1 || owner.prepared != 1 || owner.verified != 1 || owner.signatures != 0 {
				t.Fatal("unexpected rebuild or detached signing")
			}
		})
	}
}

func TestWindowsRefusesIncompleteOrChangedVerification(t *testing.T) {
	for name, change := range map[string]func(*artifactcustody.WindowsInventory, string) error{
		"unsigned": func(i *artifactcustody.WindowsInventory, _ string) error {
			i.Installer.SignatureDigest = ""
			return nil
		},
		"wrong publisher": func(i *artifactcustody.WindowsInventory, _ string) error {
			i.Signed[0].SignerRef = "other"
			return nil
		},
		"no timestamp": func(i *artifactcustody.WindowsInventory, _ string) error {
			i.Uninstaller.TimestampVerified = false
			return nil
		},
		"no payload": func(i *artifactcustody.WindowsInventory, _ string) error { i.Payload = nil; return nil },
		"duplicate": func(i *artifactcustody.WindowsInventory, _ string) error {
			i.Signed = append(i.Signed, i.Signed[0])
			return nil
		},
		"signature from other bytes": func(i *artifactcustody.WindowsInventory, _ string) error {
			i.Installer.SignatureDigest = "sha512:" + strings.Repeat("0", 128)
			return nil
		},
		"payload from other installer": func(i *artifactcustody.WindowsInventory, _ string) error {
			i.Installer.SHA256 = i.Uninstaller.SHA256
			return nil
		},
		"os rejected": func(*artifactcustody.WindowsInventory, string) error {
			return errors.New("platform declined signature")
		},
		"rewrite": func(_ *artifactcustody.WindowsInventory, path string) error {
			return os.WriteFile(path, structuralPE(3), 0600)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, owner, intent, _ := windowsFixture(t, "field-notes")
			owner.alter = change
			if _, err := s.Materialize(t.Context(), intent); err == nil || owner.verified != 1 {
				t.Fatalf("expected publisher verification failure, got %v", err)
			}
			if _, err := s.custody.LookupIntent(intent.CandidateIntentID, "win-x64"); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("failed verification entered custody")
			}
		})
	}
}

func TestReadBackPayloadRefusesMissingChangedAndExtraContent(t *testing.T) {
	stage := t.TempDir()
	if err := writeProject(stage, map[string]string{"asset": "MZ", "sub/page": "text"}); err != nil {
		t.Fatal(err)
	}
	payload := artifactcustody.WindowsPayload{"asset": {Bytes: 2, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("MZ")))}, "sub/page": {Bytes: 4, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("text")))}}
	var observed []string
	observe := func(name, _, _ string) error { observed = append(observed, name); return nil }
	if err := comparePayload(t.Context(), stage, payload, observe); err != nil || !reflect.DeepEqual(observed, []string{"asset"}) {
		t.Fatal("missing disguised executable", err)
	}
	payload["other"] = payload["asset"]
	if err := comparePayload(t.Context(), stage, payload, observe); err == nil {
		t.Fatal("unexpected archive member accepted")
	}
	delete(payload, "other")
	payload["asset"] = payload["sub/page"]
	if err := comparePayload(t.Context(), stage, payload, observe); err == nil {
		t.Fatal("replaced member accepted")
	}
	delete(payload, "asset")
	if err := comparePayload(t.Context(), stage, payload, observe); err == nil {
		t.Fatal("omitted member accepted")
	}
}

func TestVerifiedWindowsBinaryRechecksBytesAfterPlatformCall(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Setup.exe")
	if err := os.WriteFile(path, structuralPE(1), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := verifiedBinary(t.Context(), path, "installer.exe", testPublisher, func(_ context.Context, file string) error { return os.WriteFile(file, structuralPE(2), 0600) })
	if err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal("stale verification", err)
	}
	_, err = verifiedBinary(t.Context(), path, "installer.exe", testPublisher, func(context.Context, string) error { return errors.New("untrusted") })
	if err == nil || err.Error() != "untrusted" {
		t.Fatal("ignored verification failure", err)
	}
}
