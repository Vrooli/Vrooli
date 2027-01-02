package sourcebuild

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"deployment-manager/internal/authz"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
)

const (
	handoffFixtureDir = "testdata/git-library-handoff"
	handoffSession    = "handoff-session"
)

type handoffFixtureFlow struct {
	Scenario          string `json:"scenario"`
	Version           string `json:"version"`
	Commit            string `json:"commit"`
	ReviewSHA256      string `json:"review_sha256"`
	ArtifactSHA256    string `json:"artifact_sha256"`
	EntrySHA256       string `json:"entry_sha256"`
	SignedEntrySHA256 string `json:"signed_entry_sha256"`
	StageHandle       string `json:"stage_handle"`
}

type handoffPublisherConfig struct {
	SchemaVersion int    `json:"schema_version"`
	Description   string `json:"description"`
	PublicKeyPEM  string `json:"public_key_pem"`
}

var handoffFixtureFileNames = []string{
	"bind.response.json",
	"build.response.json",
	"entry.json",
	"flow.json",
	"inspect.response.json",
	"publisher.json",
	"stage.response.json",
}

// exportHandoffFixture copies only the explicit non-ignored fixture files to a
// fresh directory. It fails if the source folder contains any extra file
// (legacy *.pem, *.tar.gz, *.log or private key material), so the tests prove
// they work from a clean Git export rather than ignored local leftovers.
func exportHandoffFixture(t *testing.T, src string) string {
	t.Helper()
	expected := map[string]bool{}
	for _, name := range handoffFixtureFileNames {
		expected[name] = true
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	seen := map[string]bool{}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !expected[name] || seen[name] {
			t.Fatalf("fixture %q contains non-exportable or unexpected entry %q", src, name)
		}
		raw, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "PRIVATE KEY") {
			t.Fatalf("fixture file %q contains private key material", name)
		}
		if err := os.WriteFile(filepath.Join(dst, name), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		seen[name] = true
	}
	for _, name := range handoffFixtureFileNames {
		if !seen[name] {
			t.Fatalf("fixture %q is missing exportable file %q", src, name)
		}
	}
	return dst
}

type handoffHTTP struct {
	t       *testing.T
	handler http.Handler
}

func newHandoffHTTP(t *testing.T, router *mux.Router) handoffHTTP {
	t.Helper()
	auth := authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken(handoffSession, "deployment-manager:write")}}
	return handoffHTTP{t: t, handler: authn.Middleware(auth)(router)}
}

func (h handoffHTTP) post(path string, body any) (int, []byte) {
	h.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		h.t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(raw)))
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("X-Vrooli-Local-Session", handoffSession)
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

