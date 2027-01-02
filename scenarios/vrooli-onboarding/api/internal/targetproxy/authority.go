package targetproxy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/scopecatalog"
	"github.com/vrooli/api-core/targetmodel"
	livechangev1connect "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
)

const authorityTimeout = 5 * time.Second

// Directory is the supported Bridge fleet inventory seam. *nodereach.Client
// implements it; tests use a narrow stand-in. Shared app data is resolved only
// from Bridge's registered nodes.
type Directory interface {
	List(context.Context, time.Duration) ([]*registryv1.Node, error)
}

// ProcedureScope resolves the app manifest's declared scope for one procedure.
// Callers supply the existing scopecatalog projection; this package never
// guesses a scope from a scenario name or from inventory permission.
type ProcedureScope interface {
	DeclaredScope(scenario, procedure string) (string, bool, error)
}

// Catalog adapts the repository scope catalog to ProcedureScope.
type Catalog struct{ Scopes scopecatalog.Catalog }

// DeclaredScope mirrors Bridge's scenario procedure authorization: the manifest
// scope for an RPC binding, or an omission that explicitly declares an effect.
// The shared live change feed uses the catalog's explicit read-only projection;
// other procedures keep their existing declared permission behavior.
func (c Catalog) DeclaredScope(scenario, procedure string) (string, bool, error) {
	service, method, ok := procedureParts(procedure)
	if !ok {
		return "", false, nil
	}
	if procedure == livechangev1connect.ChangeFeedServiceWatchChangesProcedure {
		scope, declared := c.Scopes.ReadProcedures(service, method)[scenario]
		if !declared || scope == "" {
			return "", false, nil
		}
		return scope, true, nil
	}
	for _, scope := range c.Scopes.Scopes {
		if scope.Scenario == scenario && scope.Service == service && scope.Method == method {
			return scope.Value, true, nil
		}
	}
	for _, omitted := range c.Scopes.OmittedResolutions {
		if omitted.Effect != "" && omitted.Scenario == scenario && omitted.Service == service && omitted.Method == method {
			return omitted.Scope, true, nil
		}
	}
	return "", false, nil
}

// LazyCatalog builds the existing catalog owner only when a shared open is
// actually authorized, so API startup does no repository-wide manifest scan.
type LazyCatalog struct {
	once  sync.Once
	load  func() (ProcedureScope, error)
	scope ProcedureScope
	err   error
}

// NewLazyCatalog returns a ProcedureScope that loads once on first use.
func NewLazyCatalog(load func() (ProcedureScope, error)) *LazyCatalog {
	return &LazyCatalog{load: load}
}

func (c *LazyCatalog) DeclaredScope(scenario, procedure string) (string, bool, error) {
	c.once.Do(func() {
		if c.load == nil {
			c.err = errors.New("app scope catalog loader is unavailable")
			return
		}
		c.scope, c.err = c.load()
		if c.err == nil && c.scope == nil {
			c.err = errors.New("app scope catalog is unavailable")
		}
	})
	if c.err != nil {
		return "", false, c.err
	}
	return c.scope.DeclaredScope(scenario, procedure)
}

func procedureParts(procedure string) (service, method string, ok bool) {
	trimmed := strings.Trim(strings.TrimSpace(procedure), "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.TrimSpace(parts[0]) != parts[0] || strings.TrimSpace(parts[1]) != parts[1] {
		return "", "", false
	}
	service = parts[0]
	if dot := strings.LastIndex(service, "."); dot >= 0 {
		service = service[dot+1:]
	}
	if service == "" {
		return "", "", false
	}
	return service, parts[1], true
}

// AuthorityRequest selects the host that owns the canonical dataset for one
// installed app. Host must be an explicit, non-local Bridge node identity. An
// empty Procedure defaults to the shared typed live-change procedure.
type AuthorityRequest struct {
	App       string
	Host      string
	Procedure string
}

// Destination is the typed authority destination for one app dataset. It
// carries no endpoint, URL, or credential; owners use it to route a request or
// app launch through the existing target/Bridge surface.
type Destination struct {
	Ref targetmodel.TargetRef
}

// ResolveHost resolves and authorizes one explicit shared-data host from the
// existing target selection, the app's declared procedure scope, and the target
// machine's Bridge grants. Inventory permission alone (for example vrooli:read)
// never satisfies the app procedure scope or its Bridge transport scope.
func ResolveHost(inventory targetmodel.Inventory, catalog ProcedureScope, request AuthorityRequest) (Destination, error) {
	return resolveHost(catalog, request, func() (targetmodel.Inventory, error) { return inventory, nil })
}

