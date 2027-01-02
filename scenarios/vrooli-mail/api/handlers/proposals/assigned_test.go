package proposals

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals"
	"vrooli-mail/internal/communication"
)

type assignedFixture struct{ called string }

func (*assignedFixture) Get(context.Context, string, string) (communication.FollowUp, error) {
	return communication.FollowUp{}, nil
}
func (f *assignedFixture) List(context.Context, string, string, int) ([]communication.FollowUpEntry, string, error) {
	f.called = "all"
	return nil, "", nil
}
func (f *assignedFixture) ListAssigned(context.Context, string, string, int) ([]communication.FollowUpEntry, string, error) {
	f.called = "assigned"
	return nil, "next", nil
}

func TestFollowUpTransportUsesAssignedFilterAndPreservesCursor(t *testing.T) {
	f := &assignedFixture{}
	h := Handler{FollowUp: f}
	r, err := h.ListFollowUps(context.Background(), connect.NewRequest(&pb.ListFollowUpsRequest{AccountId: "account", AssignedToMe: true}))
	if err != nil || f.called != "assigned" || r.Msg.NextCommandId != "next" || len(r.Msg.Entries) != 0 {
		t.Fatalf("assigned response %+v called=%s err=%v", r, f.called, err)
	}
}