func writeHandoffFixture(t *testing.T, dir, scenario, version, commit, review, entrySHA, stageHandle string, unsignedEntry, archive, signedEntry, anchor, inspectBody, buildBody, bindBody, stageBody []byte) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	digestBytes := archiveDigest(t, archive)
	flow := handoffFixtureFlow{
		Scenario: scenario, Version: version, Commit: commit,
		ReviewSHA256: review, ArtifactSHA256: digestBytes,
		EntrySHA256: entrySHA, SignedEntrySHA256: sha256Hex(signedEntry), StageHandle: stageHandle,
	}
	flowRaw, err := json.MarshalIndent(flow, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	publisherRaw, err := json.MarshalIndent(handoffPublisherConfig{
		SchemaVersion: 1,
		Description:   "Throwaway public test key used only by sourcebuild fixture tests; no private key exists.",
		PublicKeyPEM:  string(anchor),
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	for _, legacy := range []string{"publisher.pem", PackageFileName, SignedEntryFileName} {
		if err := os.Remove(filepath.Join(dir, legacy)); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	files := map[string][]byte{
		"publisher.json":        append(publisherRaw, '\n'),
		"inspect.response.json": inspectBody,
		"build.response.json":   buildBody,
		"bind.response.json":    bindBody,
		"stage.response.json":   stageBody,
		"entry.json":            unsignedEntry,
		"flow.json":             append(flowRaw, '\n'),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func archiveDigest(t *testing.T, archive []byte) string {
	t.Helper()
	sum := sha256.Sum256(archive)
	return hex.EncodeToString(sum[:])
}

func TestGitLibraryHandoffProducerProof(t *testing.T) {
	root := t.TempDir()
	repo, commitA := makeRepo(t, root, testScenario, "1.2.3", "handoff")
	gitCmd(t, repo, "checkout", "-q", "-b", "later")
	commitB := commitMarker(t, repo, testScenario, "later")
	if commitB == commitA {
		t.Fatal("fixture commits are identical")
	}
	gitCmd(t, repo, "checkout", "-q", "--detach", commitA)

	key := releasetest.NewKey(t)
	anchorPath := writePublisherAnchor(t, key.PublicPEM)
	stateDir := t.TempDir()
	iso := &fakeIsolation{t: t, scenario: testScenario, version: "1.2.3", osName: "linux", calls: 0}
	svc := NewService(Config{
		StateDir: stateDir, LocalRoots: []string{root}, Isolation: iso,
		PublisherAnchorPath: anchorPath,
		Authorize:           func(ctx context.Context, _ Request) error { return authz.RequireWrite(ctx) },
	})
	router := mux.NewRouter()
	NewHandler(svc, func(ctx context.Context) error { return authz.RequireWrite(ctx) }).RegisterRoutes(router)
	httpClient := newHandoffHTTP(t, router)
	req := Request{Scenario: testScenario, Version: "1.2.3", Repository: repo, Commit: commitA}

	code, inspectBody := httpClient.post(sourceInspectRoute, req)
	if code != http.StatusOK {
		t.Fatalf("inspect status=%d body=%s", code, inspectBody)
	}
	var inspection Inspection
	if err := json.Unmarshal(inspectBody, &inspection); err != nil {
		t.Fatal(err)
	}
	if inspection.Repository.Commit != commitA || inspection.Repository.Reference.Kind != "commit" ||
		inspection.Repository.Location.Value != "" || inspection.ReviewSHA256 == "" {
		t.Fatalf("inspection = %+v", inspection)
	}

	reviewed := req
	reviewed.ExecutionReviewSHA256 = inspection.ReviewSHA256
	code, buildBody := httpClient.post(sourceBuildRoute, reviewed)
	if code != http.StatusOK {
		t.Fatalf("build status=%d body=%s", code, buildBody)
	}
	var built Receipt
	if err := json.Unmarshal(buildBody, &built); err != nil {
		t.Fatal(err)
	}
	if built.Status != StatusStagedNeedsReleaseSigning || built.Artifact.Signed || built.Repository.Commit != commitA ||
		built.Artifact.EntryName != EntryFileName || built.Artifact.EntrySHA256 == "" ||
		built.ExecutionReviewSHA256 != inspection.ReviewSHA256 {
		t.Fatalf("built = %+v", built)
	}
	stored, err := svc.OpenStage(built.Artifact.SHA256)
	if err != nil || stored.Signed {
		t.Fatalf("OpenStage(unsigned) = %+v, %v", stored, err)
	}
	unsignedRaw, err := os.ReadFile(filepath.Join(stored.Dir, EntryFileName))
	if err != nil {
		t.Fatal(err)
	}
	signedEntry, archive := signExistingStage(t, stored, key, false)
	bindBodyReq := bindRequestFor(req, inspection.ReviewSHA256, signedEntry, archive)
	code, bindBody := httpClient.post(sourceBindRoute, bindBodyReq)
	if code != http.StatusOK {
		t.Fatalf("bind status=%d body=%s", code, bindBody)
	}
	var bound Receipt
	if err := json.Unmarshal(bindBody, &bound); err != nil {
		t.Fatal(err)
	}
	if bound.Status != StatusArtifactVerified || !bound.Artifact.Signed || bound.Repository.Commit != commitA ||
		bound.Artifact.EntryName != SignedEntryFileName || bound.Artifact.SHA256 != archiveDigest(t, archive) ||
		bound.Artifact.EntrySHA256 != sha256Hex(signedEntry) || bound.Artifact.App.SHA256 != bound.Artifact.SHA256 ||
		bound.Isolation.Kind != "existing-signed-release-import" {
		t.Fatalf("bound = %+v", bound)
	}
	if bound.Repository.Location.Value != "" {
		t.Fatalf("bind leaked local location: %+v", bound.Repository.Location)
	}
	if !validStageHandle(bound.StageHandle) {
		t.Fatalf("bind did not issue an opaque stage handle: %+v", bound.StageHandle)
	}
	stageReq := StageTransferRequest{
		StageHandle: bound.StageHandle, ExecutionReviewSHA256: inspection.ReviewSHA256,
		ArtifactSHA256: bound.Artifact.SHA256, ArtifactSizeBytes: bound.Artifact.SizeBytes,
		EntryName: bound.Artifact.EntryName, EntrySHA256: bound.Artifact.EntrySHA256,
		StartupProof: bound.Artifact.App.StartupProof,
	}
	code, stageBody := httpClient.post(sourceStageRoute, stageReq)
	if code != http.StatusOK {
		t.Fatalf("stage transfer status=%d body=%s", code, stageBody)
	}
	var transferred StageTransferResponse
	if err := json.Unmarshal(stageBody, &transferred); err != nil {
		t.Fatal(err)
	}
	if transferred.StageHandle != bound.StageHandle || transferred.ExecutionReviewSHA256 != inspection.ReviewSHA256 ||
		transferred.ArtifactSHA256 != bound.Artifact.SHA256 || transferred.ArtifactSizeBytes != bound.Artifact.SizeBytes ||
		transferred.EntryName != SignedEntryFileName || transferred.EntrySHA256 != sha256Hex(signedEntry) ||
		sha256Hex(transferred.EntrySigned) != sha256Hex(signedEntry) || transferred.StartupProof ||
		len(transferred.Startup) != 0 {
		t.Fatalf("stage transfer = %+v", transferred)
	}
	decodedArchive, err := base64.StdEncoding.DecodeString(transferred.ComponentArchiveBase64)
	if err != nil || archiveDigest(t, decodedArchive) != bound.Artifact.SHA256 {
		t.Fatalf("stage transfer archive mismatch: %v", err)
	}
	if strings.Contains(string(stageBody), stateDir) || strings.Contains(string(stageBody), root) {
		t.Fatalf("stage transfer leaked a server path: %s", stageBody)
	}
	// The opaque stage handle is single-use; replay is refused.
	if code, replayBody := httpClient.post(sourceStageRoute, stageReq); code != http.StatusBadRequest {
		t.Fatalf("replayed stage transfer status=%d body=%s", code, replayBody)
	}

	// Reopen with a fresh service over the same state directory. The signed
	// proof must verify and tampering must be refused.
	reopened := NewService(Config{
		StateDir: stateDir, LocalRoots: []string{root}, PublisherAnchorPath: anchorPath,
		Authorize: func(context.Context, Request) error { return nil },
	})
	signedStage, err := reopened.OpenStage(bound.Artifact.SHA256)
	if err != nil || !signedStage.Signed {
		t.Fatalf("reopened OpenStage = %+v, %v", signedStage, err)
	}
	reopenedRaw, err := os.ReadFile(signedStage.EntryPath)
	if err != nil {
		t.Fatal(err)
	}
	var reopenedSigned component.SignedEntry
	if err := json.Unmarshal(reopenedRaw, &reopenedSigned); err != nil {
		t.Fatal(err)
	}
	if err := reopenedSigned.Verify(string(key.PublicPEM)); err != nil {
		t.Fatalf("reopened signature: %v", err)
	}
	tree := filepath.Join(t.TempDir(), "tree")
	if err := reopenedSigned.Entry.Unpack(context.Background(), signedStage.ArchivePath, tree); err != nil {
		t.Fatalf("reopened unpack: %v", err)
	}
	marker, err := os.ReadFile(filepath.Join(tree, "MARKER"))
	if err != nil || strings.TrimSpace(string(marker)) != "handoff" {
		t.Fatalf("reopened tree marker = %q, %v", marker, err)
	}
	tamperedEntry := append([]byte(nil), signedEntry...)
	tamperedEntry[len(tamperedEntry)/2] ^= 0xff
	if err := os.WriteFile(signedStage.EntryPath, tamperedEntry, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.OpenStage(bound.Artifact.SHA256); CodeOf(err) != CodeVerificationFailed {
		t.Fatalf("tampered reopened signed entry error = %v code=%q", err, CodeOf(err))
	}
	if err := os.WriteFile(signedStage.EntryPath, signedEntry, 0o600); err != nil {
		t.Fatal(err)
	}

	// Changed content must be refused and must not disturb the verified stage.
	tamperedArchive := append([]byte(nil), archive...)
	tamperedArchive[len(tamperedArchive)/2] ^= 0xff
	code, refusedBody := httpClient.post(sourceBindRoute, bindRequestFor(req, inspection.ReviewSHA256, signedEntry, tamperedArchive))
	if code != http.StatusUnprocessableEntity || !strings.Contains(string(refusedBody), CodeVerificationFailed) {
		t.Fatalf("changed content bind status=%d body=%s", code, refusedBody)
	}
	still, err := reopened.OpenStage(bound.Artifact.SHA256)
	if err != nil || !still.Signed {
		t.Fatalf("stage after refused bind = %+v, %v", still, err)
	}

	// Missing signing owner (no publisher anchor) refuses signed import with an
	// explicit prerequisite before touching state.
	noOwnerState := t.TempDir()
	noOwnerISO := &fakeIsolation{t: t, scenario: testScenario, version: "1.2.3", osName: "linux"}
	noOwner := NewService(Config{
		StateDir: noOwnerState, LocalRoots: []string{root}, Isolation: noOwnerISO,
		Authorize: func(ctx context.Context, _ Request) error { return authz.RequireWrite(ctx) },
	})
	router2 := mux.NewRouter()
	NewHandler(noOwner, func(ctx context.Context) error { return authz.RequireWrite(ctx) }).RegisterRoutes(router2)
	http2 := newHandoffHTTP(t, router2)
	code, inspect2Body := http2.post(sourceInspectRoute, req)
	if code != http.StatusOK {
		t.Fatalf("no-owner inspect status=%d body=%s", code, inspect2Body)
	}
	var inspection2 Inspection
	if err := json.Unmarshal(inspect2Body, &inspection2); err != nil {
		t.Fatal(err)
	}
	req2 := req
	req2.ExecutionReviewSHA256 = inspection2.ReviewSHA256
	code, build2Body := http2.post(sourceBuildRoute, req2)
	if code != http.StatusOK {
		t.Fatalf("no-owner build status=%d body=%s", code, build2Body)
	}
	var built2 Receipt
	if err := json.Unmarshal(build2Body, &built2); err != nil {
		t.Fatal(err)
	}
	stage2, err := noOwner.OpenStage(built2.Artifact.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	signed2, archive2 := signExistingStage(t, stage2, key, false)
	code, refused := http2.post(sourceBindRoute, bindRequestFor(req, inspection2.ReviewSHA256, signed2, archive2))
	if code != http.StatusPreconditionFailed || !strings.Contains(string(refused), CodePrerequisitesMissing) {
		t.Fatalf("missing signing owner bind status=%d body=%s", code, refused)
	}

	if dir := strings.TrimSpace(os.Getenv("SOURCEBUILD_WRITE_HANDOFF_FIXTURE_DIR")); dir != "" {
		writeHandoffFixture(t, dir, testScenario, "1.2.3", commitA, inspection.ReviewSHA256, built.Artifact.EntrySHA256, bound.StageHandle, unsignedRaw, archive, signedEntry, key.PublicPEM, inspectBody, buildBody, bindBody, stageBody)
	}
}

func TestGitLibraryHandoffFixtureMatchesProducerContract(t *testing.T) {
	dir := exportHandoffFixture(t, handoffFixtureDir)
	read := func(name string) []byte {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	flowRaw := read("flow.json")
	var flow handoffFixtureFlow
	if err := json.Unmarshal(flowRaw, &flow); err != nil {
		t.Fatal(err)
	}
	var inspection Inspection
	if err := json.Unmarshal(read("inspect.response.json"), &inspection); err != nil {
		t.Fatal(err)
	}
	var built Receipt
	if err := json.Unmarshal(read("build.response.json"), &built); err != nil {
		t.Fatal(err)
	}
	var bound Receipt
	if err := json.Unmarshal(read("bind.response.json"), &bound); err != nil {
		t.Fatal(err)
	}
	var stage StageTransferResponse
	if err := json.Unmarshal(read("stage.response.json"), &stage); err != nil {
		t.Fatal(err)
	}
	var publisher handoffPublisherConfig
	if err := json.Unmarshal(read("publisher.json"), &publisher); err != nil {
		t.Fatal(err)
	}
	anchor := []byte(publisher.PublicKeyPEM)
	if len(anchor) == 0 || strings.Contains(string(anchor), "PRIVATE KEY") {
		t.Fatal("publisher fixture does not carry a test-only public key")
	}
	archive, err := base64.StdEncoding.DecodeString(stage.ComponentArchiveBase64)
	if err != nil || len(archive) == 0 || base64.StdEncoding.EncodeToString(archive) != stage.ComponentArchiveBase64 {
		t.Fatalf("stage fixture archive does not decode cleanly: %v", err)
	}
	entryRaw := append([]byte(nil), stage.EntrySigned...)
	if len(entryRaw) == 0 {
		t.Fatal("stage fixture is missing its signed entry")
	}
	unsignedRaw := read(EntryFileName)
	var signed component.SignedEntry
	if err := json.Unmarshal(entryRaw, &signed); err != nil {
		t.Fatal(err)
	}
	var unsigned component.Entry
	if err := json.Unmarshal(unsignedRaw, &unsigned); err != nil {
		t.Fatal(err)
	}
	if err := signed.Verify(string(anchor)); err != nil {
		t.Fatalf("fixture signed entry does not verify: %v", err)
	}
	if flow.StageHandle == "" || flow.StageHandle != bound.StageHandle || stage.StageHandle != bound.StageHandle ||
		flow.StageHandle != stage.StageHandle || stage.ExecutionReviewSHA256 != flow.ReviewSHA256 ||
		stage.ArtifactSHA256 != flow.ArtifactSHA256 || stage.EntrySHA256 != flow.SignedEntrySHA256 ||
		int64(len(archive)) != stage.ArtifactSizeBytes || sha256Hex(stage.EntrySigned) != flow.SignedEntrySHA256 ||
		base64.StdEncoding.EncodeToString(archive) != stage.ComponentArchiveBase64 {
		t.Fatalf("stage fixture does not match serialized bind/receipt flow: %+v", stage)
	}
	if flow.Commit != inspection.Repository.Commit || flow.Commit != built.Repository.Commit || flow.Commit != bound.Repository.Commit ||
		flow.ReviewSHA256 != inspection.ReviewSHA256 || flow.ReviewSHA256 != built.ExecutionReviewSHA256 || flow.ReviewSHA256 != bound.ExecutionReviewSHA256 ||
		flow.ArtifactSHA256 != bound.Artifact.SHA256 || flow.ArtifactSHA256 != archiveDigest(t, archive) ||
		flow.EntrySHA256 != built.Artifact.EntrySHA256 || flow.EntrySHA256 != sha256Hex(unsignedRaw) ||
		flow.SignedEntrySHA256 != bound.Artifact.EntrySHA256 || flow.SignedEntrySHA256 != sha256Hex(entryRaw) ||
		signed.Entry.SHA256 != flow.ArtifactSHA256 || signed.Entry.SHA256 != unsigned.SHA256 {
		t.Fatalf("fixture flow does not match serialized producer responses: %+v", flow)
	}
	if built.Status != StatusStagedNeedsReleaseSigning || bound.Status != StatusArtifactVerified || !bound.Artifact.Signed ||
		bound.Artifact.EntryName != SignedEntryFileName || bound.Isolation.Kind != "existing-signed-release-import" {
		t.Fatalf("fixture status mismatch: build=%+v bind=%+v", built, bound)
	}
}
