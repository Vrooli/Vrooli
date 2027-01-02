package rpc

import (
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	jobs "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
)

func TestUnaryBoundary(t *testing.T) {
	request := &jobs.GetJobRequest{Id: "one"}
	result := &jobs.GetJobResponse{Job: &jobs.Job{Id: "one"}}
	for _, tc := range []struct {
		name    string
		resp    *connect.Response[jobs.GetJobResponse]
		failure error
		want    string
	}{
		{"typed", connect.NewResponse(result), nil, ""},
		{"missing", nil, nil, "no response"},
		{"empty", new(connect.Response[jobs.GetJobResponse]), nil, "no response"},
		{"refused", nil, connect.NewError(connect.CodePermissionDenied, errors.New("owner only")), "owner only"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			send := func(_ context.Context, r *connect.Request[jobs.GetJobRequest]) (*connect.Response[jobs.GetJobResponse], error) {
				if r.Msg != request {
					t.Fatal("unary helper changed the request")
				}
				return tc.resp, tc.failure
			}
			got, err := Call("get one", send, request)
			if tc.want == "" {
				if err != nil || got != result {
					t.Fatalf("got %v, %v", got, err)
				}
			} else if got != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, %v", got, err)
			}
		})
	}
}
