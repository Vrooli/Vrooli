package keeper

import (
	"context"
	"net/http"

	"connectrpc.com/connect"
	watchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch"
	watchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch/watch_v1connect"
)

// maxList bounds one message. A thousand rentals fit many times over.
const maxList = 4 << 20

type server struct{ keeper *Keeper }

func (s server) Exchange(ctx context.Context, req *connect.Request[watchv1.WatchList]) (*connect.Response[watchv1.WatchReport], error) {
	report, err := s.keeper.Exchange(ctx, req.Msg)
	if err != nil {
		s.keeper.opts.Log.Printf("watcher: %v", err)
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(report), nil
}

// Handler serves WatchKeeperService. It has no sign-in of its own, so it must
// only ever be served where the owner alone can reach it.
func Handler(k *Keeper) http.Handler {
	mux := http.NewServeMux()
	mux.Handle(watchconnect.NewWatchKeeperServiceHandler(server{k}, connect.WithReadMaxBytes(maxList)))
	return mux
}
