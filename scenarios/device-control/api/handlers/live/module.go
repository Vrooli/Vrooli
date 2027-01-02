// Package live forwards Device Control's shared live-change cursor watch to
// Bridge. Device Control contributes no local cursor of its own: all connected
// applications observe the same Bridge-owned dataset state.
package live

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/connectx"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/livechange"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
)

// Watcher forwards one bounded watch to Bridge's ChangeFeedService.
type Watcher interface {
	WatchChanges(ctx context.Context, after string) (string, error)
}

// Endpoints registers the generated Connect procedure only. There is no REST
// alias.
var Endpoints = livechange.Endpoints()

type admission struct {
	code    connect.Code
	message string
}

type admissionKey struct{}

// Module mounts the generated ChangeFeedService WatchChanges procedure behind
// the same independent-human authorization as the desktop computers roster.
func Module(watcher Watcher) module.Module {
	watch := func(ctx context.Context, after string) (string, error) {
		if watcher == nil {
			return "", errors.New("live change watcher is not configured")
		}
		return watcher.WatchChanges(ctx, after)
	}
	path, service := livechange.NewForwardingHandler(
		watch,
		connect.WithInterceptors(connect.UnaryInterceptorFunc(requireAdmission)),
	)
	return module.Module{
		Name:      "live-changes",
		Endpoints: Endpoints,
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{
				Path:    path,
				Handler: admissionMiddleware(service),
			})
		},
	}
}

// admissionMiddleware evaluates the full HTTP request before the generated
// handler runs, then carries the decision into the Connect interceptor so
// refusals remain canonical protocol errors. The route is a read procedure
// carried over POST, so it uses the read-scope owner admission.
func admissionMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		decision := admit(r)
		r = r.WithContext(context.WithValue(r.Context(), admissionKey{}, decision))
		if decision.code == 0 {
			var cancel context.CancelFunc
			r, cancel = operator.WithDeadline(r)
			defer cancel()
		}
		next.ServeHTTP(w, r)
	})
}

func admit(r *http.Request) admission {
	if _, ok := operator.AuthorizeRead(r); !ok {
		return admission{code: connect.CodePermissionDenied, message: "Open Device Control from an authorized operator session."}
	}
	if _, err := authn.RequireIndependentHuman(r.Context()); err != nil {
		return admission{code: connect.CodePermissionDenied, message: "This operation requires an independent human operator."}
	}
	if coredb.IsTestMode(r.Context()) {
		return admission{code: connect.CodeFailedPrecondition, message: "Live changes are unavailable in test mode."}
	}
	return admission{}
}

func requireAdmission(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		decision, ok := ctx.Value(admissionKey{}).(admission)
		if !ok {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("Open Device Control from an authorized operator session."))
		}
		if decision.code != 0 {
			return nil, connect.NewError(decision.code, errors.New(decision.message))
		}
		return next(ctx, req)
	}
}
