package reconcile

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"compute-manager/internal/clock"
	"compute-manager/internal/instance"
	"compute-manager/internal/module"
	"compute-manager/internal/ownership"
	"compute-manager/internal/provider"
	internalreconcile "compute-manager/internal/reconcile"
	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	reconcilev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/reconcile"
	reconcileconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/reconcile/reconcile_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}
type service struct {
	reconcileconnect.UnimplementedReconcileServiceHandler
	db  db
	run func(context.Context) ([]*reconcilev1.Finding, error)
}

func NewModule(database db) (module.Module, error) {
	return NewModuleWithRunner(database, nil)
}

func NewModuleWithRunner(database db, runner func(context.Context) ([]*reconcilev1.Finding, error)) (module.Module, error) {
	if database == nil {
		return module.Module{}, errors.New("reconcile database is required")
	}
	s := &service{db: database, run: runner}
	path, h := reconcileconnect.NewReconcileServiceHandler(s, ownership.ProviderOperator())
	return module.Module{Name: "reconcile", Mount: func(r *mux.Router) { r.PathPrefix(path).Handler(h) }, Endpoints: Endpoints}, nil
}

func (s *service) RunReconciliation(ctx context.Context, _ *connect.Request[reconcilev1.RunReconciliationRequest]) (*connect.Response[reconcilev1.RunReconciliationResponse], error) {
	if s.run == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("provider reconciliation is unavailable"))
	}
	findings, err := s.run(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	return connect.NewResponse(&reconcilev1.RunReconciliationResponse{Findings: findings}), nil
}

