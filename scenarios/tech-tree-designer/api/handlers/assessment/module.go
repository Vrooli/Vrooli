// Package assessment exposes the same scoped explanation to the browser and CLI.
package assessment

import (
	"context"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/assessment"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/assessment/assessment_v1connect"
	domain "tech-tree-designer/internal/assessment"
	"tech-tree-designer/internal/module"
)

type handler struct{ service domain.Service }

var Endpoints = []module.EndpointDescriptor{{
	ID: "assessment-release", Path: rpc.AssessmentServiceAssessReleaseProcedure, Method: "POST", Category: "assessment", Summary: "Assess reader compatibility",
	Description: "Reconcile evidence for one proposed change. Omit the scope to replay the bundled handoff case.",
	Request:     &module.Schema{Type: "AssessReleaseRequest"}, Response: &module.Schema{Type: "AssessReleaseResponse"},
}}

func Module(worlds domain.Reader) module.Module {
	return module.Module{Name: "assessment", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		path, h := rpc.NewAssessmentServiceHandler(&handler{domain.Service{Worlds: worlds}}, connect.WithReadMaxBytes(8192), connect.WithSendMaxBytes(1<<20))
		r.PathPrefix(path).Handler(h)
	}}
}
func (h *handler) AssessRelease(ctx context.Context, in *connect.Request[pb.AssessReleaseRequest]) (*connect.Response[pb.AssessReleaseResponse], error) {
	out, err := h.service.Assess(ctx, in.Msg, time.Now())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(out), nil
}
