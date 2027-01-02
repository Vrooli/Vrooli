package safety

import (
	"net/http"

	"image-tools/internal/module"
	internalsafety "image-tools/internal/safety"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"

	safetyconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/safety/safety_v1connect"
)

// Module provides compatibility discovery without any write surfaces.
// Production wires the full service and its owner-scoped records below.
func Module(policy internalsafety.Policy, health ...func() internalsafety.ReviewHealth) module.Module {
	return ModuleWithDeps(Deps{Policy: policy, Health: firstHealth(health)})
}

// ModuleWithDeps returns the full safety module, including the labelled
// refusal/flag corpus that sits on top of the reviewer evidence.
func ModuleWithDeps(d Deps) module.Module {
	handler := NewConnectHandlerWithDeps(d)
	connectPath, serviceHandler := safetyconnect.NewSafetyServiceHandler(handler)
	return module.Module{
		Name: "safety",
		Mount: func(r *mux.Router) {
			if d.Decisions != nil {
				mountDecisions(r, d.Decisions)
			}
			connectx.RegisterServices(r, connectx.ServiceMount{Path: connectPath, Handler: serviceHandler})
			r.HandleFunc("/api/v1/safety/quarantine/{id}", handler.quarantineImage).Methods(http.MethodGet)
		},
		Endpoints: Endpoints,
	}
}

func firstHealth(health []func() internalsafety.ReviewHealth) func() internalsafety.ReviewHealth {
	if len(health) == 0 {
		return nil
	}
	return health[0]
}

// Schema contributes decision receipts, origins, profiles, agreements and reviewer feedback.
func Schema() string { return internalsafety.Schema() }
