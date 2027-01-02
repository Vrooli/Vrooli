package handlers

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"agent-manager/internal/identity"
	"agent-manager/internal/orchestration"
	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliutil"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
)

type reviewedApprovals struct {
	orchestration.ApprovalService
	requests                                []orchestration.ApproveRequest
	rejectID                                uuid.UUID
	rejectActor, rejectReason, rejectDigest string
}

func (a *reviewedApprovals) ApproveRun(_ context.Context, req orchestration.ApproveRequest) (*orchestration.ApproveResult, error) {
	a.requests = append(a.requests, req)
	return &orchestration.ApproveResult{Success: true, Applied: 2}, nil
}

func (a *reviewedApprovals) RejectRunWithExpectedPatch(_ context.Context, id uuid.UUID, actor, reason, expected string) error {
	a.rejectID, a.rejectActor, a.rejectReason, a.rejectDigest = id, actor, reason, expected
	return nil
}

func TestApproveReviewedRunRequiresExactPatchAndOperator(t *testing.T) {
	approvals := &reviewedApprovals{}
	h := New(orchestration.HandlerServices{
		ApprovalService: approvals,
		IdentityService: guardIdentityService{result: &orchestration.IdentityVerifyResult{Valid: true, Claims: &identity.Claims{RunID: uuid.New()}}},
	})
	_, handler := apiconnect.NewAgentManagerServiceHandler(NewAgentManagerConnectHandler(h))
	server := httptest.NewServer(handler)
	defer server.Close()
	client := apiconnect.NewAgentManagerServiceClient(server.Client(), server.URL)
	id, actor, expected := uuid.New(), "reviewer", strings.Repeat("e2", 32)
	request := func(digest string) *connect.Request[apipb.ApproveReviewedRunRequest] {
		return connect.NewRequest(&apipb.ApproveReviewedRunRequest{RunId: id.String(), Actor: &actor, ExpectedPatchSha256: digest})
	}
	for _, bad := range []string{"", expected[1:], expected + "0", strings.Repeat("g", 64), strings.ToUpper(expected)} {
		_, err := client.ApproveReviewedRun(t.Context(), request(bad))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}
	unauthorized := request(expected)
	unauthorized.Header().Set(cliutil.HeaderAgentIdentityToken, "run-token")
	_, err := client.ApproveReviewedRun(t.Context(), unauthorized)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	require.Empty(t, approvals.requests)
	answer, err := client.ApproveReviewedRun(t.Context(), request(expected))
	require.NoError(t, err)
	require.True(t, answer.Msg.GetResult().GetSuccess())
	require.Equal(t, []orchestration.ApproveRequest{{RunID: id, Actor: actor, ExpectedPatchSHA256: expected}}, approvals.requests)
}

func TestRejectReviewedRunRequiresExactPatchAndOperator(t *testing.T) {
	approvals := &reviewedApprovals{}
	h := New(orchestration.HandlerServices{
		ApprovalService: approvals,
		IdentityService: guardIdentityService{result: &orchestration.IdentityVerifyResult{Valid: true, Claims: &identity.Claims{RunID: uuid.New()}}},
	})
	_, handler := apiconnect.NewAgentManagerServiceHandler(NewAgentManagerConnectHandler(h))
	server := httptest.NewServer(handler)
	defer server.Close()
	client := apiconnect.NewAgentManagerServiceClient(server.Client(), server.URL)
	id, actor, expected := uuid.New(), "reviewer", strings.Repeat("a", 64)
	request := func(digest string) *connect.Request[apipb.RejectReviewedRunRequest] {
		return connect.NewRequest(&apipb.RejectReviewedRunRequest{RunId: id.String(), Actor: &actor, ExpectedPatchSha256: digest, Reason: "Declined"})
	}
	_, err := client.RejectReviewedRun(t.Context(), request(""))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	unauthorized := request(expected)
	unauthorized.Header().Set(cliutil.HeaderAgentIdentityToken, "run-token")
	_, err = client.RejectReviewedRun(t.Context(), unauthorized)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	require.Equal(t, uuid.Nil, approvals.rejectID)
	answer, err := client.RejectReviewedRun(t.Context(), request(expected))
	require.NoError(t, err)
	require.Equal(t, "rejected", answer.Msg.GetStatus())
	require.Equal(t, id, approvals.rejectID)
	require.Equal(t, actor, approvals.rejectActor)
	require.Equal(t, "Declined", approvals.rejectReason)
	require.Equal(t, expected, approvals.rejectDigest)
}
