package registry

import (
	"log"
	"time"

	"vrooli-bridge/internal/module"
	internalregistry "vrooli-bridge/internal/registry"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/livechange"

	registryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry/registry_v1connect"
)

// Module returns the registry domain's contribution to the API: the generated
// Connect-RPC NodeRegistryService handler. presence (optional) backs the live
// online/offline overlay on the read path; nil disables the overlay (every node
// reads offline) without changing the stored node data — the Phase-1 presence
// step threads the real hub in.
func Module(svc internalregistry.Service, presence Presence, credentials CredentialRevoker, disconnect Disconnector, staleAfter time.Duration, logger *log.Logger, revokers ...InteractiveNodeRevoker) module.Module {
	return ModuleWithDesktopCompanion(svc, presence, credentials, disconnect, nil, staleAfter, logger, revokers...)
}

// ModuleWithDesktopCompanion explicitly wires the companion manager as the
// read-only desktop observation source for the roster watch cursor.
func ModuleWithDesktopCompanion(svc internalregistry.Service, presence Presence, credentials CredentialRevoker, disconnect Disconnector, companion DesktopCompanionSource, staleAfter time.Duration, logger *log.Logger, revokers ...InteractiveNodeRevoker) module.Module {
	var revoker InteractiveNodeRevoker
	if len(revokers) > 0 {
		revoker = revokers[0]
	}
	handler := NewConnectHandler(Deps{
		Service:            svc,
		Presence:           presence,
		Credentials:        credentials,
		Disconnect:         disconnect,
		RevokeInteractive:  revoker,
		DesktopCompanion:   companion,
		Logger:             logger,
		PresenceStaleAfter: staleAfter,
	})
	path, registryHandler := registryconnect.NewNodeRegistryServiceHandler(handler)
	livePath, liveHandler := livechange.NewHandler(handler.rosterCursor)
	return module.Module{
		Name: "registry",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r,
				connectx.ServiceMount{Path: path, Handler: registryHandler},
				connectx.ServiceMount{Path: livePath, Handler: liveHandler},
			)
		},
		Endpoints: Endpoints,
	}
}

// Schema re-exports the registry domain schema so the modules registry collects
// endpoint descriptors and schema from one handler package.
func Schema() string { return internalregistry.Schema() }
