package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/scopecatalog"
	registry "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
)

func hasMachineScope(scopes []string, effect string) bool {
	required := "system-monitor:" + effect
	transport, ok := scopecatalog.TransportScope(required)
	return ok && scopecatalog.MatchCapability(scopes, required) && scopecatalog.MatchCapability(scopes, transport)
}

// The binding is a stale-selection check, never an authorization credential.
// Generation zero is reserved for legacy nodes enrolled before Bridge began
// recording lineage generations. They still have a unique node id and owner
// revision, and any re-enrollment creates a new node id, so the binding keeps
// guarding stale selections instead of hiding an otherwise healthy legacy node.
func comparisonBinding(n *registry.Node) string {
	if n.GetEnrollmentGeneration() < 0 || !n.GetRegistryRecordPresent() || !n.GetDispatchable() || !n.GetHeartbeatFresh() || n.GetRevokedAt() != nil || !hasMachineScope(n.GetScopes(), "read") {
		return ""
	}
	return fmt.Sprintf("%s/%d/%d", n.GetId(), n.GetEnrollmentGeneration(), n.GetOwnerRevision())
}

type nodeReader interface {
	GetNode(context.Context, string, time.Duration) (*registry.Node, error)
}

func currentTarget(ctx context.Context, bridge nodeReader, id, binding string) bool {
	if bridge == nil || binding == "" {
		return false
	}
	node, err := bridge.GetNode(ctx, id, 3*time.Second)
	return err == nil && node.GetId() == id && comparisonBinding(node) == binding
}

// The browser pins a specific enrollment. Direct ID-only clients keep Bridge's
// normal dispatch semantics. Never forward the binding to the remote host.
func readingGuard(r *http.Request, bridge nodeReader, id string) connect.ClientOption {
	query := r.URL.Query()
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		if !query.Has("binding") {
			return next
		}
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			valid := func() bool { return len(query["binding"]) == 1 && currentTarget(ctx, bridge, id, query.Get("binding")) }
			stale := connect.NewError(connect.CodeFailedPrecondition, errors.New("machine access changed; refresh machines"))
			if !valid() {
				return nil, stale
			}
			response, err := next(ctx, req)
			if err != nil {
				return nil, err
			}
			if !valid() {
				return nil, stale
			}
			return response, nil
		}
	}))
}
