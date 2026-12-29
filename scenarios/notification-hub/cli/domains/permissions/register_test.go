package permissions

import (
	"context"
	"io"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/permissions"
	connectv1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/permissions/permissionsv1connect"
)

type proposalClient struct {
	connectv1.PermissionPolicyServiceClient
	reads    int
	proposal *v1.RequestPermissionChangeRequest
}

func (c *proposalClient) GetPolicy(context.Context, *connect.Request[v1.GetPolicyRequest]) (*connect.Response[v1.GetPolicyResponse], error) {
	c.reads++
	return connect.NewResponse(&v1.GetPolicyResponse{Policy: &v1.PermissionPolicy{Revision: 7}}), nil
}
func (c *proposalClient) RequestChange(_ context.Context, r *connect.Request[v1.RequestPermissionChangeRequest]) (*connect.Response[v1.RequestPermissionChangeResponse], error) {
	c.proposal = r.Msg
	return connect.NewResponse(&v1.RequestPermissionChangeResponse{AskId: "approval"}), nil
}

func TestTwoWeekProposal(t *testing.T) {
	for _, tc := range []struct {
		revision string
		reads    int
		want     int64
	}{{"", 1, 7}, {"8", 0, 8}} {
		c := &proposalClient{}
		s := service{client: c}
		ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
			Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "grant", Repeated: true}, {Name: "suspend-seconds"}, {Name: "reason"}, {Name: "request-id"}, {Name: "expected-revision"}}},
			Flags:  map[string]string{"suspend-seconds": "1209600", "reason": "testing", "request-id": "dd56ab28-4324-4e4b-8395-12bd0e7712a0", "expected-revision": tc.revision}, Stdout: io.Discard})
		if err := s.propose(ctx); err != nil {
			t.Fatal(err)
		}
		if c.reads != tc.reads || c.proposal.GetExpectedRevision() != tc.want || c.proposal.GetSuspendedForSeconds() != 14*86400 || len(c.proposal.GetChanges()) != 0 {
			t.Fatalf("reads=%d proposal=%v", c.reads, c.proposal)
		}
	}
}
