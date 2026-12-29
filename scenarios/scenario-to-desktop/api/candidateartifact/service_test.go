package candidateartifact

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"scenario-to-desktop-api/artifactcustody"
)

type fakeSource struct {
	metadata        ReleaseMetadata
	archive         []byte
	gets, downloads int
}

func (f *fakeSource) GetRelease(context.Context, string) (ReleaseMetadata, error) {
	f.gets++
	return f.metadata, nil
}
func (f *fakeSource) DownloadBundle(_ context.Context, _ string, _ ReleaseMetadata, path string) error {
	f.downloads++
	return os.WriteFile(path, f.archive, 0600)
}

type fakeUI struct{ calls int }

func (f *fakeUI) Build(_ context.Context, root string) error {
	f.calls++
	return verifyLPBSSourceTree(root)
}

type fakeBuilder struct {
	calls, checks, signatures int
	scenario                  string
	signed                    []byte
}

func (f *fakeBuilder) CheckSigner(_ context.Context, _, expected string) error {
	f.checks++
	if expected != "gpg:test-key" {
		return fmt.Errorf("wrong key")
	}
	return nil
}
func (f *fakeBuilder) Build(_ context.Context, scenario, desktop, target string) (string, error) {
	f.calls++
	pkg, err := readJSONMap(filepath.Join(desktop, "package.json"))
	if err != nil {
		return "", err
	}
	if scenario != LPBSScenario || !strings.HasSuffix(desktop, "scenarios/"+scenario+"/platforms/electron") || target != TargetLinuxX64 || pkg["build"].(map[string]any)["afterAllArtifactBuild"] != nil {
		return "", fmt.Errorf("unexpected desktop build or signing hook")
	}
	path := filepath.Join(desktop, "candidate.AppImage")
	return path, os.WriteFile(path, []byte("AppImage fixture bytes"), 0600)
}
func (f *fakeBuilder) Sign(_ context.Context, scenario, expected, path string) ([]byte, error) {
	f.signatures++
	f.scenario = scenario
	data, err := os.ReadFile(path)
	if err != nil || expected != "gpg:test-key" {
		return nil, fmt.Errorf("unexpected signer or path")
	}
	f.signed = data
	return []byte("simulated detached signature"), nil
}

func candidateFixture(t *testing.T, scenario string, archive []byte) (*Service, *fakeSource, *fakeUI, *fakeBuilder, CandidateIntent, string) {
	t.Helper()
	root := t.TempDir()
	archiveHash := sha256.Sum256(archive)
	archiveDigest := hex.EncodeToString(archiveHash[:])
	releaseDigest := strings.Repeat("d", 64)
	commit := strings.Repeat("a", 40)
	source := &fakeSource{archive: archive, metadata: ReleaseMetadata{Scenario: scenario, GOOS: "linux", GOARCH: "amd64", ClosureDigest: "sha256:" + strings.Repeat("e", 64), ReleaseDigest: releaseDigest, Complete: true, SourceCommit: commit, SourceSnapshot: "pinned-git-commit", SourceContentManifestSHA: releaseDigest, BundleSHA256: archiveDigest, BundleSize: int64(len(archive))}}
	ui, builder := &fakeUI{}, &fakeBuilder{}
	dir := filepath.Join(root, "custody")
	custody, err := artifactcustody.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	service, err := New(source, ui, builder, custody, filepath.Join(root, "work"))
	if err != nil {
		t.Fatal(err)
	}
	intent := CandidateIntent{CandidateIntentID: "intent-1", Scenario: scenario, ProfileID: "lpbs-production", CandidateCommit: commit, Targets: []TargetIdentity{{ID: TargetLinuxX64, Platform: "linux", OS: "linux", Architecture: "x64", Format: "appimage"}}, Channel: "stable", PolicyVersion: 1, DestinationRevisionID: "dest-1", AuthorizationEpoch: 1, SourceReleaseDigest: releaseDigest, ProfileRevision: "profile-r1", ExpectedLinuxSignerRef: "gpg:test-key", PolicyDigest: "sha256:policy"}
	if scenario == WebConsoleScenario {
		intent.ProfileID = WebConsoleStaging
		intent.Channel = "staging"
		intent.Targets[0].Format = "tar.gz"
	}
	return service, source, ui, builder, intent, dir
}

