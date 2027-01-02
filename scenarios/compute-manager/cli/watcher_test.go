package main

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	watchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch"
	watchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch/watch_v1connect"
)

type watchServer struct {
	watchconnect.UnimplementedWatchServiceHandler
	asked []string
}

func (s *watchServer) ChooseWatcher(_ context.Context, r *connect.Request[watchv1.ChooseWatcherRequest]) (*connect.Response[watchv1.ChooseWatcherResponse], error) {
	s.asked = append(s.asked, r.Msg.GetComputerId())
	return connect.NewResponse(&watchv1.ChooseWatcherResponse{Watcher: &watchv1.Watcher{State: watchv1.WatchState_WATCH_STATE_NONE}}), nil
}

func TestChoosingNamesAComputerAndRemovingNamesNone(t *testing.T) {
	server := &watchServer{}
	c := serve(watchconnect.NewWatchServiceHandler(server))(t)
	c.says([]string{"watcher", "choose", "node:attic"}, "Nothing keeps watch")
	c.says([]string{"watcher", "remove"}, "Nothing keeps watch")
	if len(server.asked) != 2 || server.asked[0] != "node:attic" || server.asked[1] != "" {
		t.Fatalf("asked for %q", server.asked)
	}
}
