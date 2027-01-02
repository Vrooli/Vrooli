package watch

import (
	"compute-manager/internal/module"

	watchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch/watch_v1connect"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "watch_get", Path: watchconnect.WatchServiceGetWatcherProcedure, Method: "POST", Summary: "Say what ends rentals on time while this computer is off", Category: "watch"},
	{ID: "watch_candidates", Path: watchconnect.WatchServiceListCandidatesProcedure, Method: "POST", Summary: "List the computers that could keep watch, and why others can't", Category: "watch"},
	{ID: "watch_choose", Path: watchconnect.WatchServiceChooseWatcherProcedure, Method: "POST", Summary: "Choose the computer that keeps watch, or none", Category: "watch"},
}
