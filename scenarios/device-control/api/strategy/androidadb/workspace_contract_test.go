package androidadb

import "github.com/vrooli/vrooli/scenarios/device-control/api/strategy"

// The ADB adapter satisfies the optional workspace contracts structurally; the
// control plane never needs to name the concrete type.
var (
	_ strategy.WorkspaceScoper           = (*Adapter)(nil)
	_ strategy.DisplayReader             = (*Adapter)(nil)
	_ strategy.TVDisplayReader           = (*Adapter)(nil)
	_ strategy.WorkspaceH264Capturer     = (*Adapter)(nil)
	_ strategy.WorkspaceLiveCapturer     = (*Adapter)(nil)
	_ strategy.WorkspaceIdentityVerifier = (*Adapter)(nil)
	_ strategy.InventoryEndpointScoper   = (*Adapter)(nil)
)
