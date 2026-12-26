package release

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"git-control-tower/cli/internal/callerheader"
	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/release"
	"github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/release/release_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

type recordingDesk struct {
	release_v1connect.UnimplementedReleaseDeskServiceHandler
	calls  []string
	caller string
	start  *v1.StartAreaSummariesRequest
	edit   *v1.EditSectionRequest
}

func (r *recordingDesk) desk(name string, h http.Header) *v1.ReleaseDesk {
	r.calls = append(r.calls, name)
	r.caller = h.Get("X-Vrooli-Caller")
	return &v1.ReleaseDesk{Id: "desk-1", RepositoryId: "7", Revision: 3,
		Base: &v1.ReleaseRefPin{Ref: "master", Commit: "aaaaaaaaaaaa"}, Head: &v1.ReleaseRefPin{Ref: "agi", Commit: "bbbbbbbbbbbb"},
		Totals: &v1.ReleaseTotals{Commits: 4, Areas: 3, NewAreas: 1, ChangedAreas: 1, RemovedAreas: 1}}
}

func (r *recordingDesk) OpenDesk(_ context.Context, req *connect.Request[v1.OpenDeskRequest]) (*connect.Response[v1.ReleaseDesk], error) {
	return connect.NewResponse(r.desk("open:"+req.Msg.GetBaseRef()+"<-"+req.Msg.GetHeadRef(), req.Header())), nil
}

func (r *recordingDesk) StartAreaSummaries(_ context.Context, req *connect.Request[v1.StartAreaSummariesRequest]) (*connect.Response[v1.ReleaseDesk], error) {
	r.start = req.Msg
	return connect.NewResponse(r.desk("start", req.Header())), nil
}

func (r *recordingDesk) EditSection(_ context.Context, req *connect.Request[v1.EditSectionRequest]) (*connect.Response[v1.ReleaseDesk], error) {
	r.edit = req.Msg
	return connect.NewResponse(r.desk("edit", req.Header())), nil
}

func (r *recordingDesk) GetHandoff(_ context.Context, req *connect.Request[v1.GetDeskRequest]) (*connect.Response[v1.ReleaseHandoff], error) {
	r.calls = append(r.calls, "handoff")
	return connect.NewResponse(&v1.ReleaseHandoff{Title: "Vrooli v0.2.0", CopyUnlocked: false, CopyLockedReason: "1 privacy finding is open", ReleasePath: "docs/releases/v0.2.0.md",
		Privacy: &v1.ReleasePrivacy{Open: 1}, GithubPublish: &v1.PublishCapability{State: "locked", Reason: "No GitHub connection; copy the text instead."}}), nil
}

