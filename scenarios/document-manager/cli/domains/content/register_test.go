package content

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	contentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/document-manager/v1/contentaccess"
	contentconnect "github.com/vrooli/vrooli/packages/proto/gen/go/document-manager/v1/contentaccess/contentaccess_v1connect"
)

type fixture struct {
	contentconnect.UnimplementedContentAccessServiceHandler
	ingest   *contentv1.IngestOwnedRequest
	delegate *contentv1.DelegateReadRequest
	revoke   *contentv1.RevokeReadRequest
}

func (f *fixture) IngestOwned(_ context.Context, r *connect.Request[contentv1.IngestOwnedRequest]) (*connect.Response[contentv1.IngestOwnedResponse], error) {
	f.ingest = r.Msg
	return connect.NewResponse(&contentv1.IngestOwnedResponse{DocumentId: "doc-1", ContentSha256: "fixture-hash", MediaType: "text/plain"}), nil
}
func (f *fixture) DelegateRead(_ context.Context, r *connect.Request[contentv1.DelegateReadRequest]) (*connect.Response[contentv1.DelegateReadResponse], error) {
	f.delegate = r.Msg
	return connect.NewResponse(&contentv1.DelegateReadResponse{}), nil
}
func (f *fixture) RevokeRead(_ context.Context, r *connect.Request[contentv1.RevokeReadRequest]) (*connect.Response[contentv1.RevokeReadResponse], error) {
	f.revoke = r.Msg
	return connect.NewResponse(&contentv1.RevokeReadResponse{}), nil
}
func TestCommandsUploadAndManageOneAgentRun(t *testing.T) {
	f := &fixture{}
	_, handler := contentconnect.NewContentAccessServiceHandler(f)
	server := httptest.NewServer(handler)
	defer server.Close()
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "document-content-test", DefaultAPIBase: server.URL, APIPrefix: "/", ConfigDirEnvVars: []string{"DOCUMENT_CONTENT_TEST_CONFIG_DIR"}})
	if err != nil {
		t.Fatal(err)
	}
	core.APIOverride = server.URL
	manifest, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	group, err := Register(core, manifest)
	if err != nil {
		t.Fatal(err)
	}
	run := func(name string, args ...string) (string, error) {
		for _, cmd := range group.Subcommands {
			if cmd.Name == name {
				var output strings.Builder
				ctx, err := cliapp.NewTestRunContextFromArgs(cmd.Args, args, core, &output, nil)
				if err != nil {
					return "", err
				}
				err = cmd.RunCtx(ctx)
				return output.String(), err
			}
		}
		t.Fatalf("missing command %s", name)
		return "", nil
	}
	file := filepath.Join(t.TempDir(), "evidence.txt")
	if err = os.WriteFile(file, []byte("synthetic original"), 0600); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	output, err := run("ingest-owned", "--file", file, "--expires-at", until)
	if err != nil {
		t.Fatal(err)
	}
	if f.ingest == nil || string(f.ingest.Content) != "synthetic original" || f.ingest.SourceName != "evidence.txt" || !strings.Contains(output, "doc-1") || strings.Contains(output, "synthetic original") {
		t.Fatalf("ingest=%+v output=%q", f.ingest, output)
	}
	_, err = run("delegate-read", "--document", "doc-1", "--run", "run-1", "--expires-at", until)
	if err != nil || f.delegate == nil || f.delegate.DocumentId != "doc-1" || f.delegate.AgentRunId != "run-1" {
		t.Fatalf("delegation=%+v %v", f.delegate, err)
	}
	_, err = run("revoke-read", "--document", "doc-1", "--run", "run-1")
	if err != nil || f.revoke == nil || f.revoke.AgentRunId != "run-1" {
		t.Fatalf("revocation=%+v %v", f.revoke, err)
	}
	f.delegate = nil
	if _, err = run("delegate-read", "--document", "doc-1", "--run", "run-1", "--expires-at", "yesterday"); err == nil || f.delegate != nil {
		t.Fatal("invalid expiry reached service")
	}
}
