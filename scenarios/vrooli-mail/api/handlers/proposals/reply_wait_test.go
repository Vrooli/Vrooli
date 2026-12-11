package proposals

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals"
	proposalsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals/proposals_v1connect"
	"vrooli-mail/internal/replyawait"
)

type waitTransportFixture struct {
	handle, run string
	err         error
}

func (*waitTransportFixture) Create(context.Context, string, string, string, time.Time) (replyawait.Wait, error) {
	return replyawait.Wait{}, errors.New("not used")
}
func (*waitTransportFixture) Status(context.Context, string) (replyawait.Wait, error) {
	return replyawait.Wait{}, errors.New("not used")
}
func (f *waitTransportFixture) StatusForRun(_ context.Context, handle, run string) (replyawait.Wait, error) {
	f.handle, f.run = handle, run
	if f.err != nil {
		return replyawait.Wait{}, f.err
	}
	return replyawait.Wait{PossibleReplyCount: 2, ExpiresAt: time.Unix(1900000000, 0)}, nil
}
func TestManagerReplyWaitTransportPreservesRunAndHidesFailures(t *testing.T) {
	f := &waitTransportFixture{}
	_, handler := proposalsconnect.NewProposalsServiceHandler(Handler{ReplyWait: f})
	server := httptest.NewServer(handler)
	defer server.Close()
	client := proposalsconnect.NewProposalsServiceClient(server.Client(), server.URL)
	request := func() *connect.Request[pb.GetReplyWaitForRunRequest] {
		return connect.NewRequest(&pb.GetReplyWaitForRunRequest{Handle: "opaque", RunId: "run"})
	}
	result, err := client.GetReplyWaitForRun(context.Background(), request())
	if err != nil || result.Msg.PossibleReplyCount != 2 || result.Msg.ExpiresAtUnix != 1900000000 || f.handle != "opaque" || f.run != "run" {
		t.Fatalf("result=%+v err=%v fixture=%+v", result, err, f)
	}
	f.err = errors.New("sensitive binding details")
	_, err = client.GetReplyWaitForRun(context.Background(), request())
	if connect.CodeOf(err) != connect.CodePermissionDenied || strings.Contains(err.Error(), "sensitive") {
		t.Fatalf("err=%v", err)
	}
}