func manifest(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func fixture(t *testing.T) (*recordingDesk, cliapp.SubcommandGroup) {
	t.Helper()
	owner := &recordingDesk{}
	path, handler := release_v1connect.NewReleaseDeskServiceHandler(owner)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	before := clientFactory
	t.Cleanup(func() { clientFactory = before })
	clientFactory = func(*cliapp.ScenarioApp) release_v1connect.ReleaseDeskServiceClient {
		return release_v1connect.NewReleaseDeskServiceClient(server.Client(), server.URL, connect.WithInterceptors(callerheader.New()))
	}
	group, err := Register(nil, manifest(t))
	if err != nil {
		t.Fatal(err)
	}
	return owner, group
}

func invoke(t *testing.T, group cliapp.SubcommandGroup, name string, args ...string) (string, error) {
	t.Helper()
	for _, command := range group.Subcommands {
		if command.Name == name {
			out := &bytes.Buffer{}
			ctx, err := cliapp.NewTestRunContextFromArgs(command.Args, args, nil, out, out)
			if err != nil {
				return out.String(), err
			}
			err = command.RunCtx(ctx)
			return out.String(), err
		}
	}
	t.Fatalf("unknown command %q", name)
	return "", nil
}

func TestReleaseManifestCoversTypedService(t *testing.T) {
	cliapp.RequireProtoServiceCoverage(t, manifest(t), v1.File_git_control_tower_v1_release_release_proto, "ReleaseDeskService")
}

func TestReleaseGroupHasNoFileWritingOrPublishingCommand(t *testing.T) {
	_, group := fixture(t)
	for _, command := range group.Subcommands {
		for _, forbidden := range []string{"save", "publish", "push", "merge", "commit"} {
			if strings.Contains(command.Name, forbidden) {
				t.Fatalf("release command %q must not exist; saving and publishing stay human UI actions", command.Name)
			}
		}
	}
	m, err := cliapp.ParseManifest(manifest(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, command := range m.FindGroup("release").Commands {
		if command.Binding.Method == "SaveReleaseFile" {
			t.Fatal("SaveReleaseFile must stay omitted from the CLI")
		}
	}
}

func TestReleaseOpenAndSummarizeUseTypedCallerTransport(t *testing.T) {
	owner, group := fixture(t)
	out, err := invoke(t, group, "open", "--repo-id", "7", "--base", "master", "--head", "agi", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var desk v1.ReleaseDesk
	if err := protojson.Unmarshal([]byte(out), &desk); err != nil || desk.GetId() != "desk-1" {
		t.Fatalf("typed desk not returned: %v %s", err, out)
	}
	if owner.calls[0] != "open:master<-agi" || owner.caller == "" {
		t.Fatalf("open lost refs or caller attribution: %v caller=%q", owner.calls, owner.caller)
	}
	if _, err := invoke(t, group, "summarize", "--repo-id", "7", "--desk", "desk-1", "--request-key", "k1", "--tier", "strong", "--area", "scenarios/a", "--area", "scenarios/b"); err != nil {
		t.Fatal(err)
	}
	if owner.start.GetTier() != "strong" || strings.Join(owner.start.GetAreaKeys(), ",") != "scenarios/a,scenarios/b" || owner.start.GetRequestKey() != "k1" {
		t.Fatalf("summarize request lost fields: %+v", owner.start)
	}
}

func TestReleaseCommandsRejectInvalidInputBeforeCalling(t *testing.T) {
	owner, group := fixture(t)
	cases := [][]string{
		{"summarize", "--desk", "d", "--request-key", "k", "--tier", "premium"},
		{"summarize", "--desk", "d"},
		{"privacy", "--desk", "d", "--finding", "f", "--action", "ignore"},
		{"edit", "--desk", "d", "--revision", "abc", "--section", "s"},
		{"evidence", "--desk", "d", "--area", "a", "--kind", "blobs"},
	}
	for _, c := range cases {
		if _, err := invoke(t, group, c[0], c[1:]...); err == nil {
			t.Fatalf("invalid input accepted: %v", c)
		}
	}
	if len(owner.calls) != 0 {
		t.Fatalf("invalid input reached the server: %v", owner.calls)
	}
}

func TestReleaseEditCarriesRevisionAndTitleOnly(t *testing.T) {
	owner, group := fixture(t)
	if _, err := invoke(t, group, "edit", "--desk", "desk-1", "--title-only", "--title", "Vrooli v0.2.0: steadier", "--revision", "3"); err != nil {
		t.Fatal(err)
	}
	if !owner.edit.GetTitleOnly() || owner.edit.GetExpectedRevision() != 3 || owner.edit.GetTitle() != "Vrooli v0.2.0: steadier" {
		t.Fatalf("edit request lost fields: %+v", owner.edit)
	}
}

func TestReleaseHandoffReportsLockedCopyWithoutBody(t *testing.T) {
	_, group := fixture(t)
	out, err := invoke(t, group, "handoff", "--desk", "desk-1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "1 privacy finding is open") || !strings.Contains(out, "human action") {
		t.Fatalf("locked handoff not explained: %s", out)
	}
}