// A local declaration is inexpensive to check. Reject unsupported apps before
// contacting the fleet, and use the same scope for both grant checks.
func resolveHost(catalog ProcedureScope, request AuthorityRequest, inventoryForHost func() (targetmodel.Inventory, error)) (Destination, error) {
	app := strings.TrimSpace(request.App)
	host := strings.TrimSpace(request.Host)
	if app == "" || host == "" || host == thisComputer {
		return Destination{}, connect.NewError(connect.CodeInvalidArgument, errors.New("shared app data requires an app and an explicit non-local host"))
	}
	procedure := strings.TrimSpace(request.Procedure)
	if procedure == "" {
		procedure = livechangev1connect.ChangeFeedServiceWatchChangesProcedure
	}
	if _, _, ok := procedureParts(procedure); !ok {
		return Destination{}, connect.NewError(connect.CodeInvalidArgument, errors.New("shared app data procedure is not a Connect unary procedure"))
	}
	destination := Destination{Ref: targetmodel.TargetRef{OwnerScenario: app, ResourceID: app, HostNodeID: host}}
	if err := destination.Ref.Validate(); err != nil {
		return Destination{}, connect.NewError(connect.CodeInvalidArgument, err)
	}

	if catalog == nil {
		return Destination{}, connect.NewError(connect.CodeFailedPrecondition, errors.New("the app scope catalog is unavailable"))
	}
	scope, declared, err := catalog.DeclaredScope(app, procedure)
	if err != nil {
		return Destination{}, connect.NewError(connect.CodeUnavailable, errors.New("the app scope catalog is unavailable"))
	}
	if !declared {
		return Destination{}, connect.NewError(connect.CodePermissionDenied, fmt.Errorf("this app does not declare a governed data procedure %s", procedure))
	}
	transport, ok := scopecatalog.TransportScope(scope)
	if !ok {
		return Destination{}, connect.NewError(connect.CodePermissionDenied, errors.New("this app's data scope is not a valid Bridge grant"))
	}

	inventory, err := inventoryForHost()
	if err != nil {
		return Destination{}, err
	}
	selection := targetmodel.SelectByID(inventory, host)
	if !selection.Found {
		return Destination{}, connect.NewError(connect.CodeFailedPrecondition, errors.New("that shared host is not in the current Vrooli Bridge inventory"))
	}
	if selection.Target.Revoked {
		return Destination{}, connect.NewError(connect.CodeFailedPrecondition, errors.New("that shared host is revoked"))
	}
	if !selection.Available {
		reason := strings.TrimSpace(selection.Reason)
		if reason == "" {
			reason = "that shared host is not available"
		}
		return Destination{}, connect.NewError(connect.CodeFailedPrecondition, errors.New(reason))
	}
	if !scopecatalog.Resolve(selection.Target.Scopes, scope) || !scopecatalog.Resolve(selection.Target.Scopes, transport) {
		return Destination{}, connect.NewError(connect.CodePermissionDenied, errors.New("that computer's grant does not allow this app's shared data; inventory permission alone is not data access"))
	}
	return destination, nil
}

// Authority resolves shared-data destinations from the live Bridge inventory.
type Authority struct {
	Directory Directory
	Catalog   ProcedureScope
}

// Resolve reads the current Bridge fleet and applies ResolveHost. A missing
// directory or catalog fails closed; it never falls back to a local address.
func (a *Authority) Resolve(ctx context.Context, request AuthorityRequest) (Destination, error) {
	if a == nil || a.Directory == nil {
		return Destination{}, connect.NewError(connect.CodeUnavailable, errors.New("Vrooli Bridge inventory is not configured for shared app data"))
	}
	return resolveHost(a.Catalog, request, func() (targetmodel.Inventory, error) {
		nodes, err := a.Directory.List(ctx, authorityTimeout)
		if err != nil {
			return targetmodel.Inventory{}, connect.NewError(connect.CodeUnavailable, errors.New("Vrooli Bridge inventory is unavailable"))
		}
		return InventoryFromNodes(nodes), nil
	})
}

// InventoryFromNodes projects Bridge's authoritative node records into the
// shared target model, including the node's approved scopes.
func InventoryFromNodes(nodes []*registryv1.Node) targetmodel.Inventory {
	targets := make([]targetmodel.Target, 0, len(nodes))
	for _, node := range nodes {
		if node == nil || strings.TrimSpace(node.GetId()) == "" {
			continue
		}
		id := strings.TrimSpace(node.GetId())
		revoked := node.GetRevokedAt() != nil && node.GetRevokedAt().IsValid()
		online := node.GetOnline() && node.GetStatus() == registryv1.NodeStatus_NODE_STATUS_ONLINE
		available := online && !revoked
		reason, next := "", ""
		if revoked {
			reason, next = "Bridge node is revoked", "restore trust for this computer before using shared data"
		} else if !online {
			reason, next = "Bridge node is not online", "connect this computer to Vrooli Bridge and try again"
		}
		targets = append(targets, targetmodel.Target{
			ID: id, Label: node.GetName(), Platform: "desktop", OS: node.GetOs(), Architecture: node.GetArch(),
			DeviceKind: "desktop", Revision: node.GetRevision(), NodeID: id,
			Capabilities: append([]string(nil), node.GetCapabilities()...),
			Scopes:       append([]string(nil), node.GetScopes()...),
			Transport:    targetmodel.Transport{Kind: targetmodel.TransportBridge, ID: id, Trust: "bridge", Available: available, Reason: reason},
			Available:    available, Reason: reason, NextAction: next, MissingCapability: "bridge shared-data reachability",
			Health:      targetmodel.TargetHealth{Status: node.GetStatus().String(), Reason: reason},
			BridgeTrust: &targetmodel.BridgeTrust{Registered: !revoked, Online: online, DispatchAuthorized: !revoked, Reason: reason},
			Revoked:     revoked,
		})
	}
	return targetmodel.Inventory{Targets: targets}
}
