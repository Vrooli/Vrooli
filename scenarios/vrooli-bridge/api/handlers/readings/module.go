// Package readings serves the four basics of every joined machine.
package readings

import (
	"context"
	"log"

	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/module"
	internalreadings "vrooli-bridge/internal/readings"
	"vrooli-bridge/internal/registry"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"

	readingsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/readings"
	readingsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/readings/readings_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Nodes lists the fleet. The registry service satisfies it.
type Nodes interface {
	List(context.Context) ([]registry.Node, error)
}

type handler struct {
	store  *internalreadings.Store
	nodes  Nodes
	logger *log.Logger
}

// Module returns the ReadingsService. Readings live in memory, so it owns no
// tables.
func Module(store *internalreadings.Store, nodes Nodes, logger *log.Logger) module.Module {
	if logger == nil {
		logger = log.Default()
	}
	path, h := readingsconnect.NewReadingsServiceHandler(&handler{store: store, nodes: nodes, logger: logger})
	return module.Module{
		Name: "readings",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: h})
		},
		Endpoints: Endpoints,
	}
}

// ListReadings answers for joined machines only. Revoked ones have left.
func (h *handler) ListReadings(ctx context.Context, req *connect.Request[readingsv1.ListReadingsRequest]) (*connect.Response[readingsv1.ListReadingsResponse], error) {
	if _, err := auth.RequireOwner(ctx); err != nil {
		return nil, auth.ToConnectError(err)
	}
	nodes, err := h.nodes.List(ctx)
	if err != nil {
		h.logger.Printf("readings.ListReadings: %v", err)
		return nil, registry.ToConnectError(err)
	}
	wanted := map[string]bool{}
	for _, id := range req.Msg.GetNodeIds() {
		wanted[id] = true
	}
	if req.Msg.GetLooking() {
		h.store.Look(req.Msg.GetNodeIds())
	}
	listed := map[string]bool{}
	resp := &readingsv1.ListReadingsResponse{}
	for _, node := range nodes {
		if node.Revoked() {
			continue
		}
		listed[node.ID] = true
		if len(wanted) > 0 && !wanted[node.ID] {
			continue
		}
		machine := h.store.Read(node.ID, req.Msg.GetLatestOnly())
		out := &readingsv1.NodeReadings{NodeId: node.ID, Current: machine.Current, Readings: machine.Readings}
		if !machine.LastSeenAt.IsZero() {
			out.LastSeenAt = timestamppb.New(machine.LastSeenAt)
		}
		resp.Nodes = append(resp.Nodes, out)
	}
	h.store.Forget(listed)
	return connect.NewResponse(resp), nil
}
