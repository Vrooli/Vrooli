package meter

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"compute-manager/internal/module"
	"compute-manager/internal/ownership"
	"compute-manager/internal/plain"
	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	meterv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/meter"
	meterconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/meter/meter_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// credit is the part of the rental engine that knows what is held.
type credit interface {
	CreditHeld(ctx context.Context, owner string) (held, ceiling int64, err error)
}

type service struct {
	meterconnect.UnimplementedMeterServiceHandler
	db     db
	credit credit
}

// NewModule serves what a person's rentals hold and use of their Vrooli credit.
func NewModule(database db, engine credit) module.Module {
	path, handler := meterconnect.NewMeterServiceHandler(&service{db: database, credit: engine})
	return module.Module{Name: "meter", Mount: func(r *mux.Router) { r.PathPrefix(path).Handler(handler) }, Endpoints: Endpoints}
}

// ownedReservations names the owner through the rental. A hold that never got
// a computer is only known by the order it was made for.
const ownedReservations = `SELECT r.*, COALESCE(rentals.owner,NULLIF(i.requested_by,'')) AS owner
 FROM reservations r LEFT JOIN rentals ON rentals.id=r.instance_id OR (r.instance_id='' AND rentals.reservation_id=r.id)
 LEFT JOIN instance_intents i ON i.id=r.intent_id`

func (s *service) Usage(ctx context.Context, req *connect.Request[meterv1.UsageRequest]) (*connect.Response[meterv1.UsageResponse], error) {
	owner, err := ownership.Human(ctx)
	if err != nil {
		return nil, err
	}
	if claimed := req.Msg.GetTenant(); claimed != "" && claimed != owner {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("tenant must match the verified owner"))
	}
	rows, err := s.db.QueryContext(ctx, `SELECT instance_id,tenant,quantity,started_at,ended_at FROM usage_records WHERE (?='' OR instance_id=?) AND tenant=? ORDER BY started_at`, req.Msg.GetInstanceId(), req.Msg.GetInstanceId(), owner)
	if err != nil {
		return nil, plain.Failed(err)
	}
	defer rows.Close()
	result := &meterv1.UsageResponse{Usage: []*meterv1.Usage{}}
	for rows.Next() {
		var instance, tenant, started, ended string
		var quantity int64
		if err := rows.Scan(&instance, &tenant, &quantity, &started, &ended); err != nil {
			return nil, plain.Failed(err)
		}
		result.Usage = append(result.Usage, &meterv1.Usage{InstanceId: instance, Tenant: tenant, Quantity: quantity, StartedAt: stamp(started), EndedAt: stamp(ended)})
	}
	return connect.NewResponse(result), rows.Err()
}

func (s *service) Reservations(ctx context.Context, req *connect.Request[meterv1.ReservationsRequest]) (*connect.Response[meterv1.ReservationsResponse], error) {
	owner, err := ownership.Human(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,intent_id,instance_id,supersedes,meter_key,state,held_at,settled_at,quantity,expires_at FROM (`+ownedReservations+`) WHERE owner=? AND (?='' OR instance_id=?) AND (?='' OR state=?) ORDER BY held_at DESC`, owner, req.Msg.GetInstanceId(), req.Msg.GetInstanceId(), req.Msg.GetState(), req.Msg.GetState())
	if err != nil {
		return nil, plain.Failed(err)
	}
	defer rows.Close()
	result := &meterv1.ReservationsResponse{Reservations: []*meterv1.Reservation{}}
	for rows.Next() {
		var r meterv1.Reservation
		var held, settled, expires string
		if err := rows.Scan(&r.Id, &r.IntentId, &r.InstanceId, &r.Supersedes, &r.MeterKey, &r.State, &held, &settled, &r.Quantity, &expires); err != nil {
			return nil, plain.Failed(err)
		}
		r.HeldAt = stamp(held)
		r.SettledAt = stamp(settled)
		r.ExpiresAt = stamp(expires)
		result.Reservations = append(result.Reservations, &r)
	}
	return connect.NewResponse(result), rows.Err()
}

func (s *service) Ceiling(ctx context.Context, req *connect.Request[meterv1.CeilingRequest]) (*connect.Response[meterv1.CeilingResponse], error) {
	owner, err := ownership.Human(ctx)
	if err != nil {
		return nil, err
	}
	if claimed := req.Msg.GetTenant(); claimed != "" && claimed != owner {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("tenant must match the verified owner"))
	}
	used, ceiling, err := s.credit.CreditHeld(ctx, owner)
	if err != nil {
		return nil, plain.Failed(err)
	}
	return connect.NewResponse(&meterv1.CeilingResponse{Used: used, Limit: ceiling}), nil
}

func stamp(value string) *timestamppb.Timestamp {
	if value == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return nil
	}
	return timestamppb.New(t)
}