// RentalSweepRunner isolates inventories by provider. A failed source must
// neither prevent another source's reconciliation nor report a clean sweep.
func RentalSweepRunner(database db, rentals []provider.AbsenceVerifier, configured func(context.Context, string) (bool, error), settle func(context.Context, string, float64) error) func(context.Context) ([]*reconcilev1.Finding, error) {
	return func(ctx context.Context) ([]*reconcilev1.Finding, error) {
		var findings []*reconcilev1.Finding
		var failures []error
		ran := false
		for _, rental := range rentals {
			name := rental.Name()
			enabled, err := configured(ctx, name)
			if err != nil {
				failures = append(failures, fmt.Errorf("%s credential status unavailable", name))
				continue
			}
			if !enabled {
				var active bool
				err := database.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM instances WHERE provider=? AND state NOT IN ('destroyed','INSTANCE_STATE_DESTROYED'))`, name).Scan(&active)
				if err != nil {
					failures = append(failures, err)
				} else if active {
					failures = append(failures, fmt.Errorf("%s has unreconciled rentals but no credential", name))
				}
				continue
			}
			ran = true
			rows, err := SweepRunner(database, internalreconcile.Service{Provider: rental}, settle)(ctx)
			if err != nil {
				failures = append(failures, fmt.Errorf("%s inventory: %w", name, err))
				continue
			}
			findings = append(findings, rows...)
		}
		if len(failures) > 0 {
			return nil, errors.Join(failures...)
		}
		if !ran {
			return nil, errors.New("no configured rental provider")
		}
		return findings, nil
	}
}

// SweepRunner builds the provider/local comparison and records each finding
// durably. It never destroys a provider resource.
func SweepRunner(database db, provider internalreconcile.Service, settle func(context.Context, string, float64) error) func(context.Context) ([]*reconcilev1.Finding, error) {
	return func(ctx context.Context) ([]*reconcilev1.Finding, error) {
		if provider.Provider == nil || provider.Provider.Name() == "" {
			return nil, fmt.Errorf("reconciliation provider unavailable")
		}
		service := provider
		rows, err := database.QueryContext(ctx, `SELECT id,provider_instance_id,state,reservation_id,created_at,tenant FROM instances WHERE state NOT IN ('destroyed','INSTANCE_STATE_DESTROYED') AND provider=? AND provider_instance_id<>''`, service.Provider.Name())
		if err != nil {
			return nil, err
		}
		local := []internalreconcile.Local{}
		for rows.Next() {
			var item internalreconcile.Local
			var created string
			if err := rows.Scan(&item.InstanceID, &item.ProviderID, &item.State, &item.ReservationID, &created, &item.Owner); err != nil {
				_ = rows.Close()
				return nil, err
			}
			item.State = strings.ToLower(strings.TrimPrefix(item.State, "INSTANCE_STATE_"))
			item.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
			local = append(local, item)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
		service.Settle = func(ctx context.Context, item internalreconcile.Local) error {
			target := instance.Record{ID: item.InstanceID, Provider: service.Provider.Name(), ProviderInstanceID: item.ProviderID, Tenant: item.Owner, ReservationID: item.ReservationID, CreatedAt: item.CreatedAt}
			return (instance.Repository{DB: database}).ReconcileAbsent(ctx, target, clock.System{}.Now().UTC(), settle)
		}
		observed, err := service.Sweep(ctx, local)
		if err != nil {
			return nil, err
		}
		out := make([]*reconcilev1.Finding, 0, len(observed))
		for _, finding := range observed {
			kind := reconcilev1.FindingKind_FINDING_KIND_STATE_DIVERGENCE
			if finding.Kind == internalreconcile.ProviderOnly {
				kind = reconcilev1.FindingKind_FINDING_KIND_UNACCOUNTED_AT_PROVIDER
			}
			if finding.Kind == internalreconcile.LocalOnly {
				kind = reconcilev1.FindingKind_FINDING_KIND_DESTROYED_OUT_OF_BAND
			}
			now := clock.System{}.Now()
			item := &reconcilev1.Finding{Id: fmt.Sprintf("%d", now.UnixNano()), Kind: kind, Provider: provider.Provider.Name(), ProviderInstanceId: finding.ProviderID, InstanceId: finding.InstanceID, Status: "open", Detail: finding.Detail, ObservedAt: timestamppb.New(now)}
			if kind == reconcilev1.FindingKind_FINDING_KIND_UNACCOUNTED_AT_PROVIDER {
				if err := recordUnaccounted(ctx, database, item); err != nil {
					return nil, err
				}
			} else if _, err := database.ExecContext(ctx, insertFinding, item.Id, item.ObservedAt.AsTime().Format(time.RFC3339Nano), strings.ToLower(strings.TrimPrefix(kind.String(), "FINDING_KIND_")), item.Provider, item.ProviderInstanceId, item.InstanceId, item.Status, fmt.Sprintf(`{"detail":%q}`, finding.Detail)); err != nil {
				return nil, err
			}
			out = append(out, item)
		}
		if err := checkUnaccounted(ctx, database, service.Provider, local, observed); err != nil {
			return nil, err
		}
		return out, nil
	}
}

func (s *service) ListFindings(ctx context.Context, req *connect.Request[reconcilev1.ListFindingsRequest]) (*connect.Response[reconcilev1.ListFindingsResponse], error) {
	result, err := s.list(ctx, req.Msg.GetStatus())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&reconcilev1.ListFindingsResponse{Findings: result}), nil
}

func (s *service) list(ctx context.Context, status string) ([]*reconcilev1.Finding, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,observed_at,kind,provider,provider_instance_id,instance_id,status,detail_json FROM reconcile_findings WHERE (?='' OR status=?) ORDER BY observed_at DESC`, status, status)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer rows.Close()
	out := []*reconcilev1.Finding{}
	for rows.Next() {
		var f reconcilev1.Finding
		var observed, kind, detail string
		if err := rows.Scan(&f.Id, &observed, &kind, &f.Provider, &f.ProviderInstanceId, &f.InstanceId, &f.Status, &detail); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		f.Kind = reconcilev1.FindingKind(reconcilev1.FindingKind_value["FINDING_KIND_"+strings.ToUpper(kind)])
		f.Detail = detail
		f.ObservedAt = stamp(observed)
		out = append(out, &f)
	}
	if err := rows.Err(); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return out, nil
}

func (s *service) GetFinding(ctx context.Context, req *connect.Request[reconcilev1.GetFindingRequest]) (*connect.Response[reconcilev1.GetFindingResponse], error) {
	row := s.db.QueryRowContext(ctx, `SELECT id,observed_at,kind,provider,provider_instance_id,instance_id,status,detail_json FROM reconcile_findings WHERE id=?`, req.Msg.GetId())
	var f reconcilev1.Finding
	var observed, kind, detail string
	if err := row.Scan(&f.Id, &observed, &kind, &f.Provider, &f.ProviderInstanceId, &f.InstanceId, &f.Status, &detail); errors.Is(err, sql.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("finding %q not found", req.Msg.GetId()))
	} else if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	f.Kind = reconcilev1.FindingKind(reconcilev1.FindingKind_value["FINDING_KIND_"+strings.ToUpper(kind)])
	f.Detail = detail
	f.ObservedAt = stamp(observed)
	return connect.NewResponse(&reconcilev1.GetFindingResponse{Finding: &f}), nil
}

func (s *service) QuarantineFinding(ctx context.Context, req *connect.Request[reconcilev1.QuarantineFindingRequest]) (*connect.Response[reconcilev1.QuarantineFindingResponse], error) {
	// A finding is evidence, never authority to delete the resource.
	result, err := s.db.ExecContext(ctx, `UPDATE reconcile_findings SET status='quarantined'
 WHERE id=? AND kind='unaccounted_at_provider' AND provider<>'' AND provider_instance_id<>'' AND instance_id=''
 AND status IN ('open','quarantined')
 AND NOT EXISTS (SELECT 1 FROM instances i WHERE i.provider=reconcile_findings.provider
 AND i.provider_instance_id=reconcile_findings.provider_instance_id
 AND i.state NOT IN ('destroyed','INSTANCE_STATE_DESTROYED'))`, req.Msg.GetId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	response, err := s.GetFinding(ctx, connect.NewRequest(&reconcilev1.GetFindingRequest{Id: req.Msg.GetId()}))
	if err != nil {
		return nil, err
	}
	if count != 1 || response.Msg.Finding.Status != "quarantined" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("only an active provider-only finding can be quarantined"))
	}
	return connect.NewResponse(&reconcilev1.QuarantineFindingResponse{Finding: response.Msg.Finding}), nil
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
