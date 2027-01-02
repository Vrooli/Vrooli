// Package scholarly mounts the scholarly retrieval service.
package scholarly

import (
	"context"
	"errors"
	"fmt"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/scholarly"
	scholarlyconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/scholarly/scholarly_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"web-search/internal/module"
	"web-search/internal/scholarly"
)

const requestLimitBytes = 8 << 10

func Module(service *scholarly.Service) module.Module {
	path, handler := scholarlyconnect.NewScholarlyServiceHandler(
		connectHandler{service: service},
		connect.WithCodec(jsonCodec{}),
		connect.WithReadMaxBytes(requestLimitBytes),
	)
	return module.Module{
		Name: "scholarly",
		Mount: func(router *mux.Router) {
			connectx.RegisterServices(router, connectx.ServiceMount{Path: path, Handler: handler})
		},
		Endpoints: Endpoints,
	}
}

var Endpoints = []module.EndpointDescriptor{
	{
		ID: "scholarly_search_papers", Path: scholarlyconnect.ScholarlyServiceSearchPapersProcedure, Method: "POST",
		Category: "scholarly", Summary: "Search public scholarly sources for prior-work candidates",
		Description: "Retrieve bounded bibliographic leads and per-provider coverage from arXiv, OpenAlex, and Delphi.",
	},
	{
		ID: "scholarly_lookup_paper", Path: scholarlyconnect.ScholarlyServiceLookupPaperProcedure, Method: "POST",
		Category: "scholarly", Summary: "Look up a specific arXiv version or DOI",
		Description: "Retrieve metadata for one exact arXiv version, latest unversioned arXiv entry, or DOI.",
	},
	{
		ID: "scholarly_search_lemmas", Path: scholarlyconnect.ScholarlyServiceSearchLemmasProcedure, Method: "POST",
		Category: "scholarly", Summary: "Retrieve reusable theorem statements",
		Description: "Find bounded theorem and lemma candidates with TheoremSearch or explicit Matlas coverage.",
	},
}

type connectHandler struct{ service *scholarly.Service }

func (h connectHandler) SearchPapers(ctx context.Context, req *connect.Request[pb.SearchPapersRequest]) (*connect.Response[pb.SearchPapersResponse], error) {
	return response(h.service.SearchPapers(ctx, req.Msg))
}

func (h connectHandler) LookupPaper(ctx context.Context, req *connect.Request[pb.LookupPaperRequest]) (*connect.Response[pb.LookupPaperResponse], error) {
	return response(h.service.LookupPaper(ctx, req.Msg))
}

func (h connectHandler) SearchLemmas(ctx context.Context, req *connect.Request[pb.SearchLemmasRequest]) (*connect.Response[pb.SearchLemmasResponse], error) {
	return response(h.service.SearchLemmas(ctx, req.Msg))
}

func response[T any](value *T, err error) (*connect.Response[T], error) {
	if err == nil {
		return connect.NewResponse(value), nil
	}
	if errors.Is(err, scholarly.ErrInvalidInput) {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return nil, connect.NewError(connect.CodeInternal, errors.New("scholarly retrieval failed"))
}

// jsonCodec keeps explicit empty arrays and zero counts in direct JSON
// responses so clients can distinguish answered-empty from missing data.
type jsonCodec struct{}

func (jsonCodec) Name() string { return "json" }

func (jsonCodec) Marshal(value any) ([]byte, error) {
	message, ok := value.(proto.Message)
	if !ok {
		return nil, fmt.Errorf("scholarly JSON codec: %T is not a protobuf message", value)
	}
	return (protojson.MarshalOptions{EmitDefaultValues: true}).Marshal(message)
}

func (jsonCodec) Unmarshal(raw []byte, value any) error {
	message, ok := value.(proto.Message)
	if !ok {
		return fmt.Errorf("scholarly JSON codec: %T is not a protobuf message", value)
	}
	return protojson.Unmarshal(raw, message)
}
