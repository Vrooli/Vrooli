package review

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	proposals "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals"
	proposalsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals/proposals_v1connect"
)

type fixture struct {
	proposalsconnect.UnimplementedProposalsServiceHandler
	request   *proposals.RequestReviewRequest
	reconcile *proposals.ReconcileReviewRequest
}

func (f *fixture) RequestReview(_ context.Context, r *connect.Request[proposals.RequestReviewRequest]) (*connect.Response[proposals.RequestReviewResponse], error) {
	f.request = r.Msg
	return connect.NewResponse(&proposals.RequestReviewResponse{AskId: "ask", Usable: true}), nil
}
func (f *fixture) ReconcileReview(_ context.Context, r *connect.Request[proposals.ReconcileReviewRequest]) (*connect.Response[proposals.RequestReviewResponse], error) {
	f.reconcile = r.Msg
	return connect.NewResponse(&proposals.RequestReviewResponse{AskId: "ask", Usable: true}), nil
}

func TestCommandsCarryReviewFileAndStableReference(t *testing.T) {
	f := &fixture{}
	path, handler := proposalsconnect.NewProposalsServiceHandler(f)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	core := cliapptest.NewTestApp(t, mux)
	manifest, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	group, err := Register(core, manifest)
	if err != nil {
		t.Fatal(err)
	}
	run := func(name string, args ...string) error {
		for _, cmd := range group.Subcommands {
			if cmd.Name == name {
				var output strings.Builder
				ctx, err := cliapp.NewTestRunContextFromArgs(cmd.Args, args, core, &output, nil)
				if err != nil {
					return err
				}
				return cmd.RunCtx(ctx)
			}
		}
		t.Fatalf("missing %s", name)
		return nil
	}
	requestFile := filepath.Join(t.TempDir(), "request.json")
	data := `{"accountId":"account","draftId":"draft","draftRevision":"4","proposalId":"stable","question":"Send?","reviewFiles":[{"name":"Product","ref":"document-1","sha256":"` + strings.Repeat("a", 64) + `"}]}`
	if err = os.WriteFile(requestFile, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err = run("request", "--request-file", requestFile); err != nil {
		t.Fatal(err)
	}
	if f.request == nil || f.request.ProposalId != "stable" || f.request.DraftRevision != 4 || len(f.request.ReviewFiles) != 1 || f.request.ReviewFiles[0].Ref != "document-1" {
		t.Fatalf("unexpected request: %+v", f.request)
	}
	if err = run("reconcile", "--account", "account", "--proposal", "stable"); err != nil {
		t.Fatal(err)
	}
	if f.reconcile == nil || f.reconcile.AccountId != "account" || f.reconcile.ProposalId != "stable" {
		t.Fatalf("unexpected recovery: %+v", f.reconcile)
	}
}

func TestReadRequestRejectsMissingStableIDAndUnknownFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "request.json")
	for _, content := range []string{`{"accountId":"a","draftId":"d","draftRevision":"1"}`, `{"accountId":"a","draftId":"d","draftRevision":"1","proposalId":"p","typo":1}`} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readRequest(path); err == nil {
			t.Fatal("invalid request accepted")
		}
	}
}
