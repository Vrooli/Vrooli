package gitsource

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	gitsourcev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/gitsource"
	gitsourceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/gitsource/gitsourcev1connect"
	githubinternal "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/gitsource"
)

type handlerProducer struct {
	inspection  githubinternal.Inspection
	bindRequest githubinternal.BindRequest
	bindReceipt githubinternal.Receipt
	bindErr     error
	stage       githubinternal.StageContent
}

func (p *handlerProducer) Inspect(context.Context, githubinternal.ProducerRequest) (githubinternal.Inspection, error) {
	return p.inspection, nil
}
func (p *handlerProducer) Build(context.Context, githubinternal.ProducerRequest) (githubinternal.Receipt, error) {
	return githubinternal.Receipt{}, nil
}
func (p *handlerProducer) Bind(_ context.Context, request githubinternal.BindRequest) (githubinternal.Receipt, error) {
	p.bindRequest = request
	return p.bindReceipt, p.bindErr
}
func (p *handlerProducer) Stage(context.Context, githubinternal.StageRequest) (githubinternal.StageContent, error) {
	return p.stage, nil
}

type handlerStore struct{ dir string }

func (s handlerStore) Prepare(context.Context, githubinternal.StagePackage) (string, error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	return s.dir, nil
}

func handlerHash(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func TestConnectBindGitSourceTransportsOptionalDesktopStartupProof(t *testing.T) {
	review := strings.Repeat("a", 64)
	commit := strings.Repeat("b", 40)
	archive := []byte("desktop component archive")
	archiveSHA := handlerHash(archive)
	treeSHA := strings.Repeat("2", 64)
	checkedAt := time.Now().UTC().Truncate(time.Second)
	entry := component.Entry{
		SchemaVersion: 1, Kind: component.KindApp, ID: "desk", Owner: "desk",
		Version: "1.0.0", OS: "linux", Arch: "amd64", License: "MIT",
		SHA256: archiveSHA, TreeSHA256: treeSHA, Size: int64(len(archive)),
		Manifest: json.RawMessage(`{"service":{"name":"desk"},"components":{"api":{},"ui":{}}}`),
		Desktop:  &component.DesktopLaunch{SchemaVersion: 1, Binary: "api/desk-api", UI: "ui/dist", Health: "/health"},
		Startup: &component.StartCheck{
			SchemaVersion: 2, SHA256: archiveSHA, Started: true, CheckedAt: checkedAt,
			OS: "linux", Arch: "amd64", TreeSHA256: treeSHA, Isolation: component.DesktopIsolation("linux"),
		},
	}
	signed, err := json.Marshal(component.SignedEntry{Entry: entry})
	if err != nil {
		t.Fatal(err)
	}
	startupRaw, err := json.Marshal(entry.Startup)
	if err != nil {
		t.Fatal(err)
	}
	receipt := githubinternal.Receipt{
		SchemaVersion: "1", Status: githubinternal.StatusArtifactVerified,
		ExecutionReviewSHA256: review, Scenario: "desk", Version: "1.0.0",
		Target: "desktop", Platform: "linux",
		Repository: githubinternal.Repository{
			Reference: githubinternal.Reference{Kind: "branch", Name: "release", Commit: commit},
			Commit:    commit,
		},
		Artifact: githubinternal.Artifact{
			Kind: "signed-app-package", Name: "component.tar.gz", SHA256: archiveSHA,
			SizeBytes: int64(len(archive)), EntryName: "entry.signed.json", EntrySHA256: handlerHash(signed),
			Signed: true,
			App: githubinternal.ArtifactApp{
				ID: "desk", Version: "1.0.0", OS: "linux", Arch: "amd64",
				SHA256: archiveSHA, TreeSHA256: treeSHA, SizeBytes: int64(len(archive)),
				Signed: true, StartupProof: true,
			},
		},
		Isolation:   githubinternal.Isolation{Kind: "existing-signed-release-import"},
		StageHandle: "gitstage-test-handle",
	}
	producer := &handlerProducer{
		inspection: githubinternal.Inspection{
			SchemaVersion: "1", Status: githubinternal.StatusInspected, ReviewSHA256: review,
			Repository: githubinternal.Repository{
				Location:  githubinternal.Location{Kind: "personal"},
				Reference: githubinternal.Reference{Kind: "branch", Name: "release", Commit: commit},
				Commit:    commit,
			},
			Source: githubinternal.Source{ScenarioVersion: "1.0.0"},
			Plan: githubinternal.Plan{
				Target: "desktop", Platform: "linux", OS: "linux", Arch: "amd64",
				Builder: "vrooli scenario package", Packaging: "desktop-component",
				Signing: "separate-release-approval-or-bind", RequiresStartupProof: true,
			},
		},
		bindReceipt: receipt,
		stage: githubinternal.StageContent{
			SchemaVersion: "1", StageHandle: receipt.StageHandle,
			ExecutionReviewSHA256: review, Scenario: "desk", Version: "1.0.0",
			Target: "desktop", Platform: "linux",
			ArtifactSHA256: archiveSHA, ArtifactSizeBytes: int64(len(archive)),
			EntryName: "entry.signed.json", EntrySHA256: handlerHash(signed),
			StartupProof: true, EntrySigned: signed,
			ComponentArchiveBase64: base64.StdEncoding.EncodeToString(archive),
			Startup:                json.RawMessage(startupRaw),
		},
	}
	stateDir := t.TempDir()
	service := githubinternal.New(githubinternal.Config{
		Client: producer, Packages: handlerStore{dir: t.TempDir()}, StateDir: func(context.Context) (string, error) { return stateDir, nil },
	})
	_, handler := gitsourceconnect.NewGitSourceServiceHandler(NewConnectHandler(service))
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := gitsourceconnect.NewGitSourceServiceClient(http.DefaultClient, server.URL)
	ctx := context.Background()

	inspected, err := client.InspectGitSource(ctx, connect.NewRequest(&gitsourcev1.InspectGitSourceRequest{
		Target: "local", RepositoryKind: gitsourcev1.RepositoryKind_REPOSITORY_KIND_PERSONAL,
		Repository: "https://fixture.invalid/private.git", Scenario: "desk",
		BuildTarget: gitsourcev1.GitBuildTarget_GIT_BUILD_TARGET_DESKTOP, Platform: "linux",
	}))
	if err != nil {
		t.Fatalf("InspectGitSource: %v", err)
	}
	startup := string(startupRaw)
	bound, err := client.BindGitSource(ctx, connect.NewRequest(&gitsourcev1.BindGitSourceRequest{
		Target: "local", ReviewHandle: inspected.Msg.GetReviewHandle(),
		EntrySignedJson: string(signed), ComponentArchiveBase64: base64.StdEncoding.EncodeToString(archive),
		StartupJson: &startup,
	}))
	if err != nil {
		t.Fatalf("BindGitSource desktop: %v", err)
	}
	if bound.Msg.GetStatus() != githubinternal.StatusArtifactVerified ||
		bound.Msg.GetPackageHandle() == "" || bound.Msg.GetArtifact().GetStartupProof() != true ||
		producer.bindRequest.Startup == nil ||
		strings.TrimSpace(string(producer.bindRequest.Startup)) != strings.TrimSpace(startup) {
		t.Fatalf("desktop bind transport = %+v request=%+v", bound.Msg, producer.bindRequest)
	}

	invalid, err := client.BindGitSource(ctx, connect.NewRequest(&gitsourcev1.BindGitSourceRequest{
		Target: "local", ReviewHandle: inspected.Msg.GetReviewHandle(),
		EntrySignedJson: string(signed), ComponentArchiveBase64: base64.StdEncoding.EncodeToString(archive),
		StartupJson: strPtr("{bad"),
	}))
	if err == nil || invalid != nil || connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("invalid startup proof = response %+v err %v", invalid, err)
	}
	oversize := strings.Repeat("x", 1<<20+1)
	invalid, err = client.BindGitSource(ctx, connect.NewRequest(&gitsourcev1.BindGitSourceRequest{
		Target: "local", ReviewHandle: inspected.Msg.GetReviewHandle(),
		EntrySignedJson: string(signed), ComponentArchiveBase64: base64.StdEncoding.EncodeToString(archive),
		StartupJson: &oversize,
	}))
	if err == nil || invalid != nil || connect.CodeOf(err) != connect.CodeInvalidArgument || !strings.Contains(err.Error(), "1 MB") {
		t.Fatalf("oversized startup proof = response %+v err %v", invalid, err)
	}

	packageInspect, err := client.InspectGitSource(ctx, connect.NewRequest(&gitsourcev1.InspectGitSourceRequest{
		Target: "local", RepositoryKind: gitsourcev1.RepositoryKind_REPOSITORY_KIND_PERSONAL,
		Repository: "https://fixture.invalid/private.git", Scenario: "desk",
		BuildTarget: gitsourcev1.GitBuildTarget_GIT_BUILD_TARGET_PACKAGE,
	}))
	if err != nil {
		t.Fatalf("InspectGitSource package: %v", err)
	}
	rejected, err := client.BindGitSource(ctx, connect.NewRequest(&gitsourcev1.BindGitSourceRequest{
		Target: "local", ReviewHandle: packageInspect.Msg.GetReviewHandle(),
		EntrySignedJson: string(signed), ComponentArchiveBase64: base64.StdEncoding.EncodeToString(archive),
		StartupJson: &startup,
	}))
	if err == nil || rejected != nil || connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("package startup proof = response %+v err %v", rejected, err)
	}
	producer.bindErr = &githubinternal.Error{Code: "failed_precondition", Message: "The built package did not pass signing or verification. Nothing was installed."}
	tampered, err := client.BindGitSource(ctx, connect.NewRequest(&gitsourcev1.BindGitSourceRequest{
		Target: "local", ReviewHandle: inspected.Msg.GetReviewHandle(),
		EntrySignedJson: string(signed), ComponentArchiveBase64: base64.StdEncoding.EncodeToString(archive),
		StartupJson: strPtr(`{"schema_version":2,"started":false}`),
	}))
	if err == nil || tampered != nil || connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("mismatched proof refusal = response %+v err %v", tampered, err)
	}
	producer.bindErr = nil
	producer.bindReceipt = githubinternal.Receipt{
		SchemaVersion: "1", Status: githubinternal.StatusStagedNeedsReleaseSigning,
		ExecutionReviewSHA256: review, Scenario: "desk", Version: "1.0.0", Target: "package",
		Repository: receipt.Repository,
		Artifact:   githubinternal.Artifact{Kind: "unsigned-app-package", Name: "component.tar.gz", SHA256: archiveSHA, SizeBytes: int64(len(archive)), EntryName: "entry.json", EntrySHA256: handlerHash(signed)},
		Isolation:  githubinternal.Isolation{Kind: "workspace-sandbox"},
	}
	producer.bindRequest = githubinternal.BindRequest{}
	packageBound, err := client.BindGitSource(ctx, connect.NewRequest(&gitsourcev1.BindGitSourceRequest{
		Target: "local", ReviewHandle: packageInspect.Msg.GetReviewHandle(),
		EntrySignedJson: string(signed), ComponentArchiveBase64: base64.StdEncoding.EncodeToString(archive),
	}))
	if err != nil {
		t.Fatalf("BindGitSource package: %v", err)
	}
	if packageBound.Msg.GetStatus() != githubinternal.StatusStagedNeedsReleaseSigning || producer.bindRequest.Startup != nil {
		t.Fatalf("package bind behavior changed: response=%+v request=%+v", packageBound.Msg, producer.bindRequest)
	}
}

func strPtr(value string) *string { return &value }
