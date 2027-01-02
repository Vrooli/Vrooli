package release

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/releases"
	releasesv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/releases/releasesv1connect"

	"scenario-to-cloud/cli/internal/transport"
)

// fakeReleases answers the release surface from fixed data.
type fakeReleases struct {
	releasesv1connect.UnimplementedReleasesServiceHandler

	buildRequest *releasesv1.BuildReleaseRequest
	verifyDigest string
}

func (f *fakeReleases) BuildRelease(_ context.Context, req *connect.Request[releasesv1.BuildReleaseRequest]) (*connect.Response[releasesv1.BuildReleaseResponse], error) {
	f.buildRequest = req.Msg
	return connect.NewResponse(&releasesv1.BuildReleaseResponse{
		SchemaVersion: "1",
		Release: &releasesv1.Release{
			ReleaseDigest: "candidate-digest",
			Complete:      true,
			Inputs: &releasesv1.ReleaseInputs{
				Source: &releasesv1.ReleaseSource{Commit: "deadbeef", Snapshot: "pinned-git-commit"},
				Bundle: &releasesv1.ReleaseBundle{Sha256: "bundle-sha", SizeBytes: 7},
			},
		},
	}), nil
}

func (f *fakeReleases) GetRelease(_ context.Context, req *connect.Request[releasesv1.GetReleaseRequest]) (*connect.Response[releasesv1.GetReleaseResponse], error) {
	return connect.NewResponse(&releasesv1.GetReleaseResponse{
		SchemaVersion: "1",
		Release:       &releasesv1.Release{ReleaseDigest: req.Msg.GetReleaseDigest(), Complete: true, Inputs: &releasesv1.ReleaseInputs{Source: &releasesv1.ReleaseSource{Commit: "deadbeef", Dirty: true, DirtyPaths: 3}}},
	}), nil
}

func (f *fakeReleases) VerifyRelease(_ context.Context, req *connect.Request[releasesv1.VerifyReleaseRequest]) (*connect.Response[releasesv1.VerifyReleaseResponse], error) {
	f.verifyDigest = req.Msg.GetReleaseDigest()
	return connect.NewResponse(&releasesv1.VerifyReleaseResponse{
		SchemaVersion: "1",
		ReleaseDigest: req.Msg.GetReleaseDigest(),
		Verified:      true,
		Policy:        "development-local-unsigned",
		TrustMode:     "development-local",
		Checks: []*releasesv1.VerifyCheck{
			{Id: "complete", Status: "passed"},
			{Id: "bundle_sha256", Status: "passed"},
		},
	}), nil
}

func newReleaseClient(t *testing.T) (*Client, *fakeReleases) {
	t.Helper()
	fake := &fakeReleases{}
	path, handler := releasesv1connect.NewReleasesServiceHandler(fake)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return NewClient(transport.ForBaseURL(server.URL)), fake
}

func writeManifest(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cloud-manifest.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	return path
}

// A pinned build must send the source commit and the scenario id the server
// needs to check out an isolated clone. Dropping either silently produces a
// working-tree release that records source.dirty, which the reviewed candidate
// update then refuses.
func TestBuildSendsPinnedSourceIdentity(t *testing.T) {
	client, fake := newReleaseClient(t)
	manifestPath := writeManifest(t, `{"version":"1","environment":"production","scenario":{"id":"app"}}`)

	out := captureStdout(t, func() {
		if err := Run(client, []string{"build", manifestPath, "--source-revision", "deadbeef"}); err != nil {
			t.Fatalf("release build: %v", err)
		}
	})

	if got := fake.buildRequest.GetSourceCommit(); got != "deadbeef" {
		t.Errorf("source_commit = %q, want deadbeef", got)
	}
	if got := fake.buildRequest.GetScenarioId(); got != "app" {
		t.Errorf("scenario_id = %q, want app (defaulted from the manifest)", got)
	}
	if fake.buildRequest.GetManifest() != nil {
		t.Error("a pinned build must not send a workspace manifest: the server resolves it from the immutable checkout")
	}
	if !strings.Contains(out, "source dirty:         false") {
		t.Errorf("build output does not report a clean source:\n%s", out)
	}
	if !strings.Contains(out, "deployment update preview") {
		t.Errorf("build output does not hand off the reviewed candidate update:\n%s", out)
	}
}

