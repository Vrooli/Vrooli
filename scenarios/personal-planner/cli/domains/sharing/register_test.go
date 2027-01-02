package sharing

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/sharing"
	c "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/sharing/sharing_v1connect"
	"google.golang.org/protobuf/proto"
)

type sharingClient struct {
	c.SharingServiceClient
	list func() *v.ListOwnerGrantsResponse
}

func (s sharingClient) ListOwnerGrants(context.Context, *connect.Request[v.ListOwnerGrantsRequest]) (*connect.Response[v.ListOwnerGrantsResponse], error) {
	return connect.NewResponse(s.list()), nil
}

func TestShareListReportsAtCompletionAndKeepsRevocation(t *testing.T) {
	expiry := time.Date(2030, 11, 12, 14, 30, 0, 0, time.UTC)
	clock := expiry.Add(-time.Second)
	stamp := expiry.Unix()
	h := handlers{
		now: func() time.Time { return clock },
		owner: sharingClient{list: func() *v.ListOwnerGrantsResponse {
			clock = expiry // The RPC finishes at the exact expiry second.
			return &v.ListOwnerGrantsResponse{Grants: []*v.ShareGrant{
				{GrantId: "at-boundary", Draft: &v.ShareDraft{ExpiresAtUnixSeconds: stamp}},
				{GrantId: "revoked", Draft: &v.ShareDraft{ExpiresAtUnixSeconds: stamp - 1}, RevokedAtUnixSeconds: proto.Int64(stamp - 10)},
				{GrantId: "active", Draft: &v.ShareDraft{ExpiresAtUnixSeconds: stamp + 1}},
			}}
		}},
	}
	out, err := h.list(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{}))
	require.NoError(t, err)
	report := h.listReport(nil, out)
	require.Equal(t, []string{
		"at-boundary · expired · expires 2030-11-12T14:30:00Z",
		"revoked · revoked · expires 2030-11-12T14:29:59Z",
		"active · active · expires 2030-11-12T14:30:01Z",
	}, report.Results)
}

func TestShareDraftInput(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "draft.json")
	_, err := loadDraft(dir)
	require.ErrorContains(t, err, "choose a regular file")
	_, err = loadDraft(path)
	require.ErrorContains(t, err, "open share draft")

	require.NoError(t, os.WriteFile(path, []byte(`{"recipient_code":"fixture-recipient","expires_at_unix_seconds":"123"}`), 0600))
	draft, err := loadDraft(path)
	require.NoError(t, err)
	require.Equal(t, "fixture-recipient", draft.GetRecipientCode())
	require.EqualValues(t, 123, draft.GetExpiresAtUnixSeconds())

	require.NoError(t, os.WriteFile(path, []byte(`{"expose_private_text":true}`), 0600))
	_, err = loadDraft(path)
	require.ErrorContains(t, err, "unknown field")

	require.NoError(t, os.Truncate(path, 192*1024+1))
	_, err = loadDraft(path)
	require.ErrorContains(t, err, "share draft exceeds")
}

type projectionFixture struct {
	c.SharingServiceClient
	c.SharedViewerServiceClient
	draft *v.ShareDraft
}

func (s *projectionFixture) PreviewProjection(_ context.Context, req *connect.Request[v.PreviewProjectionRequest]) (*connect.Response[v.PreviewProjectionResponse], error) {
	s.draft = req.Msg.GetDraft()
	return connect.NewResponse(&v.PreviewProjectionResponse{
		PreviewDigest: "reviewed-digest",
		Projection:    &v.ViewerProjection{Commitments: []*v.SharedCommitment{{Result: proto.String("Shared result")}}},
	}), nil
}

func (s *projectionFixture) CreateGrant(_ context.Context, req *connect.Request[v.CreateGrantRequest]) (*connect.Response[v.CreateGrantResponse], error) {
	if req.Msg.GetPreviewDigest() != "reviewed-digest" || !proto.Equal(req.Msg.GetDraft(), s.draft) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("preview changed"))
	}
	return connect.NewResponse(&v.CreateGrantResponse{Grant: &v.ShareGrant{GrantId: "share", OwnerCode: "owner"}}), nil
}

func (s *projectionFixture) ViewGrantedRecords(_ context.Context, req *connect.Request[v.ViewGrantedRecordsRequest]) (*connect.Response[v.ViewGrantedRecordsResponse], error) {
	if req.Msg.GetOwnerCode() != "owner" || req.Msg.GetGrantId() != "share" {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("share unavailable"))
	}
	return connect.NewResponse(&v.ViewGrantedRecordsResponse{
		Projection: &v.ViewerProjection{Commitments: []*v.SharedCommitment{{Result: proto.String("Shared result")}}},
	}), nil
}

func (s *projectionFixture) RevokeGrant(_ context.Context, req *connect.Request[v.RevokeGrantRequest]) (*connect.Response[v.RevokeGrantResponse], error) {
	return connect.NewResponse(&v.RevokeGrantResponse{Grant: &v.ShareGrant{GrantId: req.Msg.GetGrantId()}}), nil
}

func TestShareCommandsPreserveReviewedDraftAndProjectedFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "draft.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"recipient_code":"recipient-fixture"}`), 0600))
	fixture := &projectionFixture{}
	h := handlers{owner: fixture, viewer: fixture}
	schema := cliapp.ArgSchema{
		Flags:       []cliapp.Flag{{Name: "draft"}, {Name: "preview-digest"}},
		Positionals: []cliapp.Positional{{Name: "owner-code"}, {Name: "grant-id"}},
	}
	command := func(digest, ownerCode string) cliapp.RunContext {
		return cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
			Schema: schema, Flags: map[string]string{"draft": path, "preview-digest": digest},
			Positionals: map[string]string{"grant-id": "share", "owner-code": ownerCode},
		})
	}
	preview, err := h.preview(command("", ""))
	require.NoError(t, err)
	require.Equal(t, []string{"Preview digest reviewed-digest"}, previewReport(nil, preview).Summary)
	require.Equal(t, "recipient-fixture", fixture.draft.GetRecipientCode())

	_, err = h.create(command("stale-digest", ""))
	require.ErrorContains(t, err, "preview changed")
	grant, err := h.create(command(preview.GetPreviewDigest(), ""))
	require.NoError(t, err)
	require.Equal(t, []string{"Grant share. Owner code owner."}, createReport(nil, grant).Result)
	_, err = h.view(command("", "other-owner"))
	require.ErrorContains(t, err, "share unavailable")
	projection, err := h.view(command("", "owner"))
	require.NoError(t, err)
	lines := viewReport(nil, projection).Results
	require.Len(t, lines, 1)
	require.JSONEq(t, `{"result":"Shared result"}`, lines[0])
	revoke, err := h.revoke(command("", "owner"))
	require.NoError(t, err)
	require.Equal(t, []string{"Revoked grant share."}, revokeReport(nil, revoke).Result)
}
