package runaccess_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/nodereach/jobcase"
	runsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs"

	"vrooli-bridge/handlers/runaccess"
	runsH "vrooli-bridge/handlers/runs"
	auditmocks "vrooli-bridge/internal/audit/mocks"
	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/dispatch"
	"vrooli-bridge/internal/runs"
	"vrooli-bridge/internal/runs/mocks"
)

type target struct{ dispatch.TargetNode }

func (n *target) GetTarget(context.Context, string) (dispatch.TargetNode, error) {
	return n.TargetNode, nil
}

type revokeDuringWait struct {
	*mocks.FakeService
	node *target
}

func (s *revokeDuringWait) Wait(context.Context, string, time.Duration) (runs.Run, bool, error) {
	s.node.Revoked = true
	return s.GetRun, false, nil
}

func TestCaseRechecksAdmissionAndRequiresAudit(t *testing.T) {
	job := jobcase.Job{EnrollmentKeyDigest: jobcase.KeyDigest(make([]byte, 32)), NodeID: "win", OS: "windows", Arch: "amd64", RequestID: "r", Scenario: "vrooli", Verb: jobcase.Inventory, Args: []string{"--json"}, TimeoutSeconds: 30}
	until := time.Now().Add(time.Hour)
	scope, err := job.Scope("trial", until)
	require.NoError(t, err)
	ctx := auth.WithIdentity(t.Context(), auth.Identity{OwnerID: "trial", Kind: identity.ActorService, Scopes: []string{scope}, ExpiresAt: until})
	node := dispatch.TargetNode{ID: job.NodeID, EnrollmentKeyDigest: job.EnrollmentKeyDigest, OS: job.OS, Arch: job.Arch, Kind: "agent", Scopes: []string{"vrooli:read", "vrooli-bridge:read"}}
	run := runs.Run{ID: "u", OwnerID: "trial", RequestID: job.RequestID, RequestFingerprint: scope, NodeID: job.NodeID,
		Scenario: job.Scenario, Verb: job.Verb, Args: job.Args, TimeoutSeconds: job.TimeoutSeconds}
	svc := &revokeDuringWait{FakeService: &mocks.FakeService{GetRun: run}, node: &target{node}}
	access := &runaccess.Access{Runs: svc, Nodes: svc.node, Audit: &auditmocks.FakeSink{AppendErr: errors.New("unavailable")}}
	_, err = access.Check(ctx, run.ID)
	require.NoError(t, err)
	for _, change := range []func(){
		func() { svc.GetRun.RequestFingerprint = "legacy" },
		func() { svc.GetRun.Args = []string{"--other"} },
		func() { svc.GetRun.OwnerID = "someone-else" },
		func() { svc.node.Scopes = []string{"vrooli:read"} },
		func() { svc.node.Arch = "arm64" },
		func() { svc.node.EnrollmentGeneration++ },
		func() { svc.node.EnrollmentKeyDigest = "rotated" },
	} {
		change()
		_, err = access.Check(ctx, run.ID)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		svc.GetRun, svc.node.TargetNode = run, node
	}
	h := runsH.NewConnectHandler(runsH.Deps{Service: svc, Cases: access})
	_, err = h.AbortRun(ctx, connect.NewRequest(&runsv1.AbortRunRequest{Id: run.ID}))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	require.Empty(t, svc.AbortIDs, "a missing audit write cannot authorize cancellation")
	reply, err := h.WaitRun(ctx, connect.NewRequest(&runsv1.WaitRunRequest{Id: run.ID, TimeoutSeconds: 1}))
	require.True(t, svc.node.Revoked)
	require.Nil(t, reply)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}