// Without --source-revision the build reads the working tree in place. The
// command must say so before spending minutes on a bundle nobody can promote.
func TestBuildWarnsWhenSourceIsNotPinned(t *testing.T) {
	client, fake := newReleaseClient(t)
	manifestPath := writeManifest(t, `{"scenario":{"id":"app"}}`)

	out := captureStdout(t, func() {
		if err := Run(client, []string{"build", manifestPath}); err != nil {
			t.Fatalf("release build: %v", err)
		}
	})
	if !strings.Contains(out, "warning: no --source-revision") {
		t.Errorf("unpinned build did not warn:\n%s", out)
	}
	if fake.buildRequest.GetManifest() == nil {
		t.Error("an unpinned build must send the workspace manifest")
	}
}

// A pinned build refuses to guess: without a scenario it cannot resolve the
// pinned cloud manifest, and sending one is refused by the server.
func TestPinnedBuildRequiresAScenario(t *testing.T) {
	client, fake := newReleaseClient(t)
	if err := Run(client, []string{"build", "--source-revision", "deadbeef"}); err == nil {
		t.Fatal("pinned build without a scenario was accepted")
	}
	if fake.buildRequest != nil {
		t.Fatal("pinned build without a scenario reached the server")
	}
	manifestPath := writeManifest(t, `{"scenario":{"id":"app"}}`)
	if err := Run(client, []string{"build", manifestPath, "--source-revision", "deadbeef"}); err != nil {
		t.Fatalf("pinned build with a manifest naming the scenario: %v", err)
	}
}

// A dirty source is the state the reviewed candidate update refuses; the
// command must make it impossible to miss.
func TestGetReportsDirtySource(t *testing.T) {
	client, _ := newReleaseClient(t)
	out := captureStdout(t, func() {
		if err := Run(client, []string{"get", "candidate-digest"}); err != nil {
			t.Fatalf("release get: %v", err)
		}
	})
	if !strings.Contains(out, "source dirty:         true") || !strings.Contains(out, "3 path(s) differ") {
		t.Errorf("dirty release was not called out:\n%s", out)
	}
}

func TestVerifyReportsEveryCheck(t *testing.T) {
	client, fake := newReleaseClient(t)
	out := captureStdout(t, func() {
		if err := Run(client, []string{"verify", "candidate-digest"}); err != nil {
			t.Fatalf("release verify: %v", err)
		}
	})
	if fake.verifyDigest != "candidate-digest" {
		t.Errorf("verify digest = %q", fake.verifyDigest)
	}
	for _, want := range []string{"verified: true", "bundle_sha256", "development-local"} {
		if !strings.Contains(out, want) {
			t.Errorf("verify output missing %q:\n%s", want, out)
		}
	}
}

func TestCommandsRejectMissingArguments(t *testing.T) {
	client, _ := newReleaseClient(t)
	for _, args := range [][]string{{"get"}, {"verify"}, {"build"}, {"nope"}} {
		if err := Run(client, args); err == nil {
			t.Errorf("release accepted %v", args)
		}
	}
}

func captureStdout(t *testing.T, run func()) string {
	t.Helper()
	previous := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = writer
	done := make(chan string, 1)
	go func() {
		var sb strings.Builder
		buf := make([]byte, 4096)
		for {
			n, readErr := reader.Read(buf)
			if n > 0 {
				sb.WriteString(string(buf[:n]))
			}
			if readErr != nil {
				break
			}
		}
		done <- sb.String()
	}()
	run()
	os.Stdout = previous
	_ = writer.Close()
	out := <-done
	_ = reader.Close()
	return out
}