func TestMaterializeUsesPinnedSourceAndReturnsDurableReplay(t *testing.T) {
	service, source, ui, builder, intent, _ := candidateFixture(t, LPBSScenario, sourceArchive(t, lpbsProject()))
	first, err := service.Materialize(context.Background(), intent)
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Materialize(context.Background(), intent)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Artifacts) != 1 || len(second.Artifacts) != 1 || first.Artifacts[0].ObjectID != second.Artifacts[0].ObjectID {
		t.Fatalf("retry did not return stable custody ref: %#v %#v", first.Artifacts, second.Artifacts)
	}
	if first.SourceBuildIdentity.BuildInputs["desktop.mode"] != "external-server" || first.SourceBuildIdentity.BuildInputs["desktop.origin"] != "https://vrooli.com" || first.SourceBuildIdentity.BuildInputs["desktop.entry_sha256"] == "" {
		t.Fatal("missing desktop routing identity")
	}
	if first.SourceBuildIdentity.DependencyLockDigest == "" || first.SourceBuildIdentity.BuildInputs["linux_signer_ref"] != intent.ExpectedLinuxSignerRef || !reflect.DeepEqual(first.SourceBuildIdentity, second.SourceBuildIdentity) {
		t.Fatalf("source-derived build identity missing or unstable: %#v / %#v", first.SourceBuildIdentity, second.SourceBuildIdentity)
	}
	if source.gets != 1 || source.downloads != 1 || ui.calls != 1 || builder.calls != 1 || builder.signatures != 1 || builder.scenario != LPBSScenario {
		t.Fatalf("retry rebuilt or refetched source: source=%+v ui=%d builds=%d", source, ui.calls, builder.calls)
	}
}

const testLicenseNotice = "Example publisher\nExample terms for the synthetic desktop test.\n"

func lpbsProject() map[string]string {
	return map[string]string{
		"scenarios/landing-page-business-suite/.vrooli/service.json":                  `{"service":{"name":"landing-page-business-suite","license":"TEST"}}`,
		"scenarios/landing-page-business-suite/LICENSE":                               testLicenseNotice,
		"scenarios/landing-page-business-suite/platforms/electron/assets/license.txt": testLicenseNotice,
		"scenarios/landing-page-business-suite/cloud-manifest.json":                   `{"environment":"production","scenario":{"id":"landing-page-business-suite"},"edge":{"domain":"vrooli.com"}}`,
		"scenarios/landing-page-business-suite/ui/package.json":                       `{"name":"landing-page-business-suite-ui","packageManager":"pnpm@10.34.9+sha512.test"}`,
		"scenarios/landing-page-business-suite/ui/pnpm-lock.yaml":                     "lockfileVersion: '9.0'",
		"scenarios/landing-page-business-suite/ui/src/main.ts":                        "export {}",
		"scenarios/landing-page-business-suite/platforms/electron/package.json":       `{"name":"landing-page-business-suite-desktop","license":"TEST","version":"1.2.3","desktop":{"mode":"external-server"},"homepage":"https://vrooli.com","main":"dist/website.js","build":{"appId":"com.vrooli.landing-page-business-suite","afterAllArtifactBuild":"scripts/sign-linux-artifacts.js"},"devDependencies":{"electron":"44.7.2","electron-builder":"^26.0.12"},"engines":{"node":">=18.0.0"}}`,
		"scenarios/landing-page-business-suite/platforms/electron/package-lock.json":  "{}",
		"scenarios/landing-page-business-suite/platforms/electron/src/website.ts":     "export {}",
	}
}

func sourceArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	tw := tar.NewWriter(zw)
	for name, content := range files {
		data := []byte(content)
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

const stagingManifest = `{"scenario":{"id":"web-console"},"environment":"staging","edge":{"domain":"staging.vrooli.com"}}`

func TestWebConsoleStagingSignsOnlyThePinnedBundleAndBindsItsFinalIdentity(t *testing.T) {
	files := lpbsProject() // a dependency must never become the signed app
	files[".vrooli/cloud/manifest.json"] = stagingManifest
	archive := sourceArchive(t, files)
	service, source, ui, builder, intent, root := candidateFixture(t, WebConsoleScenario, archive)
	first, err := service.Materialize(t.Context(), intent)
	if err != nil {
		t.Fatal(err)
	}
	a := first.Artifacts[0]
	if a.SHA256 != "sha256:"+source.metadata.BundleSHA256 || a.Target.Format != "tar.gz" || first.SourceBuildIdentity.BuildInputs["source.scenario"] != WebConsoleScenario || first.SourceBuildIdentity.BuildInputs["cloud_bundle_sha256"] != source.metadata.BundleSHA256 || first.SourceBuildIdentity.DependencyLockDigest != source.metadata.ClosureDigest || !bytes.Equal(builder.signed, archive) || builder.scenario != WebConsoleScenario {
		t.Fatalf("wrong artifact or identity: %+v", first)
	}
	q := artifactcustody.QualificationIdentity{Scenario: intent.Scenario, ProfileID: intent.ProfileID, CandidateCommit: intent.CandidateCommit, ArtifactManifestDigest: "artifact-manifest-" + strings.Repeat("5", 64), Target: TargetLinuxX64, Channel: intent.Channel, PolicyVersion: intent.PolicyVersion, CandidateID: "candidate-" + strings.Repeat("6", 64), DestinationRevisionID: intent.DestinationRevisionID, AuthorizationEpoch: intent.AuthorizationEpoch}
	if _, err := service.BindQualification(intent, "wrong-object", q); err == nil {
		t.Fatal("bound wrong object")
	}
	wrong := q
	wrong.Scenario = LPBSScenario
	if _, err := service.BindQualification(intent, a.ObjectID, wrong); err == nil {
		t.Fatal("bound wrong scenario")
	}
	if _, err := service.BindQualification(intent, a.ObjectID, q); err != nil {
		t.Fatal(err)
	}
	// Lose the reply and reopen the store before retrying both phases.
	reopened, err := artifactcustody.New(root)
	if err != nil {
		t.Fatal(err)
	}
	service.custody = reopened
	second, err := service.Materialize(t.Context(), intent)
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Fatalf("replay changed: %v %+v", err, second)
	}
	if _, err := service.BindQualification(intent, a.ObjectID, q); err != nil {
		t.Fatal(err)
	}
	wrong = q
	wrong.CandidateID = "candidate-" + strings.Repeat("7", 64)
	if _, err := service.BindQualification(intent, a.ObjectID, wrong); err == nil {
		t.Fatal("replaced immutable candidate")
	}
	ref, err := reopened.Lookup(q.CandidateID, q.Target)
	if err != nil || ref.Qualification != q || ref.DetachedSignature != "simulated detached signature" {
		t.Fatalf("lost durable qualification or signature: %+v %v", ref, err)
	}
	rd, _, err := reopened.Open(ref.ObjectID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(rd)
	rd.Close()
	if err != nil || !bytes.Equal(got, archive) {
		t.Fatal("retained different bytes")
	}
	if _, err := reopened.PruneExpired(time.Nanosecond); err != nil {
		t.Fatal(err)
	}
	if _, err := service.BindQualification(intent, a.ObjectID, q); err == nil {
		t.Fatal("bound missing object")
	}
	if source.downloads != 1 || builder.checks != 1 || builder.signatures != 1 || builder.calls != 0 || ui.calls != 0 {
		t.Fatalf("unexpected work: checks=%d downloads=%d signatures=%d builds=%d UI=%d", builder.checks, source.downloads, builder.signatures, builder.calls, ui.calls)
	}
}

func TestCandidateRefusesUnsupportedRequestsBeforeWork(t *testing.T) {
	for name, mutate := range map[string]func(*CandidateIntent){
		"System Monitor":       func(i *CandidateIntent) { i.Scenario = "system-monitor" },
		"wrong app":            func(i *CandidateIntent) { i.Scenario = "../web-console" },
		"wrong profile":        func(i *CandidateIntent) { i.ProfileID = "web-console/production" },
		"wrong channel":        func(i *CandidateIntent) { i.Channel = "stable" },
		"wrong target":         func(i *CandidateIntent) { i.Targets[0].Format = "appimage" },
		"unsupported platform": func(i *CandidateIntent) { i.Targets[0].Architecture = "arm64" },
		"abbreviated revision": func(i *CandidateIntent) { i.CandidateCommit = "abc123" },
	} {
		t.Run(name, func(t *testing.T) {
			s, source, _, builder, i, _ := candidateFixture(t, WebConsoleScenario, []byte("unused"))
			mutate(&i)
			if _, err := s.Materialize(t.Context(), i); err == nil || source.gets != 0 || builder.checks != 0 {
				t.Fatalf("failed to refuse before work: %v", err)
			}
		})
	}
}

func TestCandidateRefusesWrongSourceBeforeSigning(t *testing.T) {
	for name, mutate := range map[string]func(*ReleaseMetadata){
		"same commit different app": func(m *ReleaseMetadata) { m.Scenario = LPBSScenario },
		"wrong platform":            func(m *ReleaseMetadata) { m.GOARCH = "arm64" },
		"unversioned":               func(m *ReleaseMetadata) { m.SourceSnapshot = "working-tree" },
		"dirty":                     func(m *ReleaseMetadata) { m.SourceDirty = true },
		"missing dependency digest": func(m *ReleaseMetadata) { m.ClosureDigest = "" },
	} {
		t.Run(name, func(t *testing.T) {
			s, source, _, builder, i, _ := candidateFixture(t, WebConsoleScenario, []byte("unused"))
			mutate(&source.metadata)
			if _, err := s.Materialize(t.Context(), i); err == nil || source.downloads != 0 || builder.signatures != 0 {
				t.Fatalf("failed to refuse before download: %v", err)
			}
		})
	}
	for _, manifest := range []string{strings.Replace(stagingManifest, "web-console", LPBSScenario, 1), strings.Replace(stagingManifest, "staging.vrooli.com", "example.com", 1), strings.Replace(stagingManifest, "staging", "production", 1)} {
		s, _, _, builder, i, _ := candidateFixture(t, WebConsoleScenario, sourceArchive(t, map[string]string{".vrooli/cloud/manifest.json": manifest}))
		if _, err := s.Materialize(t.Context(), i); err == nil || builder.signatures != 0 {
			t.Fatalf("signed manifest %s", manifest)
		}
	}
	files := lpbsProject()
	for name, body := range files {
		if strings.HasSuffix(name, "package.json") || strings.HasSuffix(name, "cloud-manifest.json") {
			changed := lpbsProject()
			changed[name] = strings.ReplaceAll(body, LPBSScenario, WebConsoleScenario)
			s, _, ui, builder, i, _ := candidateFixture(t, LPBSScenario, sourceArchive(t, changed))
			if _, err := s.Materialize(t.Context(), i); err == nil || ui.calls != 0 || builder.signatures != 0 {
				t.Fatalf("built mixed app %s", name)
			}
		}
	}
}

func TestCandidateDuplicateCanCancelWhileWaitingForTheFirstBuild(t *testing.T) {
	s, source, _, builder, intent, _ := candidateFixture(t, WebConsoleScenario, sourceArchive(t, map[string]string{".vrooli/cloud/manifest.json": stagingManifest}))
	release, err := s.intentLock(t.Context(), intent.CandidateIntentID)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := s.Materialize(ctx, intent); err != context.DeadlineExceeded || source.gets != 0 || builder.checks != 0 {
		t.Fatalf("waiter started work or lost timeout: %v", err)
	}
	release()
	if _, err := s.Materialize(t.Context(), intent); err != nil || source.downloads != 1 || builder.signatures != 1 || len(s.locks) != 0 {
		t.Fatalf("retry did not run and release its lock: %v", err)
	}
}

func TestCandidateRejectsDevelopmentProxyAndUnreviewedWebsitesBeforeBuild(t *testing.T) {
	for _, tc := range []struct{ name, rel, old, value string }{
		{"loopback", "platforms/electron/package.json", "https://vrooli.com", "http://localhost:20000"},
		{"different hostname", "platforms/electron/package.json", "https://vrooli.com", "https://vrooli.com.example.org"},
		{"proxy mode", "platforms/electron/package.json", "external-server", "proxy"},
		{"legacy entry", "platforms/electron/package.json", "dist/website.js", "dist/main.js"},
		{"cloud target mismatch", "cloud-manifest.json", "vrooli.com", "example.org"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := lpbsProject()
			path := "scenarios/" + LPBSScenario + "/" + tc.rel
			files[path] = strings.Replace(files[path], tc.old, tc.value, 1)
			s, _, ui, builder, intent, _ := candidateFixture(t, LPBSScenario, sourceArchive(t, files))
			if _, err := s.Materialize(t.Context(), intent); err == nil || ui.calls != 0 || builder.calls != 0 || builder.signatures != 0 {
				t.Fatalf("built an unsupported desktop target: %v", err)
			}
		})
	}
}
