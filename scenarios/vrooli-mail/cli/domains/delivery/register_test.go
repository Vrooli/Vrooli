package delivery

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	"github.com/vrooli/cli-core/cliutil"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals"
	proposalsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals/proposals_v1connect"
)

type fixture struct {
	proposalsconnect.UnimplementedProposalsServiceHandler
	sent      *pb.SendApprovedRequest
	recovered *pb.ReconcileSendRequest
	follow    *pb.GetFollowUpRequest
	list      *pb.ListFollowUpsRequest
	wait      *pb.CreateReplyWaitRequest
	status    *pb.GetReplyWaitRequest
	count     int64
	calls     int
	fail      bool
}

func (f *fixture) CreateReplyWait(_ context.Context, r *connect.Request[pb.CreateReplyWaitRequest]) (*connect.Response[pb.CreateReplyWaitResponse], error) {
	f.wait = r.Msg
	return connect.NewResponse(&pb.CreateReplyWaitResponse{Handle: strings.Repeat("a", 64), ExpiresAtUnix: r.Msg.ExpiresAtUnix}), nil
}
func (f *fixture) GetReplyWait(_ context.Context, r *connect.Request[pb.GetReplyWaitRequest]) (*connect.Response[pb.GetReplyWaitResponse], error) {
	f.status = r.Msg
	return connect.NewResponse(&pb.GetReplyWaitResponse{PossibleReplyCount: f.count, ExpiresAtUnix: time.Now().Add(time.Hour).Unix()}), nil
}

func (f *fixture) ListFollowUps(_ context.Context, r *connect.Request[pb.ListFollowUpsRequest]) (*connect.Response[pb.ListFollowUpsResponse], error) {
	f.list = r.Msg
	return connect.NewResponse(&pb.ListFollowUpsResponse{Entries: []*pb.FollowUpEntry{{CommandId: "stable", FollowUp: &pb.GetFollowUpResponse{Owner: "owner", ProviderThreadId: "thread"}}}}), nil
}

func (f *fixture) GetFollowUp(_ context.Context, r *connect.Request[pb.GetFollowUpRequest]) (*connect.Response[pb.GetFollowUpResponse], error) {
	f.follow = r.Msg
	return connect.NewResponse(&pb.GetFollowUpResponse{ProviderThreadId: "thread", Owner: "owner", OnReply: "Review", OnSilence: "Wait"}), nil
}

func (f *fixture) SendApproved(_ context.Context, r *connect.Request[pb.SendApprovedRequest]) (*connect.Response[pb.SendApprovedResponse], error) {
	f.sent = r.Msg
	f.calls++
	if f.fail {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("uncertain"))
	}
	return connect.NewResponse(&pb.SendApprovedResponse{ProviderMessageId: "synthetic-message", ProviderThreadId: "synthetic-thread"}), nil
}
func (f *fixture) ReconcileSend(_ context.Context, r *connect.Request[pb.ReconcileSendRequest]) (*connect.Response[pb.ReconcileSendResponse], error) {
	f.recovered = r.Msg
	return connect.NewResponse(&pb.ReconcileSendResponse{ProviderMessageId: "synthetic-message", ProviderThreadId: "synthetic-thread"}), nil
}
func TestDeliveryCommandsUseStableIDsAndNeverRetryAutomatically(t *testing.T) {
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
		t.Fatalf("missing %s", name)
		return "", nil
	}
	f.fail = true
	_, err = run("send-approved", "--account", "account", "--proposal", "proposal", "--command", "stable")
	if err == nil || !strings.Contains(err.Error(), "reconcile") || f.calls != 1 || f.sent.CommandId != "stable" || f.sent.ProposalId != "proposal" {
		t.Fatalf("uncertain err=%v fixture=%+v", err, f)
	}
	_, err = run("reconcile", "--account", "account", "--command", "stable")
	if err != nil || f.recovered == nil || f.recovered.CommandId != "stable" || f.calls != 1 {
		t.Fatalf("recovery err=%v fixture=%+v", err, f)
	}
	_, err = run("follow-up", "--account", "account", "--command", "stable")
	if err != nil || f.follow == nil || f.follow.AccountId != "account" || f.follow.CommandId != "stable" || f.calls != 1 {
		t.Fatalf("follow-up err=%v fixture=%+v", err, f)
	}
	_, err = run("follow-ups", "--account", "account", "--after", "prior", "--mine")
	if err != nil || f.list == nil || f.list.AccountId != "account" || f.list.AfterCommandId != "prior" || !f.list.AssignedToMe || f.calls != 1 {
		t.Fatalf("list err=%v fixture=%+v", err, f)
	}
	expires := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	output, err := run("create-reply-wait", "--account", "account", "--command", "stable", "--request", "retry-id", "--expires-at", expires.Format(time.RFC3339))
	if err != nil || f.wait == nil || f.wait.RequestId != "retry-id" || f.wait.CommandId != "stable" || f.wait.ExpiresAtUnix != expires.Unix() || !strings.Contains(output, strings.Repeat("a", 64)) {
		t.Fatalf("create wait output=%q err=%v fixture=%+v", output, err, f)
	}
	f.count = 1
	output, err = run("reply-wait-status", "--handle", strings.Repeat("a", 64))
	if err != nil || f.status == nil || f.status.Handle != strings.Repeat("a", 64) || !strings.Contains(output, "unverified") {
		t.Fatalf("wait status output=%q err=%v fixture=%+v", output, err, f)
	}
	f.count = 0
	oldPark := parkForAwait
	defer func() { parkForAwait = oldPark }()
	var park cliutil.ParkRequest
	parkForAwait = func(in cliutil.ParkRequest) (*cliutil.ParkResult, bool, error) {
		park = in
		return &cliutil.ParkResult{Message: "parked"}, true, nil
	}
	output, err = run("await-reply", "--handle", strings.Repeat("a", 64))
	if err != nil || park.Producer != "vrooli-mail-reply" || park.Key != strings.Repeat("a", 64) || park.Deadline.IsZero() || !strings.Contains(output, "parked") {
		t.Fatalf("park output=%q err=%v request=%+v", output, err, park)
	}
	f.fail = false
	_, err = run("send-approved", "--account", "account", "--proposal", "proposal", "--command", "other")
	if err != nil || f.calls != 2 || f.sent.CommandId != "other" {
		t.Fatalf("success err=%v fixture=%+v", err, f)
	}
}
