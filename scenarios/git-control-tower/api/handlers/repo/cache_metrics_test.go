package repo

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	repov1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/repo"
)

func TestGetRepoStatusCacheMetricsDelegatesToSensor(t *testing.T) {
	want := &repov1.GetRepoStatusCacheMetricsResponse{Requests: 12, FreshHits: 8, SharedLoadRequests: 3}
	server := &Server{getRepoStatusCacheMetrics: func(_ context.Context, request *repov1.GetRepoStatusCacheMetricsRequest) (*repov1.GetRepoStatusCacheMetricsResponse, error) {
		if request == nil {
			t.Fatal("request was nil")
		}
		return want, nil
	}}
	got, err := server.GetRepoStatusCacheMetrics(context.Background(), connect.NewRequest(&repov1.GetRepoStatusCacheMetricsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if got.Msg.GetRequests() != 12 || got.Msg.GetFreshHits() != 8 || got.Msg.GetSharedLoadRequests() != 3 {
		t.Fatalf("unexpected cache metrics: %+v", got.Msg)
	}
}
