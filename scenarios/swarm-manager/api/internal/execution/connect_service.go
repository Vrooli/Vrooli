package execution

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/swarm-manager/v1/api"
	apiconnect "github.com/vrooli/vrooli/packages/proto/gen/go/swarm-manager/v1/api/apiconnect"
	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/swarm-manager/v1/domain"
)

const maxListExecutionsLimit uint32 = 100

// ConnectService exposes the typed, read-only execution listing used by
// cross-scenario consumers. It reads the persisted snapshot only; it never
// polls Agent Manager or drains pending executions.
type ConnectService struct {
	service *Service
}

func NewConnectService(service *Service) *ConnectService {
	return &ConnectService{service: service}
}

func registerExecutionConnectRoutes(router *mux.Router, service *Service) {
	path, handler := apiconnect.NewExecutionServiceHandler(NewConnectService(service))
	connectx.RegisterServices(router, connectx.ServiceMount{Path: path, Handler: handler})
}

func (s *ConnectService) ListExecutions(ctx context.Context, req *connect.Request[apipb.ListExecutionsRequest]) (*connect.Response[apipb.ListExecutionsResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request is required"))
	}
	limit := req.Msg.GetLimit()
	if limit == 0 || limit > maxListExecutionsLimit {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("limit must be between 1 and 100"))
	}

	records, err := s.service.ListSnapshot(ctx, ListFilters{})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	total := uint64(len(records))
	offset := req.Msg.GetOffset()
	start := offset
	if start > total {
		start = total
	}
	end := start + uint64(limit)
	if end > total {
		end = total
	}

	items := make([]*domainpb.ExecutionRecord, 0, end-start)
	for _, record := range records[start:end] {
		items = append(items, recordToProto(record))
	}
	return connect.NewResponse(&apipb.ListExecutionsResponse{
		Items:      items,
		TotalCount: total,
		Limit:      limit,
		Offset:     offset,
		HasMore:    end < total,
		ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}), nil
}

var _ apiconnect.ExecutionServiceHandler = (*ConnectService)(nil)
